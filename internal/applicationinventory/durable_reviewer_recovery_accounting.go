//go:build darwin || linux

package applicationinventory

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"

	cat "lsp-trace/internal/provisionalfeaturecatalog"
	"lsp-trace/internal/publication"
)

// A begin record counts an attempt, not a grant. Only a CAS-acknowledged finish
// contributes observed work. Abandoned begins remain unobserved permanently.
type reviewerRecoveryFinish struct {
	Version, IntentSHA256, AttemptSHA256, Outcome string
	Ordinal                                       int
	ObservedBytes                                 uint64
}

func recoveryAttemptName(run string, n int) string {
	return recoveryName(run, fmt.Sprintf("debit-%03d", n))
}
func recoveryFinishName(run string, n int) string {
	return recoveryName(run, fmt.Sprintf("finish-%03d", n))
}

func recoveryAttemptAccounting(i reviewerRecoveryIntent, d reviewerRecoveryDebit) (ReviewerRecoveryAccounting, error) {
	var h durableInventoryHead
	if decodeInventoryHead(i.ClaimedHead, &h) != nil || d.Version != ReviewerRecoveryVersion || d.IntentSHA256 != recoveryDigest(i) || d.Ordinal < 1 || d.ObservedOperations < 0 || d.ObservedOperations >= d.Ordinal || d.ObservedBytes > ^uint64(0)/32 || len(d.PreviousSHA256) != 71 || d.PreviousSHA256[:7] != "sha256:" || !validDurableID(d.PreviousSHA256[7:]) || d.Ordinal == 1 && (d.PreviousSHA256 != recoveryDigest(i) || d.ObservedOperations != 0 || d.ObservedBytes != 0) || (d.Operation != "RECOVER" && d.Operation != "RESULT") {
		return ReviewerRecoveryAccounting{}, ErrReviewerRecoveryAccounting
	}
	return ReviewerRecoveryAccounting{Version: ReviewerRecoveryVersion, RecoveryID: i.Request.RecoveryID, OriginalBytes: h.Used, OriginalWork: h.Work, OriginalPackets: h.Packets, AttemptSHA256: recoveryDigest(d), Operations: d.Ordinal, ObservedOperations: d.ObservedOperations, UnobservedOperations: d.Ordinal - d.ObservedOperations, ObservedBytes: d.ObservedBytes, Qualification: "LOGICAL_WORK_OBSERVATIONS_ONLY; UNFINISHED_WORK_UNKNOWN; ORIGINAL_FIRST_FAILURE_UNKNOWN; OPERATOR_ATTESTATION_NOT_AUTHENTICATED"}, nil
}

func (s DurableStore) recoveryAttempt(ctx context.Context, i reviewerRecoveryIntent, n int, digest string) (reviewerRecoveryDebit, error) {
	var d reviewerRecoveryDebit
	raw, e := s.recoveryControl(ctx, recoveryAttemptName(i.Request.Binding.RunID, n), recoveryControlLimit)
	if e != nil {
		return d, e
	}
	if strictInventory(raw, &d) != nil || d.Ordinal != n || cat.NativeDigestV3(raw) != digest {
		return d, ErrReviewerRecoveryAccounting
	}
	_, e = recoveryAttemptAccounting(i, d)
	return d, e
}

// Constant work in attempt count: one tip, one current begin, at most one finish.
// This is a CAS checkpoint, not an exhaustive historical audit. Earlier immutable
// records remain available for an explicit audit; no caller-controlled scan occurs.
func (s DurableStore) recoveryLedgerState(ctx context.Context, i reviewerRecoveryIntent) (reviewerRecoveryTip, []byte, ReviewerRecoveryAccounting, error) {
	var tip reviewerRecoveryTip
	if e := s.recoveryAdmitted(ctx, i); e != nil {
		return tip, nil, ReviewerRecoveryAccounting{}, recoveryFailure(ctx, nil, ErrReviewerRecoveryAccounting)
	}
	raw, e := s.recoveryControl(ctx, recoveryName(i.Request.Binding.RunID, "ledger-tip"), recoveryControlLimit)
	if e != nil {
		return tip, raw, ReviewerRecoveryAccounting{}, e
	}
	if strictInventory(raw, &tip) != nil || tip.Ordinal < 1 {
		return tip, raw, ReviewerRecoveryAccounting{}, ErrReviewerRecoveryAccounting
	}
	d, e := s.recoveryAttempt(ctx, i, tip.Ordinal, tip.SHA256)
	if e != nil {
		return tip, raw, ReviewerRecoveryAccounting{}, ErrReviewerRecoveryAccounting
	}
	a, e := recoveryAttemptAccounting(i, d)
	if e != nil {
		return tip, raw, a, e
	}
	if tip.Finished != nil {
		r, e := s.recoveryControl(ctx, recoveryFinishName(i.Request.Binding.RunID, tip.Ordinal), recoveryControlLimit)
		var f reviewerRecoveryFinish
		if e != nil || recoveryReference(r) != *tip.Finished || strictInventory(r, &f) != nil || f.Version != ReviewerRecoveryVersion || f.IntentSHA256 != recoveryDigest(i) || f.AttemptSHA256 != tip.SHA256 || f.Ordinal != tip.Ordinal || (f.Outcome != "RETURNED" && f.Outcome != "FAILED") {
			return tip, raw, a, ErrReviewerRecoveryAccounting
		}
		if f.ObservedBytes > ^uint64(0)/32-a.ObservedBytes {
			return tip, raw, a, cat.ErrObservationOverflowV3
		}
		a.ObservedBytes += f.ObservedBytes
		a.ObservedOperations++
		a.UnobservedOperations--
	}
	return tip, raw, a, nil
}
func (s DurableStore) replaceRecoveryTip(ctx context.Context, i reviewerRecoveryIntent, old []byte, tip reviewerRecoveryTip) error {
	name := recoveryName(i.Request.Binding.RunID, "ledger-tip")
	updated, e := json.Marshal(tip)
	if e != nil {
		return ErrReviewerRecoveryAccounting
	}
	receipt, e := publication.CompareAndReplaceBoundFile(ctx, s.Root, name, publication.BoundFilePredecessor{Selector: name, Digest: cat.NativeDigestV3(old), ByteLength: uint64(len(old))}, updated, func(got []byte) error {
		if !bytes.Equal(got, updated) {
			return ErrReviewerRecoveryAccounting
		}
		return ctx.Err()
	})
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if e != nil || receipt == nil || !receipt.Committed || receipt.Outcome != publication.CASOutcomeCommitted || receipt.VerificationStatus != "VERIFIED" || receipt.DirectorySyncStatus != publication.DirectorySyncComplete || receipt.CloseStatus != publication.CloseComplete {
		return ErrReviewerRecoveryAccounting
	}
	return nil
}

func (s DurableStore) recoveryLedger(ctx context.Context, i reviewerRecoveryIntent, operation string, start bool) (ReviewerRecoveryAccounting, error) {
	tip, raw, a, e := s.recoveryLedgerState(ctx, i)
	if e != nil {
		if errors.Is(e, cat.ErrObservationOverflowV3) {
			return a, e
		}
		return a, recoveryFailure(ctx, nil, ErrReviewerRecoveryAccounting)
	}
	if !start {
		return a, nil
	}
	if operation != "RECOVER" && operation != "RESULT" {
		return a, ErrReviewerRecoveryAccounting
	}
	// A crash can leave at most one begin ahead of the tip: no payload work was
	// authorized by it. Adopt it as UNOBSERVED, then begin this distinct attempt.
	if tip.Ordinal == int(^uint(0)>>1) {
		return a, cat.ErrObservationOverflowV3
	}
	orphan, oe := s.recoveryControl(ctx, recoveryAttemptName(i.Request.Binding.RunID, tip.Ordinal+1), recoveryControlLimit)
	if oe == nil {
		var d reviewerRecoveryDebit
		if strictInventory(orphan, &d) != nil || d.Ordinal != tip.Ordinal+1 || d.PreviousSHA256 != cat.NativeDigestV3(raw) || d.ObservedOperations != a.ObservedOperations || d.ObservedBytes != a.ObservedBytes {
			return a, ErrReviewerRecoveryAccounting
		}
		na, err := recoveryAttemptAccounting(i, d)
		if err != nil {
			return a, err
		}
		tip.Ordinal = d.Ordinal
		tip.SHA256 = recoveryDigest(d)
		tip.Finished = nil
		if err = s.replaceRecoveryTip(ctx, i, raw, tip); err != nil {
			return a, err
		}
		raw, _ = json.Marshal(tip)
		a = na
	} else if !errors.Is(oe, os.ErrNotExist) {
		return a, ErrReviewerRecoveryAccounting
	}
	if tip.Ordinal == int(^uint(0)>>1) {
		return a, cat.ErrObservationOverflowV3
	}
	d := reviewerRecoveryDebit{Version: ReviewerRecoveryVersion, IntentSHA256: recoveryDigest(i), PreviousSHA256: cat.NativeDigestV3(raw), Operation: operation, Ordinal: tip.Ordinal + 1, ObservedOperations: a.ObservedOperations, ObservedBytes: a.ObservedBytes}
	if e = s.recoveryCreate(ctx, recoveryAttemptName(i.Request.Binding.RunID, d.Ordinal), d); e != nil {
		return a, recoveryFailure(ctx, nil, ErrReviewerRecoveryAccounting)
	}
	tip.Ordinal = d.Ordinal
	tip.SHA256 = recoveryDigest(d)
	tip.Finished = nil
	if e = s.replaceRecoveryTip(ctx, i, raw, tip); e != nil {
		return a, e
	}
	return recoveryAttemptAccounting(i, d)
}

func (s DurableStore) finishRecoveryAttempt(ctx context.Context, i reviewerRecoveryIntent, attempt ReviewerRecoveryAccounting, b *cat.CallerBudgetV3, outcome string) (ReviewerRecoveryAccounting, error) {
	tip, raw, a, e := s.recoveryLedgerState(ctx, i)
	if e != nil {
		return a, recoveryFailure(ctx, b, ErrReviewerRecoveryAccounting)
	}
	if tip.Ordinal != attempt.Operations || tip.SHA256 != attempt.AttemptSHA256 || tip.Finished != nil {
		return a, ErrReviewerRecoveryAccounting
	}
	used, _ := b.Usage()
	if used > ^uint64(0)/32-a.ObservedBytes {
		return a, cat.ErrObservationOverflowV3
	}
	f := reviewerRecoveryFinish{ReviewerRecoveryVersion, recoveryDigest(i), tip.SHA256, outcome, tip.Ordinal, used}
	if e = s.recoveryCreate(ctx, recoveryFinishName(i.Request.Binding.RunID, tip.Ordinal), f); e != nil {
		return a, recoveryFailure(ctx, b, ErrReviewerRecoveryAccounting)
	}
	r, _ := json.Marshal(f)
	ref := recoveryReference(r)
	tip.Finished = &ref
	if e = s.replaceRecoveryTip(ctx, i, raw, tip); e != nil {
		return a, e
	}
	a.ObservedBytes += used
	a.ObservedOperations++
	a.UnobservedOperations--
	return a, nil
}
