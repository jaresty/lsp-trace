package inventory

import (
	context "context"
	json "encoding/json"
	errors "errors"
	fmt "fmt"
	"lsp-trace/census"
	acquisition "lsp-trace/internal/acquisition"
	"lsp-trace/internal/capturegit"
	graph "lsp-trace/internal/graph"
	publication "lsp-trace/internal/publication"
	sourceobject "lsp-trace/internal/sourceobject"
	sp "lsp-trace/internal/sourceprojection"
	"lsp-trace/structure"
	reflect "reflect"
	strings "strings"
)

const ReferenceVersion = "lsp-trace.inventory-capture-reference.v5"

const referenceAcquisitionVersion = "lsp-trace.inventory-capture-acquisition.v1"

const metadataValidation = "REFERENCE_METADATA_BOUND; SEMANTIC_AND_CONTENT_VALIDATION_DEFERRED"

const replayValidation = "GLOBAL_SEMANTIC_CORRESPONDENCE_VALIDATED; SOURCE_CONTENT_VALIDATION_SELECTED_ONLY"

const partialValidation = "PARTIAL_LOCAL_CORRESPONDENCE_VALIDATED; GLOBAL_REPLAY_NOT_COMPLETED"

const referenceOrigin runOrigin = "source-reference"

const acquisitionPrefix = census.CaptureArtifactPrefix

const referenceFormat = "inventory-provider-selected-reading.v4"

const referenceQualification = "Capture result-payload observations, not native wire frames or authenticated custody. CONTENT_SHA256 revision; managed document version NOT_REPORTED; ANALYZED_VERSION_UNVERIFIED; authority=0; accepted=false; completeness=UNKNOWN; absence=PROHIBITED. Exact capture replay and source-qualified occurrences bind selectors; committed Git content, digest, length, encoding and extents are checked freshly when read. Membership and numerical nominations are structural context, not feature identity."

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

// getReferenceObject cannot preempt a synchronous legacy callback. It checks
// cancellation before and after that callback; production Store uses GetContext.
func getReferenceObject(ctx context.Context, objects ReferenceObjects, id sourceobject.Identity) (sourceobject.Object, error) {
	ctx = withoutInventoryReadScope(ctx)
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
	NodeID                string `json:",omitempty"`
	PositionEncoding      string `json:",omitempty"`
	LanguageID            string `json:",omitempty"`
	ID, URI, RangeSource  string
	Range, SelectionRange graph.Range
	Source                *sourceobject.Identity `json:",omitempty"`
	Status, Gap           string
	Occurrence            string                `json:",omitempty"`
	Support               bool                  `json:",omitempty"`
	Provenance            *census.CaptureSymbol `json:",omitempty"`
}

type ReferenceTask struct {
	Ref                     EvidenceRef
	Community               string
	SelectorKind            string
	Occurrence              string `json:",omitempty"`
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

// referenceAcquisition is an operation-local inventory projection, never a stored
// census artifact. Its Projection must still match fresh native replay.
type referenceAcquisition struct {
	Version    string
	Scope      Scope
	Projection Batch
	capture    *structure.CaptureResult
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
	if ctx == nil || o.references == nil || s.Batch.Reference == nil {
		return zero, ErrInvalid
	}
	if err := o.references.validate(); err != nil {
		return zero, err
	}
	if s.Partition == nil {
		if s.Status != "failed" && s.Status != "canceled" {
			return zero, ErrInvalid
		}
		deps := census.Dependencies{Artifacts: o.references.Artifacts, Objects: o.references.Objects}
		var result structure.CaptureResult
		var err error
		if scope := inventoryReadScope(ctx); scope != nil {
			result, err = structure.DeriveCaptureForInventoryRead(withoutInventoryReadScope(ctx), s.Batch.Reference.Acquisition, deps, structure.CaptureRequest{}, scope)
		} else {
			result, err = structure.DeriveCapture(ctx, s.Batch.Reference.Acquisition, deps, structure.CaptureRequest{})
		}
		if err != nil {
			return zero, err
		}
		b, _, err := capturePreparation(result)
		if err != nil {
			return zero, err
		}
		if !reflect.DeepEqual(clone(b), clone(s.Batch)) || !reflect.DeepEqual(s.Scope.Roots, result.Scope.Roots) {
			return zero, ErrInvalid
		}
		return referenceAcquisition{Version: referenceAcquisitionVersion, Scope: s.Scope, Projection: b, capture: &result}, ctx.Err()
	}
	raw, err := resolvePartition(ctx, s.Partition, *o.references)
	if err != nil {
		return zero, err
	}
	var result structure.CaptureResult
	if err = json.Unmarshal(raw, &result); err != nil {
		return zero, err
	}
	if result.Capture != s.Batch.Reference.Acquisition {
		return zero, ErrInvalid
	}
	deps := census.Dependencies{Artifacts: o.references.Artifacts, Objects: o.references.Objects}
	if scope := inventoryReadScope(ctx); scope != nil {
		err = structure.RevalidateCaptureForInventoryRead(withoutInventoryReadScope(ctx), result, deps, scope)
	} else {
		err = structure.RevalidateCapture(ctx, result, deps)
	}
	if err != nil {
		return zero, fmt.Errorf("%w: %w", ErrInvalid, err)
	}
	b, p, err := capturePreparation(result)
	if err != nil {
		return zero, err
	}
	p.Detail = s.Partition.Detail
	p.StructureSHA256 = s.Partition.StructureSHA256
	if !reflect.DeepEqual(clone(b), clone(s.Batch)) || !reflect.DeepEqual(clone(p), clone(*s.Partition)) || !reflect.DeepEqual(s.Scope.Roots, result.Scope.Roots) {
		return zero, fmt.Errorf("%w: capture selector/source binding", ErrInvalid)
	}
	if s.Status == "ready" && len(p.Tasks) == 0 {
		return zero, ErrInvalid
	}
	return referenceAcquisition{Version: referenceAcquisitionVersion, Scope: s.Scope, Projection: b, capture: &result}, ctx.Err()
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

// admitReopenReference performs one complete admission for this reopen. With a
// partition, reader construction already validates the batch, partition, roots
// and fresh capture replay through its operation-local object store. Keep that
// reader only for the existing explicit handoffs; ordinary reopen discards it.
func (o *Owner) admitReopenReference(ctx context.Context, s snapshot, forRead bool) (*referenceReader, error) {
	switch s.Status {
	case "ready":
		if s.Failure != "" || s.Batch.Source != nil && s.Batch.Source.Failure != "" {
			return nil, ErrInvalid
		}
	case "failed", "canceled":
	default:
		return nil, ErrInvalid
	}
	if s.Partition == nil {
		// Failed/canceled preparation can retain a nonempty batch without a
		// partition. It still requires fresh derivation and exact projection
		// correspondence, but has no reader to hand off. Empty batches retain
		// their existing diagnostic-only admission behavior.
		if s.Status == "ready" || !reflect.DeepEqual(s.Batch, Batch{}) {
			return nil, o.validateSnapshotBatch(ctx, s, s.Batch)
		}
		return nil, nil
	}
	if forRead {
		return o.referenceReaderForRead(ctx, s)
	}
	return o.referenceReaderFor(ctx, s)
}

// referenceReader owns temporary resolution for one read operation, never
// persisted. An explicit ReadOperation may hand off reopen admission to its one
// delivery after freshly checking dependencies. Ordinary reads construct anew.
type referenceReader struct {
	ctx       context.Context
	ref       *SourceReference
	encoding  string
	deps      ReferenceDependencies
	objects   map[sourceobject.Identity][]byte
	resolved  []sourceobject.Identity // First-resolution order, including non-global dependencies.
	used      uint64
	global    []sourceobject.Identity
	verified  map[string]bool
	partition *preparationDocument
	capture   *structure.CaptureResult
	// Supplied only on the local copy used by one submission validation.
	bodyScope *capturegit.ReadScope
}

func (o *Owner) referenceReader(ctx context.Context) (*referenceReader, error) {
	return o.referenceReaderFor(ctx, o.state)
}

var testHookReferenceReaderFor func()

func (o *Owner) referenceReaderFor(ctx context.Context, state snapshot) (*referenceReader, error) {
	return o.referenceReaderForRead(withoutInventoryReadScope(ctx), state)
}

// Only inventory read admission/delivery may retain the private carrier. All
// ordinary readers (including submission) enter through referenceReaderFor.
func (o *Owner) referenceReaderForRead(ctx context.Context, state snapshot) (*referenceReader, error) {
	if testHookReferenceReaderFor != nil {
		testHookReferenceReaderFor()
	}
	return o.captureReferenceReader(ctx, state)
}

func (o *Owner) captureReferenceReader(ctx context.Context, state snapshot) (*referenceReader, error) {
	if o.references == nil {
		return nil, ErrReferenceDependency
	}
	r := &referenceReader{ctx: ctx, deps: *o.references, objects: map[sourceobject.Identity][]byte{}, verified: map[string]bool{}}
	dependencies := *o.references
	dependencies.Objects = r
	admitted := &Owner{references: &dependencies}
	bound, err := admitted.admitReference(ctx, state)
	if err != nil {
		return nil, err
	}
	r.ref, r.partition, r.capture, r.encoding = effectiveReference(state), state.Partition, bound.capture, bound.capture.Encoding
	r.global = append([]sourceobject.Identity(nil), r.resolved...)
	return r, nil
}

// A read capability cannot publish capture evidence.
func (r *referenceReader) Publish([]byte) (sourceobject.Identity, error) {
	return sourceobject.Identity{}, ErrUnsupported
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
	got, err := getReferenceObject(withoutInventoryReadScope(r.ctx), r.deps.Objects, id)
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
	out.CaptureRoots = clone(r.partition.CaptureRoots)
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
	// Admission has already completed with its own fresh verification. Share only
	// body-validation bytes, and release them before the caller applies or saves.
	local := *r
	local.bodyScope = capturegit.NewReadScope(withoutInventoryReadScope(r.ctx))
	defer local.bodyScope.Close()
	check := local.validateGroupSources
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
	if r.capture == nil {
		return "", ErrInvalid
	}
	return r.captureBody(m)
}
func (r *referenceReader) validation() string {
	return "EXACT_CAPTURE_REPLAY_VALIDATED; SOURCE_CONTENT_VALIDATION_SELECTED_ONLY"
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
