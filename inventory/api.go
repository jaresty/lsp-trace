package inventory

import (
	bytes "bytes"
	context "context"
	rand "crypto/rand"
	sha256 "crypto/sha256"
	hex "encoding/hex"
	json "encoding/json"
	errors "errors"
	fmt "fmt"
	provider "lsp-trace/internal/acquisition/provider"
	dr "lsp-trace/internal/describerequest"
	pa "lsp-trace/internal/partitionaccounting"
	"lsp-trace/internal/publication"
	os "os"
	filepath "path/filepath"
	reflect "reflect"
	strings "strings"
	sync "sync"
	utf8 "unicode/utf8"
)

type RunID string

type TaskID string

type Revision uint64

type EvidenceRef string

type Request = dr.Record

type SourceCoverage = pa.Coverage

type Scope struct{ Roots []string }

type Evidence struct {
	Ref     EvidenceRef
	Request Request
	Trace   []byte
	Sources []ReferenceMember
}

// StructuralEvidence is an acquisition-produced nomination plus its original
// native carrier. It is never a semantic proposal or an accepted group.
type StructuralCommunity struct {
	ID, Disposition  string
	Members, Targets []string
	Evidence         EvidenceRef `json:",omitempty"`
}

type StructuralEvidence struct {
	Partition     string                    `json:",omitempty"`
	Detail        *publication.StoredObject `json:",omitempty"`
	Kind          string                    `json:",omitempty"`
	Members       []ReferenceMember         `json:",omitempty"`
	Parts         []PacketPart              `json:",omitempty"`
	Roots         []preparedRoot            `json:",omitempty"`
	Communities   []StructuralCommunity     `json:",omitempty"`
	Qualification string
	Native        []byte
	Proposal      json.RawMessage `json:",omitempty"`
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
	Assignment       string // Exact persisted assignment fence; supplied by the host.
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
	Assignment string
	Task       TaskID
	Revision   Revision
	Duplicate  bool
	// Current is the submitted record at response time, not the original transition.
	// It is omitted for grouping submissions and unsuccessful persistence.
	Current *IndexEntry `json:",omitempty"`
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

type snapshot struct {
	Version         int
	Origin          runOrigin `json:",omitempty"`
	Run             RunID
	Scope           Scope
	Status, Failure string
	Batch           Batch
	Submissions     []submission
	Assignments     []Assignment
	Partition       *preparationDocument `json:",omitempty"`
}

type envelope struct {
	Digest string
	State  snapshot
}

// Owner serializes operations for ONE run. The host must exclusively guard each
// mutating owner's lifetime starting before reopen; no multi-process CAS exists.
// Read-only owners may coexist: reopen admits one whole published snapshot and
// ReadContext never refreshes or saves it. Such an owner must not later mutate;
// a writer must reopen again under exclusive admission to avoid lost updates.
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

func clone[T any](v T) T { b, _ := json.Marshal(v); var out T; _ = json.Unmarshal(b, &out); return out }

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
	s := snapshot{Version: 5, Origin: o.state.Origin, Run: RunID(hex.EncodeToString(id[:])), Scope: clone(scope), Status: "acquiring"}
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
	if err == nil && ctx.Err() == nil {
		reader, e := o.referenceReaderFor(ctx, s)
		if e == nil {
			var partition preparationDocument
			partition, e = prepareReference(ctx, reader)
			if e == nil || errors.Is(e, errNoEligible) {
				s.Partition = &partition
			}
		}
		err = errors.Join(err, e)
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

func validDigest(s string) bool {
	b, e := hex.DecodeString(strings.TrimPrefix(s, "sha256:"))
	return e == nil && len(b) == 32 && s == "sha256:"+hex.EncodeToString(b)
}

func task(run RunID, e EvidenceRef, rev Revision, kind string) Task {
	return Task{ID: TaskID(digest([]byte(fmt.Sprintf("%s/%s/%d/%s", run, e, rev, kind)))), Kind: kind, Revision: rev, Evidence: e}
}

func initial(s snapshot) []Item {
	if s.Partition == nil {
		return nil
	}
	items := make([]Item, len(s.Partition.Tasks))
	for i, selector := range s.Partition.Tasks {
		items[i] = Item{Evidence: Evidence{Ref: selector.Ref}, Task: task(s.Run, selector.Ref, 1, "describe")}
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
	return o.submit(ctx, run, id, rev, answer, nil)
}

func (o *Owner) submit(ctx context.Context, run RunID, id TaskID, rev Revision, answer Answer, operation *SubmissionOperation) (Receipt, error) {
	if ctx == nil {
		return Receipt{}, ErrInvalid
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	receipt := Receipt{Task: id, Revision: rev, Assignment: answer.Assignment}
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
			items, _, err := replayWithGroups(o.state)
			if err != nil {
				return receipt, err
			}
			receipt.Duplicate = true
			receipt.Current = submittedCurrent(items, run, id, rev)
			return receipt, nil
		}
	}
	if o.state.Status == "canceled" {
		return receipt, ErrCanceled
	}
	if o.state.Status != "ready" {
		return receipt, ErrInvalid
	}
	claim := -1
	for i, a := range o.state.Assignments {
		if a.ID == answer.Assignment && a.Worker == answer.Actor && a.Task.ID == id && a.Task.Revision == rev && a.Disposition == "active" {
			claim = i
			break
		}
	}
	if claim < 0 {
		return receipt, ErrStale
	}
	items, groups, err := replayWithGroups(o.state)
	if err != nil {
		return receipt, err
	}
	if o.state.Batch.Reference != nil {
		var reader *referenceReader
		var e error
		if operation == nil {
			reader, e = o.referenceReader(ctx)
		} else {
			reader, e = operation.referenceReader(ctx, o)
		}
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
	s.Assignments[claim].Disposition = "completed"
	// A description transition already supersedes grouping in replay. Fence any
	// in-flight grouping work in the same commit; accepted receipts stay intact.
	for i, a := range s.Assignments {
		if a.Disposition == "active" && (a.Task.Kind == "group-propose" || a.Task.Kind == "group-review") && !currentClaimTask(s, a) {
			s.Assignments[i].Disposition = "superseded"
		}
	}
	if err = o.save(ctx, s); err != nil {
		return receipt, err
	}
	o.state = s
	receipt.Current = submittedCurrent(items, run, id, rev)
	return receipt, nil
}

// Bind a historical describe/review task to its evidence record, then project
// that record's current replayed state. Never select the global next task.
func submittedCurrent(items []Item, run RunID, id TaskID, rev Revision) *IndexEntry {
	for _, it := range items {
		if task(run, it.Evidence.Ref, rev, "describe").ID == id || task(run, it.Evidence.Ref, rev, "review").ID == id {
			entry := indexEntry(it)
			return &entry
		}
	}
	return nil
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
	for i := range s.Assignments {
		if s.Assignments[i].Disposition == "active" {
			s.Assignments[i].Disposition = "canceled"
		}
	}
	err := o.save(context.Background(), s)
	// Even a failed persistence attempt must stop active work in this owner.
	if err != nil {
		s.Failure = "cancellation snapshot failed: " + err.Error()
	}
	o.state = s
	return err
}

func (o *Owner) save(ctx context.Context, s snapshot) (err error) {
	if err := ctx.Err(); err != nil {
		return err
	}
	if s.Partition != nil && (s.Partition.Detail == nil || digest(s.Partition.Structure) != s.Partition.StructureSHA256) {
		return ErrInvalid
	}
	s = persistedSnapshot(s)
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
	closed, installed := false, false
	defer func() {
		if !closed {
			err = errors.Join(err, f.Close())
		}
		if !installed {
			var removeErr error
			if testHookSnapshotRemove != nil {
				removeErr = testHookSnapshotRemove(name)
			} else {
				removeErr = os.Remove(name)
			}
			err = errors.Join(err, removeErr)
		}
	}()
	if _, err = f.Write(raw); err != nil {
		return err
	}
	err = f.Close()
	closed = true
	if testHookSnapshotClosed != nil {
		err = errors.Join(err, testHookSnapshotClosed())
	}
	if err != nil {
		return err
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	// Whole-snapshot replacement. No cross-process CAS or power-loss guarantee.
	// On Windows an open reader can refuse replacement; propagate that failure
	// without installing the staged snapshot. The caller may retry after it closes.
	err = os.Rename(name, o.path)
	installed = err == nil
	return err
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

func reopen(ctx context.Context, path string, dependencies *ReferenceDependencies) (*Owner, error) {
	return reopenWithOperations(ctx, path, dependencies, nil, nil)
}

func reopenWithOperations(ctx context.Context, path string, dependencies *ReferenceDependencies, operation **ReadOperation, submissionOperation **SubmissionOperation) (out *Owner, err error) {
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
	if e.State.Version != 5 {
		return nil, fmt.Errorf("%w: inventory snapshot version %d (expected 5; no migration)", ErrUnsupported, e.State.Version)
	}
	canonical, err := json.Marshal(e)
	if err != nil || !bytes.Equal(raw, canonical) {
		return nil, ErrInvalid
	}
	body, _ := json.Marshal(e.State)
	s := e.State
	id, idErr := hex.DecodeString(string(s.Run))
	if e.Digest != digest(body) || idErr != nil || len(id) != 16 || RunID(hex.EncodeToString(id)) != s.Run || !validScope(s.Scope) {
		return nil, ErrInvalid
	}
	if s.Origin != referenceOrigin {
		return nil, ErrUnsupported
	}
	if s.Origin == referenceOrigin && dependencies == nil {
		return nil, ErrReferenceDependency
	}
	if s.Status == "ready" && (s.Partition == nil || len(s.Partition.Tasks) == 0) {
		return nil, ErrInvalid
	}
	if s.Partition != nil {
		if len(s.Partition.Structure) != 0 {
			return nil, ErrInvalid
		}
		structure, err := resolvePartition(ctx, s.Partition, *dependencies)
		if err != nil {
			return nil, err
		}
		s.Partition.Structure = structure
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
	// Full admission once in this reopen operation: retained correspondence and
	// deterministic numerical replay, not an integrity-only cached verdict.
	var reader *referenceReader
	if s.Partition != nil {
		if reader, err = o.referenceReaderFor(ctx, s); err != nil {
			return nil, err
		}
	}
	if _, err = replay(s); err != nil {
		return nil, ErrInvalid
	}
	if err = validateAssignments(s); err != nil {
		return nil, err
	}
	if s.Status == "acquiring" {
		s.Status = "interrupted"
		s.Failure = "acquisition outcome unknown; not replayed"
		// Reopen reports interruption without rewriting a read-only snapshot.
		// No provider is resumed; a later explicit mutation may persist it.
		o.state = s
	}
	if operation != nil {
		*operation = &ReadOperation{owner: o, ctx: ctx, reader: reader, admitted: clone(s)}
	}
	if submissionOperation != nil {
		op := &SubmissionOperation{owner: o, ctx: ctx, reader: reader, admitted: clone(s)}
		op.self = op
		*submissionOperation = op
	}
	return o, nil
}

var testHookSnapshotClosed func() error
var testHookSnapshotRemove func(string) error
