package inventory

import (
	"context"
	"errors"
	"reflect"
	"sync"

	"lsp-trace/internal/capturegit"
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
// A copied or closed ReadOperation refuses delivery. Close abandons a live
// operation; cancellation also releases its bytes. Source bindings successfully
// verified in this operation remain usable through delivery despite subsequent
// Git mutation. This is first-verified-byte lifetime, not an atomic snapshot.
type ReadOperation struct {
	mu       sync.Mutex
	self     *ReadOperation
	scope    *capturegit.ReadScope // immutable pointer; Close releases the owned bytes
	stop     func() bool
	refusal  error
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
	ctx = withoutInventoryReadScope(ctx)
	if ctx == nil {
		return nil, nil, ErrInvalid
	}
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	if err := dependencies.validate(); err != nil {
		return nil, nil, err
	}
	scope := capturegit.NewReadScope(ctx)
	// Create the lifetime before either admission. The private carrier is consumed
	// only at explicit inventory bridges, never passed into external APIs.
	readCtx := inventoryReadContext{Context: ctx, scope: scope}
	var operation *ReadOperation
	owner, err := reopenWithOperations(readCtx, path, &dependencies, &operation, nil)
	if err != nil {
		scope.Close()
		return nil, nil, err
	}
	operation.self, operation.scope = operation, scope
	operation.mu.Lock()
	operation.stop = context.AfterFunc(ctx, operation.Close)
	operation.mu.Unlock()
	if err := ctx.Err(); err != nil {
		operation.Close()
		return nil, nil, err
	}
	return owner, operation, nil
}

func (r *ReadOperation) ReadContext(ctx context.Context, run RunID, selection Selection) (out View, err error) {
	if r == nil || r.self != r {
		return View{}, ErrInvalid
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.used || r.owner == nil {
		if r.refusal != nil {
			e := r.refusal
			r.refusal = nil
			return View{}, e
		}
		return View{}, ErrInvalid
	}
	r.used = true
	defer func() {
		r.owner, r.reader, r.admitted = nil, nil, snapshot{}
		if e := r.scope.Err(); e != nil {
			out = View{}
			err = errors.Join(err, e)
		}
		if e := r.ctx.Err(); e != nil && (ctx == nil || ctx.Err() == nil) {
			out = View{}
			err = errors.Join(err, e)
		}
		r.ctx = nil
		if r.stop != nil {
			r.stop()
		}
		r.scope.Close()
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
	return r.owner.readContext(inventoryReadContext{Context: withoutInventoryReadScope(ctx), scope: r.scope}, run, selection, r)
}

// Close is idempotent. It cancels an active resolver before waiting for delivery
// to finish, and drops admission state even when no ReadContext was called.
func (r *ReadOperation) Close() {
	if r == nil || r.self != r {
		return
	}
	r.scope.Close()
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.stop != nil {
		r.stop()
	}
	if !r.used && r.ctx != nil {
		r.refusal = r.ctx.Err()
	}
	r.used = true
	r.owner, r.reader, r.ctx, r.admitted = nil, nil, nil, snapshot{}
}

// The carrier does not expose its scope via Value: WithValue/WithCancel descendants
// cannot recover its capability. It exists only inside inventory; all bridges
// strip it before calling structure/census or any external dependency.
type inventoryReadContext struct {
	context.Context
	scope *capturegit.ReadScope
}

func inventoryReadScope(ctx context.Context) *capturegit.ReadScope {
	if c, ok := ctx.(inventoryReadContext); ok {
		return c.scope
	}
	return nil
}
func withoutInventoryReadScope(ctx context.Context) context.Context {
	for {
		c, ok := ctx.(inventoryReadContext)
		if !ok {
			return ctx
		}
		ctx = c.Context
	}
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
		return op.owner.referenceReaderForRead(ctx, state)
	}
	return op.owner.refreshReferenceReader(ctx, state, r)
}

// refreshReferenceReader reuses only derived admission results over identical inputs.
// Callers must fence the snapshot and dependency owner before invoking it.
func (o *Owner) refreshReferenceReader(ctx context.Context, state snapshot, _ *referenceReader) (*referenceReader, error) {
	// Identical state permits the handoff, never reuse of artifact or authority
	// verdicts. Rebuild admission; only the explicit Git-byte capability survives.
	return o.captureReferenceReader(ctx, state)
}
