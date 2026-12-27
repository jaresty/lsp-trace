package inventory

import (
	"context"
	"reflect"
	"sync"
)

// SubmissionOperation is a one-shot reopen-to-submit handoff. It must not be
// copied; copied receivers return ErrInvalid without touching shared admission.
// Submit consumes the original on the first attempt, including failure or duplicate.
// The originating context must remain live until Submit finishes. No answer is
// retained by the handle; callers must not concurrently mutate a supplied answer.
//
// Only strictly unchanged state can reuse semantic/numerical admission. Every
// dependency is freshly checked, then ordinary submission validation and commit
// run unchanged. This is not a store transaction or a cross-process writer lock.
// Hosts remain responsible for writer admission. Ordinary Owner.Submit stays fresh.
type SubmissionOperation struct {
	self     *SubmissionOperation // Immutable after construction; checked before the mutex.
	mu       sync.Mutex
	owner    *Owner
	ctx      context.Context
	reader   *referenceReader
	admitted snapshot
	used     bool
}

// ReopenReferenceSubmissionContext fully admits a snapshot and binds one submission
// to that Owner. Unlike ReadOperation, even an appended claim forces fresh admission.
func ReopenReferenceSubmissionContext(ctx context.Context, path string, dependencies ReferenceDependencies) (*Owner, *SubmissionOperation, error) {
	if ctx == nil {
		return nil, nil, ErrInvalid
	}
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	if err := dependencies.validate(); err != nil {
		return nil, nil, err
	}
	var operation *SubmissionOperation
	owner, err := reopenWithOperations(ctx, path, &dependencies, nil, &operation)
	if err != nil {
		return nil, nil, err
	}
	return owner, operation, nil
}

func (op *SubmissionOperation) Submit(ctx context.Context, run RunID, id TaskID, rev Revision, answer Answer) (Receipt, error) {
	if op == nil || op.self != op {
		return Receipt{}, ErrInvalid
	}
	op.mu.Lock()
	defer op.mu.Unlock()
	if op.used || op.owner == nil {
		return Receipt{}, ErrInvalid
	}
	op.used = true
	defer func() { op.owner, op.ctx, op.reader, op.admitted = nil, nil, nil, snapshot{} }()
	if ctx == nil {
		return Receipt{}, ErrInvalid
	}
	// Propagate cancellation to dependency I/O, and check the origin synchronously
	// at all ordinary Err checks (not only when AfterFunc gets scheduled).
	joined, cancel := context.WithCancel(ctx)
	stop := context.AfterFunc(op.ctx, cancel)
	defer cancel()
	defer stop()
	// Deliberately no post-return cancellation override: a committed receipt wins.
	return op.owner.submit(submissionContext{Context: joined, origin: op.ctx}, run, id, rev, answer, op)
}

type submissionContext struct {
	context.Context
	origin context.Context
}

func (c submissionContext) Err() error {
	if err := c.origin.Err(); err != nil {
		return err
	}
	return c.Context.Err()
}

// Called under both operation and Owner locks, after duplicate/assignment checks.
func (op *SubmissionOperation) referenceReader(ctx context.Context, owner *Owner) (*referenceReader, error) {
	if owner != op.owner {
		return nil, ErrInvalid
	}
	if op.reader == nil || !reflect.DeepEqual(op.admitted, owner.state) {
		return owner.referenceReader(ctx)
	}
	return owner.refreshReferenceReader(ctx, owner.state, op.reader)
}
