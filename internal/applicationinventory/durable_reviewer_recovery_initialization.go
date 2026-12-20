//go:build darwin || linux

package applicationinventory

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
)

// Admission is immutable and precedes every semantic read or ledger advancement.
// Only its absence permits completion of the exact first-attempt prefix. It is
// never permission to reconstruct a later tip or observed-work checkpoint.
type reviewerRecoveryAdmission struct {
	Version, IntentSHA256, FirstAttemptSHA256 string
}

func recoveryFirstAttempt(i reviewerRecoveryIntent) reviewerRecoveryDebit {
	return reviewerRecoveryDebit{Version: ReviewerRecoveryVersion, IntentSHA256: recoveryDigest(i), PreviousSHA256: recoveryDigest(i), Operation: "RECOVER", Ordinal: 1}
}
func recoveryAdmission(i reviewerRecoveryIntent) reviewerRecoveryAdmission {
	return reviewerRecoveryAdmission{ReviewerRecoveryVersion, recoveryDigest(i), recoveryDigest(recoveryFirstAttempt(i))}
}
func (s DurableStore) recoveryAdmitted(ctx context.Context, i reviewerRecoveryIntent) error {
	raw, e := s.recoveryControl(ctx, recoveryName(i.Request.Binding.RunID, "admitted"), recoveryControlLimit)
	if e != nil {
		return e
	}
	var a reviewerRecoveryAdmission
	if strictInventory(raw, &a) != nil || a != recoveryAdmission(i) {
		return ErrReviewerRecoveryAccounting
	}
	return nil
}
func (s DurableStore) initializeRecovery(ctx context.Context, i reviewerRecoveryIntent, stop func(string) error) error {
	if e := s.recoveryAdmitted(ctx, i); e == nil {
		return nil
	} else if !errors.Is(e, os.ErrNotExist) {
		return recoveryFailure(ctx, nil, ErrReviewerRecoveryAccounting)
	}
	run := i.Request.Binding.RunID
	// All possible acknowledged progress has either admission, a finish, another
	// begin or a plan. These fixed probes also refuse partial control deletion.
	if _, e := os.Lstat(filepath.Join(s.Directory, "inventory-output-"+run)); !errors.Is(e, os.ErrNotExist) {
		return ErrReviewerRecoveryOutput
	}
	for _, name := range []string{recoveryFinishName(run, 1), recoveryAttemptName(run, 2), recoveryName(run, "plan")} {
		if e := ctx.Err(); e != nil {
			return e
		}
		if _, e := os.Lstat(filepath.Join(s.Directory, name)); !errors.Is(e, os.ErrNotExist) {
			return ErrReviewerRecoveryAccounting
		}
	}
	first := recoveryFirstAttempt(i)
	tip := reviewerRecoveryTip{Ordinal: 1, SHA256: recoveryDigest(first)}
	entries := []struct {
		name, cut string
		value     any
	}{
		{recoveryAttemptName(run, 1), "initial-begin", first},
		{recoveryName(run, "ledger-tip"), "initial-tip", tip},
		{recoveryName(run, "admitted"), "initial-admitted", recoveryAdmission(i)},
	}
	exists := make([]bool, len(entries))
	for n, entry := range entries {
		want, _ := json.Marshal(entry.value)
		raw, e := s.recoveryControl(ctx, entry.name, recoveryControlLimit)
		if errors.Is(e, os.ErrNotExist) {
			continue
		}
		if e != nil || !bytes.Equal(raw, want) {
			return recoveryFailure(ctx, nil, ErrReviewerRecoveryAccounting)
		}
		exists[n] = true
	}
	if exists[1] && !exists[0] || exists[2] && !exists[1] {
		return ErrReviewerRecoveryAccounting
	}
	for n, entry := range entries {
		if exists[n] {
			continue
		}
		if e := s.recoveryCreate(ctx, entry.name, entry.value); e != nil {
			return e
		}
		if e := stop(entry.cut); e != nil {
			return e
		}
	}
	return nil
}
