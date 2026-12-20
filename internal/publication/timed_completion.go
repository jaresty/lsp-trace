//go:build darwin || linux

package publication

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"time"
)

var ErrTimedCompletion = errors.New("timely verified completion not established")

type timedCompletion struct {
	Version              string
	Candidate, Digest    string
	Bytes                int
	VerifiedAt, Deadline int64
}

func receiptComplete(r *BoundFileReceipt) bool {
	return r != nil && r.NamespaceAtomic && r.VerificationStatus == "VERIFIED" && r.DirectorySyncStatus == DirectorySyncComplete && r.CloseStatus == CloseComplete
}

// prepareTimedCompletion commits a candidate, never an acceptance receipt. A
// crash or late return at any point here cannot make a reader accept the candidate.
func prepareTimedCompletion(ctx context.Context, root *Root, name string, binding []byte, lockWait ...time.Duration) error {
	verify := func(got []byte) error {
		if !bytes.Equal(got, binding) {
			return ErrTimedCompletion
		}
		return ctx.Err()
	}
	pred := BoundFilePredecessor{Absent: true}
	var r *CompareAndReplaceReceipt
	var e error
	if len(lockWait) != 0 && lockWait[0] > 0 {
		r, e = CompareAndReplaceBoundFileWithLockWait(ctx, root, name, pred, binding, verify, lockWait[0])
	} else {
		r, e = CompareAndReplaceBoundFile(ctx, root, name, pred, binding, verify)
	}
	if e != nil || r == nil || !r.Committed || r.Outcome != CASOutcomeCommitted || !receiptComplete(r.BoundFileReceipt) {
		return errors.Join(ErrTimedCompletion, e)
	}
	return nil
}

// sealTimedCompletion records a fact about already-finished verified work, not
// permission for later work. The timestamp is taken AFTER candidate readback,
// fsync and close have returned. Candidate-only records are always unaccepted.
func sealTimedCompletion(ctx context.Context, root *Root, name string, binding []byte, deadline time.Time) error {
	now := time.Now().UTC()
	if ctx.Err() != nil || !deadline.IsZero() && !now.Before(deadline) {
		return ErrTimedCompletion
	}
	version, cutoff := "lsp-trace.timed-completion.v1", deadline.UnixNano()
	if deadline.IsZero() {
		version, cutoff = "lsp-trace.untimed-completion.v1", 0
	}
	proof := timedCompletion{version, name, DigestForTest(binding), len(binding), now.UnixNano(), cutoff}
	raw, e := json.Marshal(proof)
	if e != nil {
		return e
	}
	r, e := publishBoundFileWithContext(ctx, root, name+".receipt", raw, func(got []byte) error {
		if !bytes.Equal(got, raw) {
			return ErrTimedCompletion
		}
		return nil
	}, nil)
	if e != nil || !receiptComplete(r) {
		return errors.Join(ErrTimedCompletion, e)
	}
	if deadline.IsZero() {
		return VerifyUntimedCompletion(root, name, binding)
	}
	return VerifyTimedCompletion(root, name, binding, deadline)
}
func PublishTimedCompletion(ctx context.Context, root *Root, name string, binding []byte, deadline time.Time) error {
	return PublishTimedCompletionWithLockWait(ctx, root, name, binding, deadline, 0)
}

// PublishTimedCompletionWithLockWait bounds only candidate CAS lock contention.
func PublishTimedCompletionWithLockWait(ctx context.Context, root *Root, name string, binding []byte, deadline time.Time, lockWait time.Duration) error {
	if ctx == nil || deadline.IsZero() {
		return ErrTimedCompletion
	}
	if d, ok := ctx.Deadline(); ok && d.Before(deadline) {
		deadline = d
	}
	ctx, cancel := context.WithDeadline(ctx, deadline)
	defer cancel()
	if e := prepareTimedCompletion(ctx, root, name, binding, lockWait); e != nil {
		return e
	}
	return sealTimedCompletion(ctx, root, name, binding, deadline)
}

// maxDeadline is the persisted task/run upper bound. A shorter caller deadline
// may have governed the accepted completion. Expired current time is irrelevant.
func VerifyTimedCompletion(root *Root, name string, binding []byte, maxDeadline time.Time) error {
	if maxDeadline.IsZero() {
		return ErrTimedCompletion
	}
	return verifyCompletion(root, name, binding, maxDeadline)
}

func PublishUntimedCompletionWithLockWait(ctx context.Context, root *Root, name string, binding []byte, lockWait time.Duration) error {
	if ctx == nil || ctx.Err() != nil {
		return ErrTimedCompletion
	}
	if err := prepareTimedCompletion(ctx, root, name, binding, lockWait); err != nil {
		return err
	}
	return sealTimedCompletion(ctx, root, name, binding, time.Time{})
}

func VerifyUntimedCompletion(root *Root, name string, binding []byte) error {
	return verifyCompletion(root, name, binding, time.Time{})
}

func verifyCompletion(root *Root, name string, binding []byte, maxDeadline time.Time) error {
	return VerifyCompletionContext(context.Background(), root, name, binding, maxDeadline)
}

// VerifyCompletionContext observes the exact stored timed or untimed receipt;
// caller cancellation limits reading, never changes its recorded authority.
func VerifyCompletionContext(ctx context.Context, root *Root, name string, binding []byte, maxDeadline time.Time) error {
	if ctx == nil || ctx.Err() != nil {
		return ErrTimedCompletion
	}
	raw, e := ReadVerifiedBoundFileCheckedContext(ctx, root, name+".receipt", 4096)
	if e != nil {
		return ErrTimedCompletion
	}
	var p timedCompletion
	if json.Unmarshal(raw, &p) != nil {
		return ErrTimedCompletion
	}
	canonical, e := json.Marshal(p)
	if e != nil || !bytes.Equal(raw, canonical) || p.Candidate != name || p.Digest != DigestForTest(binding) || p.Bytes != len(binding) || p.VerifiedAt <= 0 {
		return ErrTimedCompletion
	}
	if maxDeadline.IsZero() {
		if p.Version != "lsp-trace.untimed-completion.v1" || p.Deadline != 0 {
			return ErrTimedCompletion
		}
	} else if p.Version != "lsp-trace.timed-completion.v1" || p.VerifiedAt >= p.Deadline || p.Deadline > maxDeadline.UnixNano() {
		return ErrTimedCompletion
	}
	got, e := ReadVerifiedBoundFileCheckedContext(ctx, root, name, int64(len(binding)))
	if e != nil || !bytes.Equal(got, binding) {
		return ErrTimedCompletion
	}
	return nil
}
