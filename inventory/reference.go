package inventory

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"reflect"
	"sort"
	"strings"

	"lsp-trace/internal/acquisition"
	"lsp-trace/internal/acquisition/provider"
	qt "lsp-trace/internal/adr0011querytarget"
	"lsp-trace/internal/censusacquisition"
	dr "lsp-trace/internal/describerequest"
	"lsp-trace/internal/graph"
	reading "lsp-trace/internal/inventoryreading"
	"lsp-trace/internal/publication"
	"lsp-trace/internal/sourceobject"
	sp "lsp-trace/internal/sourceprojection"
	"lsp-trace/internal/strictjson"
	sg "lsp-trace/internal/structuralgrouping"
	tp "lsp-trace/internal/targetpacket"
)

const ReferenceVersion = "lsp-trace.inventory-provider-reference.v3"
const referenceAcquisitionVersion = "lsp-trace.inventory-provider-acquisition.v3"
const metadataValidation = "REFERENCE_METADATA_BOUND; SEMANTIC_AND_CONTENT_VALIDATION_DEFERRED"
const replayValidation = "GLOBAL_SEMANTIC_CORRESPONDENCE_VALIDATED; SOURCE_CONTENT_VALIDATION_SELECTED_ONLY"
const partialValidation = "PARTIAL_LOCAL_CORRESPONDENCE_VALIDATED; GLOBAL_REPLAY_NOT_COMPLETED"
const referenceOrigin runOrigin = "source-reference"
const acquisitionPrefix = "inventory-provider-"
const referenceFormat = "inventory-provider-selected-reading.v3"
const referenceQualification = "Provider result-payload observations, not native wire frames or authenticated custody. CONTENT_SHA256 revision; managed document version NOT_REPORTED; ANALYZED_VERSION_UNVERIFIED; authority=0; accepted=false; completeness=UNKNOWN; absence=PROHIBITED. D/R/CALLS and frontiers derive from globally replayed protocol evidence and native source bindings; source content and ranges are verified only when selected. Membership and numerical nominations are structural context, not feature identity."

var ErrReferenceDependency = errors.New("inventory: host reference dependency required")
var ErrReferenceLimit = errors.New("inventory: reference policy limit")
var ErrAcquisitionUnavailable = errors.New("inventory: retained acquisition unavailable or corrupt")

// Persist safe local classifications, not provider-authored error text which
// can itself contain source. Exact observed errors live in native evidence objects.
func referenceFailure(err, contextErr error) string {
	if contextErr != nil {
		return contextErr.Error()
	}
	if errors.Is(err, ErrReferenceLimit) || sourceobject.IsCode(err, sourceobject.CodeLimit) {
		return ErrReferenceLimit.Error()
	}
	if errors.Is(err, ErrReferenceDependency) {
		return ErrReferenceDependency.Error()
	}
	if errors.Is(err, ErrAcquisitionUnavailable) {
		return ErrAcquisitionUnavailable.Error()
	}
	for _, code := range []sourceobject.Code{sourceobject.CodeMissing, sourceobject.CodeCorrupt, sourceobject.CodePermission, sourceobject.CodePolicy} {
		if sourceobject.IsCode(err, code) {
			return "inventory reference object: " + string(code)
		}
	}
	return "reference acquisition failed; inspect retained observations if available"
}

// ReferenceObjects is the existing sourceobject.Store contract. No workspace or
// alternate resolver is accepted. The host owns its lifetime and trusted root.
type ReferenceObjects interface {
	Publish([]byte) (sourceobject.Identity, error)
	Get(sourceobject.Identity) (sourceobject.Object, error)
}

// Context-aware concrete stores receive the acquisition context without changing
// the compatibility interface used by retained readers.
func publishReferenceObject(ctx context.Context, objects ReferenceObjects, raw []byte) (sourceobject.Identity, error) {
	if err := ctx.Err(); err != nil {
		return sourceobject.Identity{}, err
	}
	if store, ok := objects.(interface {
		PublishContext(context.Context, []byte) (sourceobject.Identity, error)
	}); ok {
		return store.PublishContext(ctx, raw)
	}
	id, err := objects.Publish(raw)
	if e := ctx.Err(); e != nil {
		return sourceobject.Identity{}, errors.Join(err, e)
	}
	return id, err
}

// getReferenceObject cannot preempt a synchronous legacy callback. It checks
// cancellation before and after that callback; production Store uses GetContext.
func getReferenceObject(ctx context.Context, objects ReferenceObjects, id sourceobject.Identity) (sourceobject.Object, error) {
	if ctx == nil {
		return sourceobject.Object{}, ErrInvalid
	}
	if err := ctx.Err(); err != nil {
		return sourceobject.Object{}, err
	}
	var got sourceobject.Object
	var err error
	if store, ok := objects.(interface {
		GetContext(context.Context, sourceobject.Identity) (sourceobject.Object, error)
	}); ok {
		got, err = store.GetContext(ctx, id)
	} else {
		got, err = objects.Get(id)
	}
	if e := ctx.Err(); e != nil {
		return sourceobject.Object{}, errors.Join(err, e)
	}
	return got, err
}

// ReferenceBytePolicies reports this host call's optional quotas, not snapshot
// authority. Null means omitted; a positive value is an explicit caller quota.
type ReferenceBytePolicies struct{ MaxCarrierBytes, MaxObjectBytes, MaxReadBytes *uint64 }

// ReferenceDependencies are host capabilities, never deserialized from a snapshot.
// Nil limits select no application byte quota; nonnil zero limits are invalid.
// Supplied limits refuse work, never truncate or turn limits into completeness.
// MaxReadBytes bounds DISTINCT requested objects: explicit global semantic
// dependencies plus selected sources. It is caller policy, not a work multiplier.
type ReferenceDependencies struct {
	Artifacts       *publication.Root
	Objects         ReferenceObjects
	MaxCarrierBytes *uint64
	MaxObjectBytes  *uint64
	MaxReadBytes    *uint64
}

func (d ReferenceDependencies) validate() error {
	if d.Artifacts == nil || d.Objects == nil {
		return ErrReferenceDependency
	}
	for _, limit := range []*uint64{d.MaxCarrierBytes, d.MaxObjectBytes, d.MaxReadBytes} {
		if limit != nil && *limit == 0 {
			return ErrReferenceLimit
		}
	}
	return d.Artifacts.ValidateObjectStore()
}

// Nil means no application quota; a nonnil zero is invalid.
func exceedsReferenceLimit(size uint64, limit *uint64) bool { return limit != nil && size > *limit }
func referenceReadTotal(total, size uint64, limit *uint64) (uint64, error) {
	if size > ^uint64(0)-total {
		return 0, fmt.Errorf("%w: byte count overflow", ErrReferenceLimit)
	}
	next := total + size
	if exceedsReferenceLimit(next, limit) {
		return 0, ErrReferenceLimit
	}
	return next, nil
}

type ReferenceSource struct {
	URI    string
	Object sourceobject.Identity
}
type ReferenceMember struct {
	ID, URI, RangeSource  string
	Range, SelectionRange graph.Range
	Source                *sourceobject.Identity `json:",omitempty"`
	Status, Gap           string
}
type ReferenceTask struct {
	Ref          EvidenceRef
	Target, Root string
}

// SourceReference is inventory-owned metadata, NOT a V5 availability manifest or
// a public mixed source snapshot. Metadata is bound to the acquisition artifact;
// all fields are rederived and compared during explicit full provider replay.
type SourceReference struct {
	Version, Format               string
	Failure                       string `json:",omitempty"`
	Workspace                     string
	Context                       acquisition.AcquisitionContext
	RevisionKind, DocumentVersion string
	Acquisition                   publication.StoredObject
	Sources                       []ReferenceSource
	Members                       []ReferenceMember
	Tasks                         []ReferenceTask
}

// ReferenceExport is a view, not another evidence/storage owner. Nil Members
// selects all member bindings; non-nil selects exact IDs in caller order.
type ReferenceExportRequest struct{ Members []string }
type ReferenceExport struct {
	Validation                     string
	ContentValidation              string
	GlobalDependencies             []sourceobject.Identity
	Version, Format, Qualification string
	Workspace                      string
	Context                        acquisition.AcquisitionContext
	RevisionKind, DocumentVersion  string
	Acquisition                    publication.StoredObject
	Sources                        []ReferenceSource
	Members                        []ReferenceMember
	Tasks                          []ReferenceTask
}

// The formatting fingerprint binds instructions as well as the explicit adapter
// revision. Changes to assembly/formatter semantics require a revision bump.
func referenceFormatID() string {
	return digest([]byte(referenceFormat + "\x00" + dr.VariantEPromptPrefix + dr.MixedFolderInstructions + referenceQualification))
}
func storedIdentity(raw []byte) publication.StoredObject {
	return publication.StoredObject{ID: strings.TrimPrefix(digest(raw), "sha256:"), Bytes: len(raw)}
}
func decodeProvider(raw []byte) (provider.Record, error) {
	var r provider.Record
	if err := strictjson.RejectDuplicates(raw); err != nil {
		return r, err
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&r); err != nil {
		return r, err
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		return r, ErrInvalid
	}
	return r, r.Validate()
}

// referenceAcquisition holds source-free projection metadata and native provider
// references. Projection is producer output, not proof of replay on reopen.
type referenceAcquisition struct {
	Version    string
	Scope      Scope
	Provider   provider.RetainedRecord
	Projection Batch
}

// ReferenceBatch accepts provider.Record JSON bytes, never persists that envelope.
// Unique source/token objects precede the reference artifact and final state save;
// failures may leave unreferenced objects. No cleanup or GC is implied.
func ReferenceBatch(ctx context.Context, raw []byte, d ReferenceDependencies) (Batch, error) {
	if ctx == nil {
		return Batch{}, ErrInvalid
	}
	if err := ctx.Err(); err != nil {
		return Batch{}, err
	}
	if err := d.validate(); err != nil {
		return Batch{}, err
	}
	if exceedsReferenceLimit(uint64(len(raw)), d.MaxCarrierBytes) {
		return Batch{}, ErrReferenceLimit
	}
	r, err := decodeProvider(raw)
	if err != nil {
		return Batch{}, err
	}
	b, err := projectReference(ctx, r)
	if err != nil {
		return Batch{}, err
	}
	if err := ctx.Err(); err != nil {
		return Batch{}, err
	}
	retained, objects, err := provider.RetainRecord(r)
	if err != nil {
		return Batch{}, err
	}
	if err := ctx.Err(); err != nil {
		return Batch{}, err
	}
	artifact := referenceAcquisition{Version: referenceAcquisitionVersion, Scope: Scope{Roots: r.Scope.Roots}, Provider: retained, Projection: b}
	metadata, err := json.Marshal(artifact)
	if err != nil {
		return Batch{}, err
	}
	if exceedsReferenceLimit(uint64(len(metadata)), d.MaxCarrierBytes) {
		return Batch{}, ErrReferenceLimit
	}
	for _, object := range objects {
		if exceedsReferenceLimit(object.Identity.ByteLength, d.MaxObjectBytes) {
			return Batch{}, ErrReferenceLimit
		}
	}
	for _, object := range objects {
		if err := ctx.Err(); err != nil {
			return Batch{}, err
		}
		got, err := publishReferenceObject(ctx, d.Objects, object.Bytes)
		if err != nil {
			return Batch{}, err
		}
		if got != object.Identity {
			return Batch{}, fmt.Errorf("%w: published object identity", ErrInvalid)
		}
	}
	ref, err := publication.StoreObjectContext(ctx, d.Artifacts, acquisitionPrefix, metadata)
	if err != nil {
		return Batch{}, err
	}
	if ref != storedIdentity(metadata) {
		return Batch{}, ErrInvalid
	}
	return bindReference(b, ref), nil
}

func bindReference(b Batch, acquisition publication.StoredObject) Batch {
	b = clone(b)
	b.Reference.Acquisition = acquisition
	b.Coverage.Run = "sha256:" + acquisition.ID
	b.Coverage.Plan = b.Coverage.Run
	for i := range b.Reference.Tasks {
		t := &b.Reference.Tasks[i]
		preimage, _ := json.Marshal(struct {
			Acquisition  publication.StoredObject
			Format       string
			Target, Root string
		}{acquisition, b.Reference.Format, t.Target, t.Root})
		t.Ref = EvidenceRef(digest(preimage))
	}
	return b
}

// projectReference creates only structural selectors. Content availability and
// UTF/range validity are deliberately deferred until the member is selected.
func projectReference(ctx context.Context, r provider.Record) (Batch, error) {
	execution, err := r.Projection()
	if err != nil {
		return Batch{}, err
	}
	sources := make([]provider.RetainedSource, 0, len(r.Sources))
	for _, s := range r.Sources {
		sources = append(sources, provider.RetainedSource{Path: s.Path, URI: s.URI, LanguageID: s.LanguageID, Object: sourceobject.Identity{Digest: s.Digest, ByteLength: uint64(len(s.Content))}})
	}
	return projectReferenceMetadata(ctx, r.Scope, r.Discovery, sources, r.Failure, execution)
}
func projectReferenceMetadata(ctx context.Context, scope provider.Scope, discovery censusacquisition.Discovery, sources []provider.RetainedSource, failure string, execution acquisition.MixedExecutionResult) (Batch, error) {
	if err := ctx.Err(); err != nil {
		return Batch{}, err
	}
	ref := &SourceReference{Version: ReferenceVersion, Format: referenceFormatID(), Workspace: scope.Workspace, Context: scope.Context, RevisionKind: "CONTENT_SHA256", DocumentVersion: "NOT_REPORTED", Sources: []ReferenceSource{}, Members: []ReferenceMember{}, Tasks: []ReferenceTask{}}
	b := Batch{Reference: ref, Coverage: SourceCoverage{Denominator: "selected provider-reported symbols; acquisition and semantic completeness remain separately qualified", PlanMembers: len(discovery.Targets)}}
	byURI := map[string]provider.RetainedSource{}
	for _, s := range sources {
		if _, exists := byURI[s.URI]; exists {
			return Batch{}, ErrInvalid
		}
		byURI[s.URI] = s
		ref.Sources = append(ref.Sources, ReferenceSource{s.URI, s.Object})
	}
	if failure != "" {
		ref.Failure = "PARTIAL_OBSERVATIONS; exact failure in native evidence"
		b.Structure = &StructuralEvidence{Qualification: referenceQualification, Gaps: []string{"Partial observations only; no assignments admitted."}}
		return b, nil
	}
	display := map[string]graph.Range{}
	for i, t := range execution.Targets {
		if t.Resolution.Identity != nil && i < len(discovery.Targets) {
			rg := discovery.Targets[i].Range
			display[t.Resolution.Identity.ID] = graph.Range{Start: graph.Position(rg.Start), End: graph.Position(rg.End)}
		}
	}
	byID := map[string]ReferenceMember{}
	for _, n := range execution.Graph.Nodes {
		if _, ok := byID[n.ID]; ok {
			return Batch{}, ErrInvalid
		}
		m := ReferenceMember{ID: n.ID, URI: n.URI, Range: n.Range, SelectionRange: n.SelectionRange, RangeSource: "SERVER_REPORTED_CALL_HIERARCHY_ITEM", Status: "UNAVAILABLE", Gap: "source not supplied in selected scope"}
		if rg, ok := display[n.ID]; ok {
			m.Range = rg
			m.RangeSource = "SERVER_REPORTED_DOCUMENT_SYMBOL"
		}
		if s, ok := byURI[n.URI]; ok {
			object := s.Object
			m.Source = &object
			m.Status = "CONTENT_DEFERRED"
			m.Gap = ""
		}
		byID[m.ID] = m
		ref.Members = append(ref.Members, m)
	}
	sort.Slice(ref.Members, func(i, j int) bool { return ref.Members[i].ID < ref.Members[j].ID })
	b.Structure = &StructuralEvidence{Qualification: referenceQualification, Gaps: []string{"Structural nomination is materialized on explicit Structure reading, not cached in state.", fmt.Sprintf("Discovery complete=%t; bounded acquisition complete=%t; down/up=%d/%d", discovery.Complete, execution.AcquisitionComplete, scope.DownDepth, scope.UpDepth)}}
	for _, t := range execution.Targets {
		if t.Resolution.Identity == nil {
			continue
		}
		m, ok := byID[t.Resolution.Identity.ID]
		if !ok || m.Source == nil || m.Source.ByteLength == 0 || m.Range.Start == m.Range.End {
			continue
		}
		ref.Tasks = append(ref.Tasks, ReferenceTask{Target: t.Requested.ID, Root: m.ID})
	}
	b.Coverage.EligibleSources = len(ref.Tasks)
	return b, nil
}
func referenceRange(m ReferenceMember, raw []byte, encoding string) (string, error) {
	rg := sp.Range{Start: sp.Position(m.Range.Start), End: sp.Position(m.Range.End)}
	result, err := sp.Project([]sp.Candidate{{UnitID: m.ID, CitationID: m.ID, Role: "ENDPOINT", GraphSubjectID: m.ID, LogicalSourceID: m.URI, Range: rg, PositionEncoding: encoding, PrivacyClassification: "HOST_AUTHORIZED_LOCAL"}}, map[string]sp.Source{m.URI: {LogicalSourceID: m.URI, Digest: digest(raw), ByteLength: len(raw), Bytes: raw, Available: true}}, sp.Policy{PolicyID: referenceFormat, BodyRequested: true})
	if err != nil {
		return "", err
	}
	if len(result.Units) != 1 {
		return "", ErrInvalid
	}
	return result.Units[0].Body, nil
}

func (o *Owner) admitReference(ctx context.Context, s snapshot) (referenceAcquisition, error) {
	var zero referenceAcquisition
	if ctx == nil {
		return zero, ErrInvalid
	}
	if err := ctx.Err(); err != nil {
		return zero, err
	}
	if o.references == nil {
		return zero, ErrReferenceDependency
	}
	d := *o.references
	if err := d.validate(); err != nil {
		return zero, err
	}
	ref := s.Batch.Reference
	if ref == nil || !ref.Acquisition.Valid() {
		return zero, ErrInvalid
	}
	if exceedsReferenceLimit(uint64(ref.Acquisition.Bytes), d.MaxCarrierBytes) {
		return zero, ErrReferenceLimit
	}
	raw, err := publication.ReadObjectExactContext(ctx, d.Artifacts, acquisitionPrefix, ref.Acquisition)
	if err != nil {
		return zero, fmt.Errorf("%w: %w", ErrAcquisitionUnavailable, err)
	}
	var artifact referenceAcquisition
	if strictjson.RejectDuplicates(raw) != nil || json.Unmarshal(raw, &artifact) != nil {
		return zero, ErrInvalid
	}
	canonical, err := json.Marshal(artifact)
	if err != nil || !bytes.Equal(raw, canonical) || artifact.Version != referenceAcquisitionVersion {
		return zero, ErrInvalid
	}
	if err := provider.AdmitRetainedRecord(artifact.Provider); err != nil {
		return zero, fmt.Errorf("%w: %w", ErrInvalid, err)
	}
	p := artifact.Projection
	if p.Reference == nil || p.Source != nil || len(p.Evidence) != 0 || p.Structure == nil || len(p.Structure.Native) != 0 || (len(p.Structure.Proposal) != 0 && !bytes.Equal(p.Structure.Proposal, []byte("null"))) || p.Reference.Version != ReferenceVersion || p.Reference.Format != referenceFormatID() || p.Reference.RevisionKind != "CONTENT_SHA256" || p.Reference.DocumentVersion != "NOT_REPORTED" || p.Structure.Qualification != referenceQualification || p.Reference.Acquisition != (publication.StoredObject{}) {
		return zero, ErrInvalid
	}
	if len(p.Reference.Sources) != len(artifact.Provider.Sources) {
		return zero, ErrInvalid
	}
	for i, source := range artifact.Provider.Sources {
		if p.Reference.Sources[i] != (ReferenceSource{URI: source.URI, Object: source.Object}) {
			return zero, ErrInvalid
		}
	}
	want := bindReference(p, ref.Acquisition)
	if !reflect.DeepEqual(clone(want), clone(s.Batch)) || !reflect.DeepEqual(s.Scope, artifact.Scope) {
		return zero, ErrInvalid
	}
	if s.Status == "ready" && p.Reference.Failure != "" {
		return zero, ErrInvalid
	}
	if err := ctx.Err(); err != nil {
		return zero, err
	}
	return artifact, nil
}
func (o *Owner) validateSnapshotBatch(ctx context.Context, s snapshot, b Batch) error {
	if s.Origin == referenceOrigin {
		if b.Reference == nil {
			return ErrInvalid
		}
		s.Batch = b
		_, err := o.admitReference(ctx, s)
		return err
	}
	if b.Reference != nil {
		return ErrInvalid
	}
	return s.validateBatch(ctx, b)
}

// referenceReader owns only one Read's temporary resolution, never persisted or
// reused across calls. Parent validation is separate from object availability.
type referenceReader struct {
	ctx      context.Context
	ref      *SourceReference
	evidence *provider.ReferenceEvidence
	retained provider.RetainedRecord
	encoding string
	deps     ReferenceDependencies
	objects  map[sourceobject.Identity][]byte
	used     uint64
	global   []sourceobject.Identity
	verified map[string]bool
}

func (o *Owner) referenceReader(ctx context.Context) (*referenceReader, error) {
	artifact, err := o.admitReference(ctx, o.state)
	if err != nil {
		return nil, err
	}
	r := &referenceReader{ctx: ctx, ref: o.state.Batch.Reference, retained: artifact.Provider, deps: *o.references, objects: map[sourceobject.Identity][]byte{}, verified: map[string]bool{}}
	// Global transcript dependency is explicit and separate from source content.
	// This is the existing caller-supplied read limit, not an internal allowance.
	r.global, err = provider.GlobalReferenceObjects(artifact.Provider)
	if err != nil {
		return nil, err
	}
	var total uint64
	for _, id := range r.global {
		if exceedsReferenceLimit(id.ByteLength, r.deps.MaxObjectBytes) {
			return nil, ErrReferenceLimit
		}
		total, err = referenceReadTotal(total, id.ByteLength, r.deps.MaxReadBytes)
		if err != nil {
			return nil, err
		}
	}
	r.evidence, err = provider.ValidateRetained(artifact.Provider, r)
	if err != nil {
		return nil, err
	}
	scope := r.evidence.Scope()
	r.encoding = scope.Context.PositionEncoding
	projection, err := projectReferenceMetadata(ctx, scope, r.evidence.Discovery(), r.evidence.Sources(), r.evidence.Failure(), r.evidence.Projection())
	if err != nil {
		return nil, err
	}
	if !reflect.DeepEqual(clone(projection), clone(artifact.Projection)) || !reflect.DeepEqual(artifact.Scope.Roots, scope.Roots) {
		return nil, ErrInvalid
	}
	return r, nil
}

// Get is a per-Read capability shared by full replay and selected projection.
// It retains no bytes after Read returns and performs no provider/workspace I/O.
func (r *referenceReader) Get(id sourceobject.Identity) (sourceobject.Object, error) {
	if r.ctx == nil {
		return sourceobject.Object{}, ErrInvalid
	}
	if err := r.ctx.Err(); err != nil {
		return sourceobject.Object{}, err
	}
	if raw, ok := r.objects[id]; ok {
		return sourceobject.Object{Identity: id, Bytes: raw}, nil
	}
	if exceedsReferenceLimit(id.ByteLength, r.deps.MaxObjectBytes) {
		return sourceobject.Object{}, ErrReferenceLimit
	}
	next, err := referenceReadTotal(r.used, id.ByteLength, r.deps.MaxReadBytes)
	if err != nil {
		return sourceobject.Object{}, err
	}
	got, err := getReferenceObject(r.ctx, r.deps.Objects, id)
	if err != nil {
		return sourceobject.Object{}, err
	}
	if got.Identity != id || uint64(len(got.Bytes)) != id.ByteLength || digest(got.Bytes) != id.Digest {
		return sourceobject.Object{}, &sourceobject.Error{Code: sourceobject.CodeCorrupt}
	}
	r.objects[id] = got.Bytes
	r.used = next
	return got, nil
}

func (r *referenceReader) structure(base *StructuralEvidence) (*StructuralEvidence, error) {
	out := clone(base)
	if r.evidence.Failure() != "" {
		return out, nil
	}
	input, err := r.evidence.GroupingInput(r.ctx)
	if err != nil {
		return nil, err
	}
	raw, err := json.Marshal(r.retained)
	if err != nil {
		return nil, err
	}
	grouping, err := sg.Compute(r.ctx, input, "PROVIDER_NATIVE_REFERENCES", raw, sg.Parameters{Seed: 1, Resolution: 1})
	if err != nil {
		return nil, err
	}
	out.Proposal = grouping.Bytes()
	return out, nil
}
func validateReferenceSelection(s snapshot, items []Item, q Selection) error {
	r := &referenceReader{ref: s.Batch.Reference}
	if q.Export != nil {
		_, err := r.export(*q.Export)
		return err
	}
	for _, ref := range q.Evidence {
		found := false
		for _, it := range items {
			if it.Evidence.Ref == ref {
				found = true
				break
			}
		}
		if !found {
			return ErrInvalid
		}
	}
	if q.Packet != nil {
		p := q.Packet
		if s.Status == "canceled" {
			return ErrCanceled
		}
		if s.Status != "ready" {
			return ErrInvalid
		}
		found := false
		for _, it := range items {
			if it.Task == p.Task {
				found = true
				break
			}
		}
		if !found {
			return ErrStale
		}
		seen := map[string]bool{}
		for _, id := range p.Members {
			if seen[id] {
				return ErrInvalid
			}
			seen[id] = true
			if _, err := r.member(id); err != nil {
				return err
			}
		}
		for _, sel := range p.Sections {
			switch sel.Section {
			case "member", "member-info":
				if _, err := r.member(sel.MemberID); err != nil {
					return err
				}
			case "root", "manifest", "dependencies":
				if sel.MemberID != "-" {
					return ErrInvalid
				}
			default:
				return ErrInvalid
			}
		}
	}
	return nil
}

// Source dependencies are selection intent, not persisted validation truth.
// Every new answer/review rechecks global correspondence, root and declared context.
func (r *referenceReader) validateSubmission(items []Item, groups GroupingView, id TaskID, answer Answer) error {
	check := func(ref EvidenceRef, members []string) error {
		var root string
		for _, task := range r.ref.Tasks {
			if task.Ref == ref {
				root = task.Root
				break
			}
		}
		if root == "" {
			return ErrInvalid
		}
		seen := map[string]bool{}
		for _, member := range members {
			if seen[member] {
				return ErrInvalid
			}
			seen[member] = true
			if _, err := r.member(member); err != nil {
				return err
			}
		}
		seen[root] = true
		for member := range seen {
			m, err := r.member(member)
			if err != nil {
				return err
			}
			if m.Source == nil {
				return ErrInvalid
			}
			if _, err = r.body(m); err != nil {
				return err
			}
		}
		return nil
	}
	if id == groups.Task.ID {
		if len(answer.ReferenceMembers) != 0 {
			return ErrInvalid
		}
		for _, item := range items {
			if item.Reviewed != nil {
				if err := check(item.Evidence.Ref, item.Reviewed.ReferenceMembers); err != nil {
					return err
				}
			}
		}
		return nil
	}
	for _, item := range items {
		if item.Task.ID == id {
			members := answer.ReferenceMembers
			if item.Task.Kind == "review" {
				if item.Candidate == nil {
					return ErrInvalid
				}
				members = item.Candidate.ReferenceMembers
				if len(answer.ReferenceMembers) != 0 && !reflect.DeepEqual(answer.ReferenceMembers, members) {
					return ErrInvalid
				}
			}
			return check(item.Evidence.Ref, members)
		}
	}
	return ErrStale
}

func (r *referenceReader) member(id string) (ReferenceMember, error) {
	for _, m := range r.ref.Members {
		if m.ID == id {
			return m, nil
		}
	}
	return ReferenceMember{}, ErrInvalid
}
func (r *referenceReader) body(m ReferenceMember) (string, error) {
	if m.Status == "UNAVAILABLE" {
		return "", nil
	}
	if m.Source == nil {
		return "", ErrInvalid
	}
	object, err := r.Get(*m.Source)
	if err != nil {
		return "", fmt.Errorf("inventory source %s: %w", m.ID, err)
	}
	body, err := referenceRange(m, object.Bytes, r.encoding)
	if err == nil && r.verified != nil {
		r.verified[m.URI] = true
	}
	return body, err
}
func (r *referenceReader) validation() string {
	if r.evidence != nil && r.evidence.Failure() != "" {
		return partialValidation
	}
	return replayValidation
}
func (r *referenceReader) export(q ReferenceExportRequest) (*ReferenceExport, error) {
	out := &ReferenceExport{Validation: r.validation(), ContentValidation: "DEFERRED_NOT_READ", GlobalDependencies: r.global, Version: ReferenceVersion, Format: r.ref.Format, Qualification: referenceQualification, Workspace: r.ref.Workspace, Context: r.ref.Context, RevisionKind: r.ref.RevisionKind, DocumentVersion: r.ref.DocumentVersion, Acquisition: r.ref.Acquisition, Sources: []ReferenceSource{}, Members: []ReferenceMember{}}
	ids := q.Members
	if ids == nil {
		for _, m := range r.ref.Members {
			ids = append(ids, m.ID)
		}
	}
	seen := map[string]bool{}
	sources := map[string]bool{}
	for _, id := range ids {
		if seen[id] {
			return nil, ErrInvalid
		}
		seen[id] = true
		m, err := r.member(id)
		if err != nil {
			return nil, err
		}
		out.Members = append(out.Members, m)
		sources[m.URI] = true
	}
	for _, s := range r.ref.Sources {
		if q.Members == nil || sources[s.URI] {
			out.Sources = append(out.Sources, s)
		}
	}
	out.Tasks = []ReferenceTask{}
	for _, task := range r.ref.Tasks {
		if seen[task.Root] {
			out.Tasks = append(out.Tasks, task)
		}
	}
	return out, nil
}

func (r *referenceReader) sections(e Evidence, q PacketRequest) (Evidence, string, []string, []reading.Section, error) {
	var selector *ReferenceTask
	for i := range r.ref.Tasks {
		if r.ref.Tasks[i].Ref == e.Ref {
			selector = &r.ref.Tasks[i]
			break
		}
	}
	if selector == nil {
		return e, "", nil, nil, ErrInvalid
	}
	root, err := r.member(selector.Root)
	if err != nil {
		return e, "", nil, nil, err
	}
	ids := make([]string, 0, len(r.ref.Members))
	for _, m := range r.ref.Members {
		ids = append(ids, m.ID)
	}
	// Validate ALL requested selectors before any source lookup.
	for _, id := range q.Members {
		if _, err := r.member(id); err != nil {
			return e, "", nil, nil, err
		}
	}
	for _, s := range q.Sections {
		switch s.Section {
		case "member", "member-info":
			if _, err := r.member(s.MemberID); err != nil {
				return e, "", nil, nil, err
			}
		case "root", "manifest", "dependencies":
			if s.MemberID != "-" {
				return e, "", nil, nil, ErrInvalid
			}
		default:
			return e, "", nil, nil, ErrInvalid
		}
	}
	// Reserve the complete distinct-object selection before the first Get. This
	// is a read policy, never an acquisition completeness or truncation rule.
	needed := map[sourceobject.Identity]bool{}
	reserve := func(m ReferenceMember) error {
		if m.Status == "UNAVAILABLE" {
			return nil
		}
		if m.Source == nil {
			return ErrInvalid
		}
		needed[*m.Source] = true
		return nil
	}
	if err := reserve(root); err != nil {
		return e, "", nil, nil, err
	}
	for _, id := range q.Members {
		m, _ := r.member(id)
		if err := reserve(m); err != nil {
			return e, "", nil, nil, err
		}
	}
	for _, s := range q.Sections {
		if s.Section == "member" {
			m, _ := r.member(s.MemberID)
			if err := reserve(m); err != nil {
				return e, "", nil, nil, err
			}
		}
	}
	total := r.used
	for id := range needed {
		if _, ok := r.objects[id]; ok {
			continue
		}
		if exceedsReferenceLimit(id.ByteLength, r.deps.MaxObjectBytes) {
			return e, "", nil, nil, ErrReferenceLimit
		}
		total, err = referenceReadTotal(total, id.ByteLength, r.deps.MaxReadBytes)
		if err != nil {
			return e, "", nil, nil, err
		}
	}
	execution := r.evidence.Projection()
	var directional any
	for _, t := range execution.Targets {
		if t.Requested.ID == selector.Target {
			directional = struct{ Outgoing, Incoming any }{t.Outgoing, t.Incoming}
			break
		}
	}
	if directional == nil {
		return e, "", nil, nil, ErrInvalid
	}
	manifest := struct {
		Version, Format, Qualification string
		Workspace                      string
		Context                        acquisition.AcquisitionContext
		RevisionKind, DocumentVersion  string
		Acquisition                    publication.StoredObject
		Selector                       ReferenceTask
		Members                        []ReferenceMember
	}{ReferenceVersion, r.ref.Format, referenceQualification, r.ref.Workspace, r.ref.Context, r.ref.RevisionKind, r.ref.DocumentVersion, r.ref.Acquisition, *selector, r.ref.Members}
	selected := q.Members
	if selected == nil {
		selected = []string{}
	}
	sections, err := reading.Assemble(selected, q.Sections, func(sel reading.Selection) (reading.Section, error) {
		s := reading.Section{Section: sel.Section, MemberID: sel.MemberID, Status: "COMPLETE", ContentPath: "retained provider reference/" + sel.Section}
		if sel.MemberID == "-" {
			s.MemberID = root.ID
		}
		switch sel.Section {
		case "root", "member":
			m := root
			if sel.Section == "member" {
				m, _ = r.member(sel.MemberID)
			}
			body, err := r.body(m)
			if err != nil {
				return s, err
			}
			s.Content = []byte(body)
			s.Status = m.Status
			if s.Status == "CONTENT_DEFERRED" {
				s.Status = "COMPLETE"
				if body == "" {
					s.Status = "EMPTY"
				}
			}
		case "member-info":
			m, _ := r.member(sel.MemberID)
			s.Content, _ = json.Marshal(m)
		case "manifest":
			s.Content, _ = json.Marshal(manifest)
		case "dependencies":
			s.Content, _ = json.Marshal(directional)
		default:
			return s, ErrInvalid
		}
		return s, nil
	})
	if err != nil {
		return e, "", nil, nil, err
	}
	// The formatter receives only selected delivery, plus reference membership.
	// Exact request identity includes task revision and selection, not page size.
	packet, _ := json.Marshal(struct {
		Manifest any
		Task     Task
		Members  []string
		Sections []PacketSelection
		Delivery []reading.Section
	}{manifest, q.Task, q.Members, q.Sections, sections})
	body, err := r.body(root)
	if err != nil {
		return e, "", nil, nil, err
	}
	u := SourceUnit{Version: tp.PrivateSourceVersion, ID: string(e.Ref), InputID: root.ID, URI: root.URI, SourceDigest: root.Source.Digest, Body: body, ClaimCeiling: tp.PrivateSourceCeiling, Workspace: r.evidence.Scope().Workspace, SessionID: r.evidence.Scope().Context.SessionID, Generation: r.evidence.Scope().Context.Generation, PositionEncoding: r.encoding, SymbolID: root.ID, Revision: root.Source.Digest, DocumentVersion: "NOT_REPORTED"}
	u.DisplayRange = qt.Range{Start: qt.Position(root.Range.Start), End: qt.Position(root.Range.End)}
	u.SelectionRange = qt.Range{Start: qt.Position(root.SelectionRange.Start), End: qt.Position(root.SelectionRange.End)}
	request, err := dr.FormatMixedFolderRequestUnbounded(u, packet)
	if err != nil {
		return e, "", nil, nil, err
	}
	trace, _ := json.Marshal(manifest)
	e.Unit = u
	e.Request = request
	e.Trace = trace
	return e, root.ID, ids, sections, nil
}
