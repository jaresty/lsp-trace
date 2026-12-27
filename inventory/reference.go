package inventory

import (
	bytes "bytes"
	context "context"
	json "encoding/json"
	errors "errors"
	fmt "fmt"
	io "io"
	acquisition "lsp-trace/internal/acquisition"
	provider "lsp-trace/internal/acquisition/provider"
	censusacquisition "lsp-trace/internal/censusacquisition"
	graph "lsp-trace/internal/graph"
	publication "lsp-trace/internal/publication"
	sourceobject "lsp-trace/internal/sourceobject"
	sp "lsp-trace/internal/sourceprojection"
	strictjson "lsp-trace/internal/strictjson"
	sg "lsp-trace/internal/structuralgrouping"
	reflect "reflect"
	sort "sort"
	strings "strings"
)

const ReferenceVersion = "lsp-trace.inventory-provider-reference.v4"

const referenceAcquisitionVersion = "lsp-trace.inventory-provider-acquisition.v4"

const metadataValidation = "REFERENCE_METADATA_BOUND; SEMANTIC_AND_CONTENT_VALIDATION_DEFERRED"

const replayValidation = "GLOBAL_SEMANTIC_CORRESPONDENCE_VALIDATED; SOURCE_CONTENT_VALIDATION_SELECTED_ONLY"

const partialValidation = "PARTIAL_LOCAL_CORRESPONDENCE_VALIDATED; GLOBAL_REPLAY_NOT_COMPLETED"

const referenceOrigin runOrigin = "source-reference"

const acquisitionPrefix = "inventory-provider-"

const referenceFormat = "inventory-provider-selected-reading.v4"

const referenceQualification = "Provider result-payload observations, not native wire frames or authenticated custody. CONTENT_SHA256 revision; managed document version NOT_REPORTED; ANALYZED_VERSION_UNVERIFIED; authority=0; accepted=false; completeness=UNKNOWN; absence=PROHIBITED. D/R/CALLS and frontiers derive from globally replayed protocol evidence and native source bindings; source content and ranges are verified only when selected. Membership and numerical nominations are structural context, not feature identity."

var ErrReferenceDependency = errors.New("inventory: host reference dependency required")

var ErrAcquisitionUnavailable = errors.New("inventory: retained acquisition unavailable or corrupt")

// Persist safe local classifications, not provider-authored error text which
// can itself contain source. Exact observed errors live in native evidence objects.
func referenceFailure(err, contextErr error) string {
	if contextErr != nil {
		return contextErr.Error()
	}
	if errors.Is(err, errNoEligible) {
		return errNoEligible.Error()
	}
	if errors.Is(err, ErrReferenceDependency) {
		return ErrReferenceDependency.Error()
	}
	if errors.Is(err, ErrAcquisitionUnavailable) {
		return ErrAcquisitionUnavailable.Error()
	}
	for _, code := range []sourceobject.Code{sourceobject.CodeMissing, sourceobject.CodeCorrupt, sourceobject.CodePermission, sourceobject.CodePolicy, sourceobject.CodeLimit} {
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

// ReferenceDependencies are host capabilities, never deserialized from a snapshot.
// Common inventory imposes no application byte quota.
type ReferenceDependencies struct {
	Artifacts *publication.Root
	Objects   ReferenceObjects
}

func (d ReferenceDependencies) validate() error {
	if d.Artifacts == nil || d.Objects == nil {
		return ErrReferenceDependency
	}
	return d.Artifacts.ValidateObjectStore()
}

// referenceReadTotal checks representability, not an application byte quota.
func referenceReadTotal(total, size uint64) (uint64, error) {
	if size > ^uint64(0)-total {
		return 0, fmt.Errorf("%w: reference byte count overflow", ErrInvalid)
	}
	return total + size, nil
}

type ReferenceSource struct {
	URI    string
	Object sourceobject.Identity
}

type ReferenceMember struct {
	NodeID                string `json:",omitempty"` // New format: native node, distinct from qualified endpoint ID.
	PositionEncoding      string `json:",omitempty"`
	LanguageID            string `json:",omitempty"`
	ID, URI, RangeSource  string
	Range, SelectionRange graph.Range
	Source                *sourceobject.Identity `json:",omitempty"`
	Status, Gap           string
}

type ReferenceTask struct {
	Ref                     EvidenceRef
	Community               string
	Roots, Targets, Members []string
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
func referenceFormatID() string { return groupFormatID() }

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
	b.Structure = &StructuralEvidence{Qualification: referenceQualification, Gaps: []string{"The exact provisional partition is computed before ready and retained in the inventory snapshot.", fmt.Sprintf("Discovery complete=%t; bounded acquisition complete=%t; down/up=%d/%d", discovery.Complete, execution.AcquisitionComplete, scope.DownDepth, scope.UpDepth)}}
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
	// Non-reference origins are outside this experimental product slice.
	return ErrUnsupported
}

// referenceReader owns temporary resolution for one read operation, never
// persisted. An explicit ReadOperation may hand off reopen admission to its one
// delivery after freshly checking dependencies. Ordinary reads construct anew.
type referenceReader struct {
	ctx       context.Context
	ref       *SourceReference
	evidence  *provider.ReferenceEvidence
	retained  provider.RetainedRecord
	encoding  string
	deps      ReferenceDependencies
	objects   map[sourceobject.Identity][]byte
	resolved  []sourceobject.Identity // First-resolution order, including non-global dependencies.
	used      uint64
	global    []sourceobject.Identity
	verified  map[string]bool
	partition *preparationDocument
	document  *sg.Document // Immutable decoded input, only after this operation's full admission.
}

func (o *Owner) referenceReader(ctx context.Context) (*referenceReader, error) {
	return o.referenceReaderFor(ctx, o.state)
}

var testHookReferenceReaderFor func()

func (o *Owner) referenceReaderFor(ctx context.Context, state snapshot) (*referenceReader, error) {
	if testHookReferenceReaderFor != nil {
		testHookReferenceReaderFor()
	}
	artifact, err := o.admitReference(ctx, state)
	if err != nil {
		return nil, err
	}
	r := &referenceReader{ctx: ctx, ref: state.Batch.Reference, retained: artifact.Provider, deps: *o.references, objects: map[sourceobject.Identity][]byte{}, verified: map[string]bool{}}
	// Global transcript dependency is explicit and separate from source content.
	r.global, err = provider.GlobalReferenceObjects(artifact.Provider)
	if err != nil {
		return nil, err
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
	if state.Partition != nil {
		if _, err := resolvePartition(ctx, state.Partition, *o.references); err != nil {
			return nil, err
		}
		if err := validatePartition(ctx, state.Partition, state.Batch.Reference); err != nil {
			return nil, err
		}
		var d sg.Document
		if err := json.Unmarshal(state.Partition.Structure, &d); err != nil {
			return nil, err
		}
		input, err := r.evidence.GroupingInput(ctx)
		if err != nil {
			return nil, err
		}
		raw, _ := json.Marshal(r.retained)
		if !reflect.DeepEqual(clone(input), clone(d.Input)) || !bytes.Equal(raw, d.Evidence) {
			return nil, ErrInvalid
		}
		roots, err := prepareRoots(ctx, input, r.evidence.Projection())
		if err != nil {
			return nil, err
		}
		if !reflect.DeepEqual(roots, state.Partition.Roots) {
			return nil, ErrInvalid
		}
		r.partition = state.Partition
		r.document = &d
		r.ref = effectiveReference(state)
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
	next, err := referenceReadTotal(r.used, id.ByteLength)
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
	r.resolved = append(r.resolved, id)
	r.used = next
	return got, nil
}

func (r *referenceReader) structure(base *StructuralEvidence) (*StructuralEvidence, error) {
	out := clone(base)
	if out == nil {
		out = &StructuralEvidence{Qualification: referenceQualification}
	}
	if r.partition == nil {
		return out, nil
	}
	// Full proposal is an explicit paginated detail selection, never implicit.
	out.Proposal = nil
	out.Native = nil
	out.Roots = clone(r.partition.Roots)
	for _, c := range r.partition.Communities {
		g := StructuralCommunity{ID: c.ID, Members: clone(c.Members), Targets: clone(c.Targets), Disposition: "NO_ELIGIBLE_SOURCE"}
		if len(c.Targets) == 0 {
			g.Disposition = "NO_SELECTED_TARGET"
		}
		for _, task := range r.partition.Tasks {
			if task.Community == c.ID {
				g.Disposition = "DESCRIBE_TASK"
				g.Evidence = task.Ref
			}
		}
		out.Communities = append(out.Communities, g)
	}
	return out, nil
}

func validateReferenceSelection(s snapshot, items []Item, q Selection) error {
	r := &referenceReader{ref: effectiveReference(s)}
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
	check := r.validateGroupSources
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
	encoding := r.encoding
	if m.PositionEncoding != "" {
		encoding = m.PositionEncoding
	}
	body, err := referenceRange(m, object.Bytes, encoding)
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
	out := &ReferenceExport{Validation: r.validation(), ContentValidation: "DEFERRED_NOT_READ", GlobalDependencies: r.global, Version: r.ref.Version, Format: r.ref.Format, Qualification: referenceQualification, Workspace: r.ref.Workspace, Context: r.ref.Context, RevisionKind: r.ref.RevisionKind, DocumentVersion: r.ref.DocumentVersion, Acquisition: r.ref.Acquisition, Sources: []ReferenceSource{}, Members: []ReferenceMember{}}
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
		include := false
		for _, id := range task.Members {
			include = include || seen[id]
		}
		if include {
			out.Tasks = append(out.Tasks, task)
		}
	}
	return out, nil
}
