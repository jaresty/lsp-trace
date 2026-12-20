//go:build darwin || linux

package applicationinventory

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	cat "lsp-trace/internal/provisionalfeaturecatalog"
)

// Refusal may retain only truthful attempt accounting, never alter an input,
// publish output, or create a plan/receipt. This replaces v2's no-intent oracle.
func assertRecoveryRefusalOnlyAccounting(t *testing.T, s DurableStore, run string, before map[string][]byte) {
	t.Helper()
	after := recoveryFiles(t, s.Directory)
	for k, v := range before {
		if got, ok := after[k]; !ok || !bytes.Equal(got, v) {
			t.Fatal("P4 refusal altered original bytes", k)
		}
	}
	allowed := map[string]bool{recoveryName(run, "intent"): true, recoveryName(run, "admitted"): true, recoveryName(run, "ledger-tip"): true, recoveryAttemptName(run, 1): true, recoveryFinishName(run, 1): true}
	added := false
	for k := range after {
		if _, ok := before[k]; !ok {
			added = true
			if filepath.Dir(k) != "/" || !allowed[filepath.Base(k)] {
				t.Fatal("P4 refusal created non-accounting artifact", k)
			}
		}
	}
	if _, e := os.Lstat(filepath.Join(s.Directory, "inventory-output-"+run)); !errors.Is(e, os.ErrNotExist) {
		t.Fatal("P4 refusal created output", e)
	}
	if added {
		i, e := s.recoveryIntent(context.Background(), run)
		if e != nil {
			t.Fatal(e)
		}
		a, e := s.recoveryLedger(context.Background(), i, "", false)
		if e != nil || a.Operations != 1 || a.ObservedOperations != 1 || a.UnobservedOperations != 0 {
			t.Fatal("P2 refusal accounting", a, e)
		}
		raw, e := s.recoveryControl(context.Background(), recoveryFinishName(run, 1), recoveryControlLimit)
		var f reviewerRecoveryFinish
		if e != nil || strictInventory(raw, &f) != nil || f.Outcome != "FAILED" {
			t.Fatal("P2 refusal reported success", e)
		}
	}
}

func TestReviewerRecoveryObservationInterrupted(t *testing.T) {
	s, q, _ := reviewerRecoveryFixture(t)
	ctx, cancel := context.WithCancel(context.Background())
	_, e := s.recoverReviewerPublication(ctx, q, func(stage string) error {
		if stage == "plan" {
			cancel()
			return ctx.Err()
		}
		return nil
	})
	cancel()
	if !errors.Is(e, context.Canceled) {
		t.Fatal("P5 cancellation identity", e)
	}
	i, e := s.recoveryIntent(context.Background(), q.Binding.RunID)
	if e != nil {
		t.Fatal(e)
	}
	a, e := s.recoveryLedger(context.Background(), i, "", false)
	if e != nil || a.Operations != 1 || a.ObservedOperations != 0 || a.UnobservedOperations != 1 {
		t.Fatal("P2 interrupted observation reported known", a, e)
	}
	task, e := s.RecoverReviewerPublication(context.Background(), q)
	if e != nil {
		t.Fatal(e)
	}
	r, e := s.Result(context.Background(), task.RunID, task.TaskID)
	if e != nil || r.ReviewerRecovery.Operations != 3 || r.ReviewerRecovery.ObservedOperations != 2 || r.ReviewerRecovery.UnobservedOperations != 1 || r.ReviewerRecovery.ObservedBytes == 0 {
		t.Fatal("P2 lost interrupted attempt", r.ReviewerRecovery, e)
	}
	t.Log("P2 interrupted work remains unknown after successful resume and Result")
}
func TestReviewerRecoveryObservationOverflow(t *testing.T) {
	b, e := recoveryBudget(context.Background())
	if e != nil {
		t.Fatal(e)
	}
	if e = b.Reserve(context.Background(), ^uint64(0)/32); e != nil {
		t.Fatal(e)
	}
	if e = b.Reserve(context.Background(), 1); !errors.Is(e, cat.ErrObservationOverflowV3) {
		t.Fatal("P5 overflow not refused", e)
	}
	if e = recoveryFailure(context.Background(), b, ErrReviewerRecoveryBinding); !errors.Is(e, cat.ErrObservationOverflowV3) {
		t.Fatal("P5 overflow collapsed to binding", e)
	}
	t.Log("P5 arithmetic overflow preserves its cause")
}
func TestReviewerRecoveryOldWireRefused(t *testing.T) {
	s, q, _ := reviewerRecoveryFixture(t)
	raw, _ := json.Marshal(q)
	var object map[string]json.RawMessage
	json.Unmarshal(raw, &object)
	if len(object) != 7 {
		t.Fatal("P3 request acquired obsolete fields", len(object))
	}
	// Preserve typed field order, so unknown-field rejection is not vacuously
	// supplied by the canonical JSON ordering guard.
	old := append(append([]byte(nil), raw[:len(raw)-1]...), []byte(`,"BytesPerOperation":67108864,"MaxOperations":8}`)...)
	if _, e := DecodeReviewerRecoveryRequest(old); e == nil {
		t.Fatal("P3 obsolete quota fields accepted")
	}
	q.Binding.Version = "lsp-trace.reviewer-publication-recovery.v2"
	old, _ = json.Marshal(q)
	if _, e := DecodeReviewerRecoveryRequest(old); e == nil {
		t.Fatal("P3 old wire reinterpreted")
	}
	// An authored v2-shaped intent is preserved byte for byte on refusal.
	path := filepath.Join(s.Directory, recoveryName(q.Binding.RunID, "intent"))
	artifact := []byte(`{"Version":"lsp-trace.reviewer-publication-recovery.v2","PrepaidFirstOperation":67108864}`)
	if e := os.WriteFile(path, artifact, 0600); e != nil {
		t.Fatal(e)
	}
	q.Binding.Version = ReviewerRecoveryVersion
	before := recoveryFiles(t, s.Directory)
	if _, e := s.RecoverReviewerPublication(context.Background(), q); e == nil {
		t.Fatal("P3 old intent accepted")
	}
	after := recoveryFiles(t, s.Directory)
	if len(after) != len(before) {
		t.Fatal("P3 old intent refusal mutated store")
	}
	for k, v := range before {
		if !bytes.Equal(after[k], v) {
			t.Fatal("P3 old artifact changed", k)
		}
	}
	t.Log("P3 old wire and intent refused without modification")
}
func TestReviewerRecoveryObservationOrphanBegin(t *testing.T) {
	s, q, _ := reviewerRecoveryFixture(t)
	ctx := context.Background()
	if _, e := s.RecoverReviewerPublication(ctx, q); e != nil {
		t.Fatal(e)
	}
	i, e := s.recoveryIntent(ctx, q.Binding.RunID)
	if e != nil {
		t.Fatal(e)
	}
	_, raw, a, e := s.recoveryLedgerState(ctx, i)
	if e != nil {
		t.Fatal(e)
	}
	d := reviewerRecoveryDebit{Version: ReviewerRecoveryVersion, IntentSHA256: recoveryDigest(i), PreviousSHA256: cat.NativeDigestV3(raw), Operation: "RESULT", Ordinal: 2, ObservedOperations: a.ObservedOperations, ObservedBytes: a.ObservedBytes}
	if e = s.recoveryCreate(ctx, recoveryAttemptName(q.Binding.RunID, 2), d); e != nil {
		t.Fatal(e)
	}
	task, e := s.RecoverReviewerPublication(ctx, q)
	if e != nil {
		t.Fatal(e)
	}
	r, e := s.Result(ctx, task.RunID, task.TaskID)
	if e != nil || r.ReviewerRecovery.Operations != 4 || r.ReviewerRecovery.UnobservedOperations != 1 || r.ReviewerRecovery.ObservedOperations != 3 {
		t.Fatal("P2 orphan was reused or forgotten", r.ReviewerRecovery, e)
	}
	t.Log("P2 orphan begin counted as unobserved, never reused")
}
