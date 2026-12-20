//go:build darwin || linux

package applicationinventory

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	cat "lsp-trace/internal/provisionalfeaturecatalog"
	"lsp-trace/internal/publication"
)

// Test-only inspection uses an explicit local bounded budget, never a public
// uncharged payload-loading route. Production Recover/Result admit first.
func (s DurableStore) loadRecovery(run string, contexts ...context.Context) (reviewerRecoveryIntent, reviewerRecoveryPlan, error) {
	ctx := context.Background()
	if len(contexts) > 0 {
		ctx = contexts[0]
	}
	i, e := s.recoveryIntent(ctx, run)
	if e != nil {
		return i, reviewerRecoveryPlan{}, e
	}
	b, e := recoveryBudget(ctx)
	if e != nil {
		return i, reviewerRecoveryPlan{}, e
	}
	return s.loadRecoveryPlan(ctx, i, b, false)
}
func correctionStoppedPlan(t *testing.T) (DurableStore, ReviewerRecoveryRequest, reviewerRecoveryPlan) {
	t.Helper()
	s, q, _ := reviewerRecoveryFixture(t)
	stop := errors.New("plan stop")
	_, err := s.recoverReviewerPublication(context.Background(), q, func(stage string) error {
		if stage == "plan" {
			return stop
		}
		return nil
	})
	if !errors.Is(err, stop) {
		t.Fatal(err)
	}
	_, p, err := s.loadRecovery(q.Binding.RunID)
	if err != nil {
		t.Fatal(err)
	}
	return s, q, p
}
func correctionWritePlan(t *testing.T, s DurableStore, q ReviewerRecoveryRequest, p reviewerRecoveryPlan) {
	t.Helper()
	raw, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(s.Directory, recoveryName(q.Binding.RunID, "plan")), raw, 0600); err != nil {
		t.Fatal(err)
	}
}
func TestReviewerRecoveryCorrectionAcknowledgement(t *testing.T) {
	for _, stage := range []string{"plan-candidate", "plan-ack"} {
		t.Run(stage, func(t *testing.T) {
			s, q, _ := reviewerRecoveryFixture(t)
			stop := errors.New("cut")
			_, err := s.recoverReviewerPublication(context.Background(), q, func(at string) error {
				if at == stage {
					return stop
				}
				return nil
			})
			if !errors.Is(err, stop) {
				t.Fatal(err)
			}
			i, err := s.recoveryIntent(context.Background(), q.Binding.RunID)
			if err != nil {
				t.Fatal(err)
			}
			raw, err := os.ReadFile(filepath.Join(s.Directory, recoveryName(q.Binding.RunID, "plan")))
			if err != nil {
				t.Fatal(err)
			}
			var p reviewerRecoveryPlan
			if strictInventory(raw, &p) != nil {
				t.Fatal("plan")
			}
			_, ackErr := s.recoveryAck(context.Background(), i)
			if stage == "plan-candidate" && !errors.Is(ackErr, os.ErrNotExist) || stage == "plan-ack" && ackErr != nil {
				t.Fatal("P1 acknowledgement boundary", ackErr)
			}
			if s.accepted(p.Head) == nil {
				t.Fatal("P1 candidate authorized before publication receipt")
			}
			if _, e := os.Lstat(filepath.Join(s.Directory, "inventory-output-"+q.Binding.RunID)); !errors.Is(e, os.ErrNotExist) {
				t.Fatal("P1 output before acknowledgement", e)
			}
			task, err := s.RecoverReviewerPublication(context.Background(), q)
			if err != nil || task.TaskID != p.Head.TaskID {
				t.Fatal("P1 candidate resume diverged", err)
			}
			if _, err = s.Result(context.Background(), task.RunID, task.TaskID); err != nil {
				t.Fatal(err)
			}
		})
	}
}
func TestReviewerRecoveryCorrectionUnacknowledgedSubstitution(t *testing.T) {
	s, q, _ := reviewerRecoveryFixture(t)
	stop := errors.New("cut")
	_, err := s.recoverReviewerPublication(context.Background(), q, func(stage string) error {
		if stage == "plan-candidate" {
			return stop
		}
		return nil
	})
	if !errors.Is(err, stop) {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(s.Directory, recoveryName(q.Binding.RunID, "plan")))
	if err != nil {
		t.Fatal(err)
	}
	var p reviewerRecoveryPlan
	if strictInventory(raw, &p) != nil {
		t.Fatal("plan")
	}
	p.Head.TaskID = strings.Repeat("b", 64)
	correctionWritePlan(t, s, q, p)
	if _, err = s.RecoverReviewerPublication(context.Background(), q); err == nil {
		t.Fatal("P1 unacknowledged substitute successor accepted")
	}
	if _, err = os.Stat(filepath.Join(s.Directory, "inventory-output-"+q.Binding.RunID)); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("P1 unacknowledged substitution published")
	}
}
func TestReviewerRecoveryCorrectionPlanIdentity(t *testing.T) {
	for _, kind := range []string{"lost", "successor"} {
		t.Run(kind, func(t *testing.T) {
			s, q, p := correctionStoppedPlan(t)
			_, before, err := s.headContext(context.Background(), q.Binding.RunID)
			if err != nil {
				t.Fatal(err)
			}
			if kind == "lost" {
				err = os.Remove(filepath.Join(s.Directory, recoveryName(q.Binding.RunID, "plan")))
				if err != nil {
					t.Fatal(err)
				}
			} else {
				p.Head.TaskID = strings.Repeat("b", 64)
				correctionWritePlan(t, s, q, p)
			}
			_, err = s.RecoverReviewerPublication(context.Background(), q)
			_, after, _ := s.headContext(context.Background(), q.Binding.RunID)
			_, statErr := os.Stat(filepath.Join(s.Directory, "inventory-output-"+q.Binding.RunID))
			if err == nil || string(before) != string(after) || !errors.Is(statErr, os.ErrNotExist) {
				t.Fatal("P1 acknowledged plan identity not preserved")
			}
			t.Log("P1 acknowledged plan identity preserved")
		})
	}
}
func mustCorrectionPlanBytes(t *testing.T, p reviewerRecoveryPlan) []byte {
	t.Helper()
	raw, e := json.Marshal(p)
	if e != nil {
		t.Fatal(e)
	}
	return raw
}
func TestReviewerRecoveryCorrectionStateRead(t *testing.T) {
	for _, kind := range []string{"oversized", "mismatched"} {
		t.Run(kind, func(t *testing.T) {
			s, q, p := correctionStoppedPlan(t)
			if kind == "oversized" {
				p.Head.State.Bytes = 1 << 40
			} else {
				p.Head.State.ID = strings.Repeat("b", 64)
			}
			correctionWritePlan(t, s, q, p)
			// Deliberately bind the malformed payload in control metadata when present:
			// this tests reference validation itself, not just the plan digest guard.
			ackPath := filepath.Join(s.Directory, recoveryName(q.Binding.RunID, "ledger-tip"))
			raw, e := os.ReadFile(ackPath)
			if e != nil {
				t.Fatal(e)
			}
			var tip reviewerRecoveryTip
			if strictInventory(raw, &tip) != nil || tip.Plan == nil {
				t.Fatal("missing canonical acknowledgement")
			}
			// Preserve the struct's canonical Ordinal,SHA256,Plan field order.
			ack := *tip.Plan
			planRaw := mustCorrectionPlanBytes(t, p)
			ack.Plan = publication.StoredObject{ID: strings.TrimPrefix(cat.NativeDigestV3(planRaw), "sha256:"), Bytes: len(planRaw)}
			ack.HeadSHA256 = recoveryDigest(p.Head)
			tip.Plan = &ack
			raw, e = json.Marshal(tip)
			if e != nil {
				t.Fatal(e)
			}
			if e = os.WriteFile(ackPath, raw, 0600); e != nil {
				t.Fatal(e)
			}
			i, openErr := s.recoveryIntent(context.Background(), q.Binding.RunID)
			if openErr != nil {
				t.Fatal(openErr)
			}
			a, openErr := s.recoveryAck(context.Background(), i)
			if openErr != nil || a.Plan != recoveryReference(mustCorrectionPlanBytes(t, p)) || a.HeadSHA256 != recoveryDigest(p.Head) {
				t.Fatal("B fixture acknowledgement did not reopen canonically", openErr)
			}
			t.Log("B acknowledgement reopens and identifies mutated plan")
			reads := 0
			ctx := context.WithValue(context.Background(), recoveryObservationKey{}, func(stage string) {
				if stage == "state-target" {
					reads++
				}
			})
			_, _, err := s.loadRecovery(q.Binding.RunID, ctx)
			if err == nil || reads != 0 {
				t.Fatal("P2 unchecked state target was opened", reads, err)
			}
			t.Log("P2 unchecked state rejected before target read")
		})
	}
}
func TestReviewerRecoveryCorrectionAdmission(t *testing.T) {
	for _, kind := range []string{"busy", "busy-existing", "busy-result", "mismatch"} {
		t.Run(kind, func(t *testing.T) {
			s, q, _ := reviewerRecoveryFixture(t)
			var task DurableTask
			if kind != "busy" {
				var err error
				task, err = s.RecoverReviewerPublication(context.Background(), q)
				if err != nil {
					t.Fatal(err)
				}
			}
			if strings.HasPrefix(kind, "busy") {
				lock, err := publication.LockReviewerOperation(context.Background(), s.Root, q.Binding.RunID)
				if err != nil {
					t.Fatal(err)
				}
				defer lock.Close()
			}
			heavy := 0
			ctx := context.WithValue(context.Background(), recoveryObservationKey{}, func(stage string) {
				if stage == "semantic-validation" || stage == "state-target" || stage == "output-verification" || strings.HasPrefix(stage, "payload:") {
					heavy++
				}
			})
			var err error
			if kind == "mismatch" {
				q.Reason = "different transaction request"
			}
			if kind == "busy-result" {
				_, err = s.Result(ctx, q.Binding.RunID, task.TaskID)
			} else {
				_, err = s.RecoverReviewerPublication(ctx, q)
			}
			if err == nil || heavy != 0 || strings.HasPrefix(kind, "busy") && !errors.Is(err, publication.ErrBoundFileBusy) {
				t.Fatal("P3 heavy work before admission", heavy, err)
			}
			t.Log("P3 refused before heavy work")
		})
	}
}
func TestReviewerRecoveryCorrectionPayloadAdmission(t *testing.T) {
	s, q, _ := reviewerRecoveryFixture(t)
	if recoveryRecordLimit != 8<<20 {
		t.Fatal("P2 record/parser ceiling differs")
	}
	reads := 0
	ctx := context.WithValue(context.Background(), recoveryObservationKey{}, func(stage string) {
		if strings.HasPrefix(stage, "payload:") {
			reads++
		}
	})
	b, err := cat.NewCallerBudgetV3(time.Now().Add(time.Minute), 1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.recoveryObject(ctx, "inventory-state-", q.Binding.State, b); !errors.Is(err, cat.ErrCallerBudgetV3) || reads != 0 {
		t.Fatal("P2 payload read before reservation", reads, err)
	}
	b, err = recoveryBudget(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.recoveryObject(ctx, "inventory-state-", q.Binding.State, b); err != nil || reads != 1 {
		t.Fatal("P2 funded payload read missing", reads, err)
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	reads = 0
	if _, err = s.recoveryObject(cancelled, "inventory-state-", q.Binding.State, b); err == nil || reads != 0 {
		t.Fatal("P2 cancelled payload read", reads, err)
	}
}
func TestReviewerRecoveryCorrectionTaskObservation(t *testing.T) {
	s, q, _ := reviewerRecoveryFixture(t)
	task, err := s.RecoverReviewerPublication(context.Background(), q)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(s.Directory, "inventory-output-"+q.Binding.RunID, "report.json")
	if err = os.WriteFile(path, []byte("tampered"), 0600); err != nil {
		t.Fatal(err)
	}
	heavy := 0
	ctx := context.WithValue(context.Background(), recoveryObservationKey{}, func(stage string) {
		if stage == "semantic-validation" || stage == "output-verification" || stage == "state-target" || strings.HasPrefix(stage, "payload:") {
			heavy++
		}
	})
	observed, err := s.Task(ctx, q.Binding.RunID, task.TaskID)
	if err != nil || observed.Status != "PUBLISHED" || heavy != 0 {
		t.Fatal("P3 Task performed full artifact verification", observed.Status, err)
	}
	intent, err := s.recoveryIntent(context.Background(), q.Binding.RunID)
	if err != nil {
		t.Fatal(err)
	}
	before, err := s.recoveryLedger(context.Background(), intent, "", false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.Result(context.Background(), q.Binding.RunID, task.TaskID); err == nil {
		t.Fatal("P3 Result failed to reject tamper")
	}
	after, err := s.recoveryLedger(context.Background(), intent, "", false)
	if err != nil || after.Operations != before.Operations+1 {
		t.Fatal("P3 tampered Result was not charged", err)
	}
	t.Log("P3 Task metadata only; Result rejects artifact tamper")
}
