package inventory

import (
	bytes "bytes"
	context "context"
	sha256 "crypto/sha256"
	hex "encoding/hex"
	json "encoding/json"
	errors "errors"
	fmt "fmt"
	"lsp-trace/census"
	provider "lsp-trace/internal/acquisition/provider"
	dr "lsp-trace/internal/describerequest"
	pa "lsp-trace/internal/partitionaccounting"
	"lsp-trace/internal/publication"
	"lsp-trace/internal/workcoordination"
	"lsp-trace/structure"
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
	Capture       *census.Reference         `json:",omitempty"`
	Partition     string                    `json:",omitempty"`
	Detail        *publication.StoredObject `json:",omitempty"`
	Kind          string                    `json:",omitempty"`
	Members       []ReferenceMember         `json:",omitempty"`
	Parts         []PacketPart              `json:",omitempty"`
	Roots         []preparedRoot            `json:",omitempty"`
	CaptureRoots  []structure.CaptureRoot   `json:",omitempty"`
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
	Partition       *preparationDocument `json:"Preparation,omitempty"` // Capture selector preparation; subjects contain no numerical partition.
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
	state      snapshot
	references *ReferenceDependencies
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
	duplicate, retryErr := workcoordination.Retry(o.state.Submissions, r, func(a, b submission) bool { return a.Task == b.Task })
	if retryErr != nil {
		return receipt, ErrStale
	}
	if duplicate {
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
	if o.state.Status == "canceled" {
		return receipt, ErrCanceled
	}
	if o.state.Status != "ready" {
		return receipt, ErrInvalid
	}
	type submissionTask struct {
		ID       TaskID
		Revision Revision
	}
	claims := make([]workcoordination.Claim[submissionTask], len(o.state.Assignments))
	for i, a := range o.state.Assignments {
		claims[i] = workcoordination.Claim[submissionTask]{ID: a.ID, Worker: a.Worker, Disposition: a.Disposition, Task: submissionTask{a.Task.ID, a.Task.Revision}}
	}
	claim, fenceErr := workcoordination.Fence(claims, answer.Assignment, answer.Actor, submissionTask{id, rev})
	if fenceErr != nil {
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
	if operation == nil {
		ctx = withoutInventoryReadScope(ctx)
	}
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
	if e.State.Version != 6 {
		return nil, fmt.Errorf("%w: inventory snapshot version %d (expected 6; no migration)", ErrUnsupported, e.State.Version)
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
	case "ready":
		if s.Failure != "" || s.Batch.Source != nil && s.Batch.Source.Failure != "" {
			return nil, ErrInvalid
		}
		if err := o.validateSnapshotBatch(ctx, s, s.Batch); err != nil {
			return nil, err
		}
	case "failed", "canceled":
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
		if operation != nil {
			reader, err = o.referenceReaderForRead(ctx, s)
		} else {
			reader, err = o.referenceReaderFor(ctx, s)
		}
		if err != nil {
			return nil, err
		}
	}
	if _, err = replay(s); err != nil {
		return nil, ErrInvalid
	}
	if err = validateAssignments(s); err != nil {
		return nil, err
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
