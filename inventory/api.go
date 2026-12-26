// Package inventory is the common, single-owner application API for new inventory
// runs. Acquisition and actor execution belong to the host, not this state machine.
package inventory

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"unicode/utf8"

	"lsp-trace/internal/acquisition/provider"
	dr "lsp-trace/internal/describerequest"
	pa "lsp-trace/internal/partitionaccounting"
	tp "lsp-trace/internal/targetpacket"
)

type RunID string
type TaskID string
type Revision uint64
type EvidenceRef string

// Aliases preserve the existing transport-neutral evidence representation.
type SourceUnit = tp.PrivateSourceUnit
type Request = dr.Record
type SourceCoverage = pa.Coverage

type Scope struct{ Roots []string }
type Evidence struct {
	Ref      EvidenceRef
	Unit     SourceUnit
	Request  Request
	Trace    []byte         // Original bytes, not re-encoded JSON.
	Retained *RetainedInput `json:",omitempty"` // Explicit original V3/V4 backing, persisted with this evidence.
}

// StructuralEvidence is an acquisition-produced nomination plus its original
// native carrier. It is never a semantic proposal or an accepted group.
type StructuralEvidence struct {
	Qualification string
	Native        []byte
	Proposal      json.RawMessage
	Gaps          []string
}
type Batch struct {
	Reference *SourceReference    `json:",omitempty"` // Provider-only reference metadata; no task bodies.
	Source    *provider.Record    `json:",omitempty"` // Persistent result-payload observations, never execution authority.
	Structure *StructuralEvidence `json:",omitempty"`
	Evidence  []Evidence
	Coverage  SourceCoverage
}
type Acquire func(context.Context, Scope) (Batch, error)
type Task struct {
	ID       TaskID
	Kind     string
	Revision Revision
	Evidence EvidenceRef
}
type Candidate struct {
	ID               string
	Revision         Revision
	Author           string
	Description      []byte   // Exact submitted semantic JSON.
	ReferenceMembers []string `json:",omitempty"` // Claim-critical content intent, never cached validation.
}
type Decision struct {
	Candidate string
	Approve   bool
	Reason    string
}

// Actor must be derived by the trusted host from the actual execution identity,
// not accepted from model-authored JSON. Distinct strings alone do not prove
// independent execution. The host dispatches author and reviewer separately.
type Answer struct {
	Actor            string
	Description      []byte
	Grouping         []byte // Exact group proposal JSON; mutually exclusive with Description/Review.
	Review           *Decision
	ReferenceMembers []string `json:",omitempty"` // Reference route only; root is always required.
}

// Rejection is only the latest rejected attempt for an evidence record, not history.
// Candidate identity, task revision, and description content digest are distinct.
type Rejection struct {
	Candidate Candidate
	Feedback  Decision
}

type Item struct {
	lastRejection *Rejection
	Evidence      Evidence
	Task          Task
	Candidate     *Candidate
	Reviewed      *Candidate // Last approved revision remains visible during correction.
	Feedback      *Decision
}
type Receipt struct {
	Task      TaskID
	Revision  Revision
	Duplicate bool
}

var (
	ErrInvalid     = errors.New("inventory: invalid evidence, answer or state")
	ErrUnsupported = errors.New("inventory: unsupported packet contract")
	ErrStale       = errors.New("inventory: stale task, revision or conflicting retry")
	ErrCanceled    = errors.New("inventory: run canceled")
	ErrExists      = errors.New("inventory: run already exists")
)

type submission struct {
	Task     TaskID
	Revision Revision
	Answer   Answer
}
type runOrigin string

// The zero value is the existing generic/source route; omit it to preserve
// canonical bytes and digests of existing snapshots.
const retainedStartOrigin runOrigin = "retained-start"

type snapshot struct {
	Version         int
	Origin          runOrigin `json:",omitempty"`
	Run             RunID
	Scope           Scope
	Status, Failure string
	Batch           Batch
	Submissions     []submission
}
type envelope struct {
	Digest string
	State  snapshot
}

// Owner serializes operations for ONE run. The host must not create a second
// live Owner (or another process) for the same path. Reopen is a handoff after
// the previous owner has stopped. No filesystem lock or multi-process CAS exists.
type Owner struct {
	mu         sync.Mutex
	path       string
	acquire    Acquire
	state      snapshot
	cancel     context.CancelFunc
	references *ReferenceDependencies
}

// NewReference opts into provider-record reference persistence. The acquire
// callback must return ReferenceBatch; the host retains dependency ownership.
func NewReference(path string, acquire Acquire, dependencies ReferenceDependencies) (*Owner, error) {
	if err := dependencies.validate(); err != nil {
		return nil, err
	}
	o, err := newOwner(path, acquire, referenceOrigin)
	if err != nil {
		return nil, err
	}
	o.references = &dependencies
	return o, nil
}

func New(path string, acquire Acquire) (*Owner, error) {
	return newOwner(path, acquire, "")
}

// NewRetained creates an Owner for a retained-start run. Acquisition must
// return a current provider record and its shared SourceBatch projection for the run scope.
func NewRetained(path string, acquire Acquire) (*Owner, error) {
	return newOwner(path, acquire, retainedStartOrigin)
}

func newOwner(path string, acquire Acquire, origin runOrigin) (*Owner, error) {
	if path == "" || acquire == nil {
		return nil, ErrInvalid
	}
	path, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	if _, err = os.Lstat(path); err == nil {
		return nil, ErrExists
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	return &Owner{path: path, acquire: acquire, state: snapshot{Origin: origin}}, nil
}
func digest(b []byte) string { s := sha256.Sum256(b); return "sha256:" + hex.EncodeToString(s[:]) }
func clone[T any](v T) T     { b, _ := json.Marshal(v); var out T; _ = json.Unmarshal(b, &out); return out }
func validScope(s Scope) bool {
	if len(s.Roots) == 0 {
		return false
	}
	for _, r := range s.Roots {
		if strings.TrimSpace(r) == "" {
			return false
		}
	}
	return true
}
func (o *Owner) Start(ctx context.Context, scope Scope) (RunID, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.state.Run != "" {
		return "", ErrExists
	}
	if !validScope(scope) || o.acquire == nil {
		return "", ErrInvalid
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	var id [16]byte
	if _, err := rand.Read(id[:]); err != nil {
		return "", err
	}
	s := snapshot{Version: 1, Origin: o.state.Origin, Run: RunID(hex.EncodeToString(id[:])), Scope: clone(scope), Status: "acquiring"}
	if s.Origin == referenceOrigin {
		s.Version = 2
	}
	if err := o.save(ctx, s); err != nil {
		return "", err
	}
	o.state = s
	active, cancel := context.WithCancel(ctx)
	o.cancel = cancel
	go o.acquisition(active, clone(scope))
	return s.Run, nil
}
func (o *Owner) acquisition(ctx context.Context, scope Scope) {
	b, err := o.acquire(ctx, scope)
	o.mu.Lock()
	defer o.mu.Unlock()
	defer o.cancel()
	if o.state.Status != "acquiring" {
		return
	}
	s := clone(o.state)
	// Retain validated partial observations even when the work context ended.
	// This metadata-only terminal recording is cleanup, never a successful read
	// or submission. Preserve caller values without reusing canceled work admission.
	validationCtx := ctx
	if ctx.Err() != nil && (b.Reference != nil || b.Source != nil) {
		validationCtx = context.WithoutCancel(ctx)
	}
	if e := o.validateSnapshotBatch(validationCtx, s, b); e != nil {
		err = errors.Join(err, e)
	} else {
		s.Batch = clone(b)
	}
	if b.Source != nil && b.Source.Failure != "" {
		err = errors.Join(err, errors.New(b.Source.Failure))
	}
	if b.Reference != nil && b.Reference.Failure != "" {
		err = errors.Join(err, errors.New(b.Reference.Failure))
	}
	if ctx.Err() != nil {
		s.Status = "canceled"
		s.Failure = errors.Join(ctx.Err(), err).Error()
	} else {
		if err != nil {
			s.Status = "failed"
			s.Failure = err.Error()
		} else {
			s.Status = "ready"
		}
	}
	if s.Origin == referenceOrigin && s.Failure != "" {
		s.Failure = referenceFailure(err, ctx.Err())
	}
	// Terminal cancellation is recorded independently of the canceled work context.
	if e := o.save(context.Background(), s); e != nil {
		s.Status = "failed"
		s.Failure = "snapshot write failed: " + e.Error()
	}
	o.state = s
}
func validateBatch(b Batch) error {
	return validateBatchContext(context.Background(), b, nil)
}

func (s snapshot) validateBatch(ctx context.Context, b Batch) error {
	if s.Origin == retainedStartOrigin && b.Source == nil {
		return ErrInvalid
	}
	return validateBatchContext(ctx, b, &s.Scope)
}

func validateBatchContext(ctx context.Context, b Batch, scope *Scope) error {
	if ctx == nil {
		return ErrInvalid
	}
	if b.Reference != nil {
		return ErrInvalid
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	// Classic collection-backed startup is retired, not decoded or upgraded.
	if b.Structure != nil && len(b.Structure.Native) != 0 {
		return ErrInvalid
	}
	if b.Source != nil {
		if scope != nil && !reflect.DeepEqual(b.Source.Scope.Roots, scope.Roots) {
			return ErrInvalid
		}
		if err := b.Source.Validate(); err != nil {
			return err
		}
		want, err := projectSource(ctx, *b.Source)
		if err != nil {
			return err
		}
		if !reflect.DeepEqual(clone(want), clone(b)) {
			return ErrInvalid
		}
	}
	if b.Coverage.Run == "" || b.Coverage.Plan == "" || b.Coverage.Denominator == "" || b.Coverage.PlanMembers < 0 || b.Coverage.EligibleSources < 0 || b.Coverage.EligibleSources > b.Coverage.PlanMembers {
		return ErrInvalid
	}
	seen := map[EvidenceRef]bool{}
	for _, e := range b.Evidence {
		if seen[e.Ref] || e.Ref == "" || string(e.Ref) != e.Unit.ID || digest(e.Trace) != e.Unit.ID || !json.Valid(e.Trace) || e.Unit.Version != tp.PrivateSourceVersion || e.Unit.ClaimCeiling != tp.PrivateSourceCeiling || e.Unit.Body == "" || !utf8.ValidString(e.Unit.Body) || e.Unit.URI == "" || !validDigest(e.Unit.SourceDigest) || dr.ValidateRecord(e.Request) != nil || e.Request.Envelope.AdmissionID != e.Unit.ID || e.Request.Envelope.SourceRevision != strings.TrimPrefix(e.Unit.SourceDigest, "sha256:") || e.Request.Lineage.PacketID != e.Unit.ID {
			return ErrInvalid
		}
		if e.Retained != nil || strings.HasPrefix(e.Request.Lineage.AlternativeID, "RETAINED_WORKSPACE_REFERENCE_") {
			if _, _, _, err := retainedInput(e); err != nil {
				return err
			}
		}
		seen[e.Ref] = true
	}
	return nil
}
func validDigest(s string) bool {
	b, e := hex.DecodeString(strings.TrimPrefix(s, "sha256:"))
	return e == nil && len(b) == 32 && s == "sha256:"+hex.EncodeToString(b)
}
func task(run RunID, e EvidenceRef, rev Revision, kind string) Task {
	return Task{ID: TaskID(digest([]byte(fmt.Sprintf("%s/%s/%d/%s", run, e, rev, kind)))), Kind: kind, Revision: rev, Evidence: e}
}
func initial(s snapshot) []Item {
	if s.Batch.Reference != nil {
		items := make([]Item, len(s.Batch.Reference.Tasks))
		for i, selector := range s.Batch.Reference.Tasks {
			items[i] = Item{Evidence: Evidence{Ref: selector.Ref}, Task: task(s.Run, selector.Ref, 1, "describe")}
		}
		return items
	}
	items := make([]Item, len(s.Batch.Evidence))
	for i, e := range s.Batch.Evidence {
		items[i] = Item{Evidence: e, Task: task(s.Run, e.Ref, 1, "describe")}
	}
	return items
}
func apply(s snapshot, items []Item, r submission) error {
	for i := range items {
		it := &items[i]
		if it.Task.ID != r.Task {
			continue
		}
		if it.Task.Revision != r.Revision {
			return ErrStale
		}
		a := r.Answer
		if len(a.Grouping) != 0 {
			return ErrInvalid
		}
		if strings.TrimSpace(a.Actor) == "" || !utf8.ValidString(a.Actor) {
			return ErrInvalid
		}
		if it.Task.Kind == "review" {
			c := it.Candidate
			if c == nil || a.Review == nil || len(a.Description) != 0 || a.Actor == c.Author || a.Review.Candidate != c.ID || strings.TrimSpace(a.Review.Reason) == "" || !utf8.ValidString(a.Review.Reason) {
				return ErrInvalid
			}
			it.Feedback = clone(a.Review)
			if a.Review.Approve {
				it.Reviewed = clone(c)
			} else {
				it.lastRejection = &Rejection{Candidate: *clone(c), Feedback: *clone(a.Review)}
			}
			it.Candidate = nil
			it.Task = task(s.Run, it.Evidence.Ref, r.Revision+1, "describe")
		} else {
			if a.Review != nil || !utf8.Valid(a.Description) {
				return ErrInvalid
			}
			if _, _, err := dr.ParseSemanticResponseV2Unbounded(a.Description); err != nil {
				return fmt.Errorf("%w: %v", ErrInvalid, err)
			}
			raw, _ := json.Marshal(r)
			it.Candidate = &Candidate{ID: digest(raw), Revision: r.Revision, Author: a.Actor, Description: bytes.Clone(a.Description), ReferenceMembers: clone(a.ReferenceMembers)}
			it.Feedback = nil
			it.Task = task(s.Run, it.Evidence.Ref, r.Revision, "review")
		}
		return nil
	}
	return ErrStale
}
func replay(s snapshot) ([]Item, error) {
	items, _, err := replayWithGroups(s)
	return items, err
}
func (o *Owner) Submit(ctx context.Context, run RunID, id TaskID, rev Revision, answer Answer) (Receipt, error) {
	if ctx == nil {
		return Receipt{}, ErrInvalid
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	receipt := Receipt{Task: id, Revision: rev}
	if err := ctx.Err(); err != nil {
		return receipt, err
	}
	if run == "" || run != o.state.Run {
		return receipt, ErrInvalid
	}
	// JSON cloning replaces malformed UTF-8 in strings. Validate originals
	// before cloning, fingerprinting, or comparing an accepted retry.
	if !utf8.ValidString(answer.Actor) || answer.Review != nil &&
		(!utf8.ValidString(answer.Review.Candidate) || !utf8.ValidString(answer.Review.Reason)) {
		return receipt, ErrInvalid
	}
	r := submission{id, rev, clone(answer)}
	for _, old := range o.state.Submissions {
		if old.Task == id {
			if !reflect.DeepEqual(old, r) {
				return receipt, ErrStale
			}
			if err := ctx.Err(); err != nil {
				return receipt, err
			}
			receipt.Duplicate = true
			return receipt, nil
		}
	}
	if o.state.Status == "canceled" {
		return receipt, ErrCanceled
	}
	if o.state.Status != "ready" {
		return receipt, ErrInvalid
	}
	items, groups, err := replayWithGroups(o.state)
	if err != nil {
		return receipt, err
	}
	if o.state.Batch.Reference != nil {
		reader, e := o.referenceReader(ctx)
		if e != nil {
			return receipt, e
		}
		if e = reader.validateSubmission(items, groups, id, answer); e != nil {
			return receipt, e
		}
	} else if len(answer.ReferenceMembers) != 0 {
		return receipt, ErrUnsupported
	}
	if id == groups.Task.ID {
		err = applyGroup(o.state, items, &groups, r)
	} else {
		err = apply(o.state, items, r)
	}
	if err != nil {
		return receipt, err
	}
	s := clone(o.state)
	s.Submissions = append(s.Submissions, r)
	if err = o.save(ctx, s); err != nil {
		return receipt, err
	}
	o.state = s
	return receipt, nil
}
func (o *Owner) Cancel(run RunID) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	if run == "" || run != o.state.Run {
		return ErrInvalid
	}
	if o.cancel != nil {
		o.cancel()
	}
	s := clone(o.state)
	s.Status = "canceled"
	err := o.save(context.Background(), s)
	// Even a failed persistence attempt must stop active work in this owner.
	if err != nil {
		s.Failure = "cancellation snapshot failed: " + err.Error()
	}
	o.state = s
	return err
}
func (o *Owner) save(ctx context.Context, s snapshot) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	raw, err := json.Marshal(s)
	if err != nil {
		return err
	}
	raw, err = json.Marshal(envelope{digest(raw), s})
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(o.path), ".inventory-*")
	if err != nil {
		return err
	}
	name := f.Name()
	defer os.Remove(name)
	if _, err = f.Write(raw); err != nil {
		_ = f.Close()
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	// Whole-snapshot replacement. No cross-process CAS or power-loss guarantee.
	return os.Rename(name, o.path)
}

// Reopen is a background convenience; operation owners use ReopenContext.
func Reopen(path string) (*Owner, error)                             { return ReopenContext(context.Background(), path) }
func ReopenContext(ctx context.Context, path string) (*Owner, error) { return reopen(ctx, path, nil) }

// ReopenReference uses only host-pinned dependencies. Reference snapshots never
// contain a root path and Reopen without dependencies refuses them.
// ReopenReference is a background convenience.
func ReopenReference(path string, dependencies ReferenceDependencies) (*Owner, error) {
	return ReopenReferenceContext(context.Background(), path, dependencies)
}
func ReopenReferenceContext(ctx context.Context, path string, dependencies ReferenceDependencies) (*Owner, error) {
	if ctx == nil {
		return nil, ErrInvalid
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := dependencies.validate(); err != nil {
		return nil, err
	}
	return reopen(ctx, path, &dependencies)
}
func reopen(ctx context.Context, path string, dependencies *ReferenceDependencies) (out *Owner, err error) {
	if ctx == nil {
		return nil, ErrInvalid
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	defer func() {
		if e := ctx.Err(); e != nil {
			out = nil
			err = errors.Join(err, e)
		}
	}()
	path, err = filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, ErrInvalid
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var e envelope
	if err = json.Unmarshal(raw, &e); err != nil {
		return nil, ErrInvalid
	}
	canonical, err := json.Marshal(e)
	if err != nil || !bytes.Equal(raw, canonical) {
		return nil, ErrInvalid
	}
	body, _ := json.Marshal(e.State)
	s := e.State
	id, idErr := hex.DecodeString(string(s.Run))
	if e.Digest != digest(body) || (s.Version != 1 && s.Version != 2) || idErr != nil || len(id) != 16 || RunID(hex.EncodeToString(id)) != s.Run || !validScope(s.Scope) {
		return nil, ErrInvalid
	}
	if s.Origin != "" && s.Origin != retainedStartOrigin && s.Origin != referenceOrigin {
		return nil, ErrInvalid
	}
	if (s.Version == 2) != (s.Origin == referenceOrigin) {
		return nil, ErrInvalid
	}
	if s.Origin == referenceOrigin && dependencies == nil {
		return nil, ErrReferenceDependency
	}
	o := &Owner{path: path, state: s, references: dependencies}
	switch s.Status {
	case "acquiring":
		if len(s.Batch.Evidence) != 0 || len(s.Submissions) != 0 || !reflect.DeepEqual(s.Batch, Batch{}) {
			return nil, ErrInvalid
		}
	case "ready":
		if s.Failure != "" || s.Batch.Source != nil && s.Batch.Source.Failure != "" {
			return nil, ErrInvalid
		}
		if err := o.validateSnapshotBatch(ctx, s, s.Batch); err != nil {
			return nil, err
		}
	case "failed", "canceled", "interrupted":
		if !reflect.DeepEqual(s.Batch, Batch{}) {
			if err := o.validateSnapshotBatch(ctx, s, s.Batch); err != nil {
				return nil, err
			}
		}
	default:
		return nil, ErrInvalid
	}
	if _, err = replay(s); err != nil {
		return nil, ErrInvalid
	}
	if s.Status == "acquiring" {
		s.Status = "interrupted"
		s.Failure = "acquisition outcome unknown; not replayed"
		if err = o.save(ctx, s); err != nil {
			return nil, err
		}
		o.state = s
	}
	return o, nil
}
