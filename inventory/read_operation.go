package inventory

import (
	"context"
	"errors"
	"reflect"
	"sync"

	"lsp-trace/internal/sourceobject"
)

// ReadOperation is a one-shot handoff from reopen admission to selected delivery.
// It does not cache task, candidate, assignment or submission authority. ReadContext
// consumes it even on error; subsequent calls return ErrInvalid. Owner.ReadContext
// remains independently fresh, including on the Owner returned alongside it.
//
// Before reusing immutable semantic/numerical admission, evidence delivery freshly
// checks acquisition, partition and every resolved object dependency. Metadata-only
// selections keep their ordinary metadata validation behavior. Missing/corrupt
// dependencies still fail within the same evidence operation. Selected source objects and
// ranges are checked by the normal read path. This is not a filesystem transaction:
// concurrent changes after an object check have the same limits as ordinary reads.
// The originating context must remain live through delivery. Retain neither handle
// beyond the host operation; there is no persistent cache or store lifetime ownership.
// A ReadOperation must not be copied.
type ReadOperation struct {
	mu       sync.Mutex
	owner    *Owner
	ctx      context.Context
	reader   *referenceReader
	admitted snapshot // State fence only; never a source of current task authority.
	used     bool
}

// ReopenReferenceReadContext fully admits the snapshot and returns its Owner plus
// a one-shot read handle. Only unchanged state or one newly persisted active claim
// may reuse admission; exact claim retries do not change state. Other transitions
// fall back to ordinary full admission when required by the selection. The read
// always replays current Owner state. Submission/review never use this handle.
// Hosts retain responsibility for writer admission and dependency lifetime.
func ReopenReferenceReadContext(ctx context.Context, path string, dependencies ReferenceDependencies) (*Owner, *ReadOperation, error) {
	if ctx == nil {
		return nil, nil, ErrInvalid
	}
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	if err := dependencies.validate(); err != nil {
		return nil, nil, err
	}
	var operation *ReadOperation
	owner, err := reopenWithOperations(ctx, path, &dependencies, &operation, nil)
	if err != nil {
		return nil, nil, err
	}
	return owner, operation, nil
}

func (r *ReadOperation) ReadContext(ctx context.Context, run RunID, selection Selection) (out View, err error) {
	if r == nil {
		return View{}, ErrInvalid
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.used || r.owner == nil {
		return View{}, ErrInvalid
	}
	r.used = true
	defer func() {
		r.owner, r.reader, r.admitted = nil, nil, snapshot{}
		if e := r.ctx.Err(); e != nil && (ctx == nil || ctx.Err() == nil) {
			out = View{}
			err = errors.Join(err, e)
		}
		r.ctx = nil
	}()
	if ctx == nil {
		return View{}, ErrInvalid
	}
	if err := ctx.Err(); err != nil {
		return View{}, err
	}
	if err := r.ctx.Err(); err != nil {
		return View{}, err
	}
	return r.owner.readContext(ctx, run, selection, r)
}

// Called only under both operation and Owner locks. Compare the entire admitted
// state, allowing only one appended successful claim. Existing assignments must
// be identical too: release, supersession and completed/no-work dispositions do
// not extend admission lifetime. Exact retries leave state unchanged.
func (op *ReadOperation) referenceReader(ctx context.Context, state snapshot) (*referenceReader, error) {
	r, s := op.reader, op.admitted
	bound := state
	if len(state.Assignments) == len(s.Assignments)+1 {
		claim := state.Assignments[len(s.Assignments)]
		if claim.Outcome == "assignment" && claim.Disposition == "active" && claim.At == len(s.Submissions) {
			bound.Assignments = state.Assignments[:len(s.Assignments)]
			if len(s.Assignments) == 0 {
				bound.Assignments = s.Assignments // Preserve the admitted nil/empty representation.
			}
		}
	}
	if r == nil || !reflect.DeepEqual(s, bound) {
		return op.owner.referenceReaderFor(ctx, state)
	}
	return op.owner.refreshReferenceReader(ctx, state, r)
}

// refreshReferenceReader reuses only derived admission results over identical inputs.
// Callers must fence the snapshot and dependency owner before invoking it.
func (o *Owner) refreshReferenceReader(ctx context.Context, state snapshot, r *referenceReader) (*referenceReader, error) {
	if _, err := o.admitReference(ctx, state); err != nil {
		return nil, err
	}
	// Re-resolve all dependencies without carrying bytes across the handoff. Keep
	// the original resolution order and normal identity/length/digest checks. The
	// immutable decoded evidence remains valid only if every check succeeds.
	ids := r.resolved
	r.ctx = ctx
	r.objects = map[sourceobject.Identity][]byte{}
	r.resolved = nil
	r.used = 0
	r.verified = map[string]bool{}
	for _, id := range ids {
		if _, err := r.Get(id); err != nil {
			return nil, err
		}
	}
	if state.Partition != nil {
		if _, err := resolvePartition(ctx, state.Partition, *o.references); err != nil {
			return nil, err
		}
	}
	return r, ctx.Err()
}
