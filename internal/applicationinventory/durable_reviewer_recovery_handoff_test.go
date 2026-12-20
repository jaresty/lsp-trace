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

	sc "lsp-trace/internal/inventorysuccessor/sourcecontinuation"
	"lsp-trace/internal/publication"
)

func TestReviewerRecoveryDescriptionHandoffSinglePass(t *testing.T) {
	s, q, _ := reviewerRecoveryFixture(t)
	task, err := s.RecoverReviewerPublication(context.Background(), q)
	if err != nil {
		t.Fatal(err)
	}
	for operation := 0; operation < 2; operation++ {
		calls := 0
		ctx := context.WithValue(context.Background(), recoveryObservationKey{}, func(stage string) {
			if stage == "description-reconstruction" {
				calls++
			}
		})
		if _, err = s.Result(ctx, task.RunID, task.TaskID); err != nil {
			t.Fatal(err)
		}
		if calls != 1 {
			t.Fatalf("P1 fresh Result semantic reconstructions = %d, want 1", calls)
		}
	}
	t.Log("P1 fresh Result semantic reconstructions = 1")
}

func TestReviewerRecoveryDescriptionHandoffMutationWindow(t *testing.T) {
	for _, mutation := range []string{"remove", "content", "length", "substitute", "symlink", "hardlink", "cancel"} {
		t.Run(mutation, func(t *testing.T) {
			s, q, _ := reviewerRecoveryFixture(t)
			task, err := s.RecoverReviewerPublication(context.Background(), q)
			if err != nil {
				t.Fatal(err)
			}
			intent, plan, err := s.loadRecovery(task.RunID)
			if err != nil {
				t.Fatal(err)
			}
			var original durableInventoryHead
			if err = decodeInventoryHead(intent.ClaimedHead, &original); err != nil {
				t.Fatal(err)
			}
			b, err := recoveryBudget(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			v, _, _, err := s.validateReviewerRecovery(context.Background(), intent.Request, original, intent.ClaimedHead, b)
			if err != nil {
				t.Fatal("precondition", err)
			}
			path := filepath.Join(s.Directory, "inventory-description-"+v.Descriptions[0].ID+".json")
			raw, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			base, cancel := context.WithCancel(context.Background())
			defer cancel()
			reached, checked, semantic := false, false, 0
			ctx := context.WithValue(base, recoveryObservationKey{}, func(stage string) {
				if stage == "description-reconstruction" {
					semantic++
				}
				if stage == "description-handoff-checked" {
					checked = true
				}
				if stage != "description-handoff" {
					return
				}
				reached = true
				switch mutation {
				case "remove":
					err = os.Remove(path)
				case "content":
					raw[0] ^= 1
					err = os.WriteFile(path, raw, 0600)
				case "length":
					err = os.WriteFile(path, append(raw, ' '), 0600)
				case "substitute":
					err = os.Remove(path)
					if err == nil {
						raw[0] ^= 1
						err = os.WriteFile(path, raw, 0600)
					}
				case "symlink", "hardlink":
					outside := filepath.Join(t.TempDir(), "outside.json")
					if err = os.WriteFile(outside, raw, 0600); err == nil {
						err = os.Remove(path)
					}
					if err == nil {
						if mutation == "symlink" {
							err = os.Symlink(outside, path)
						} else {
							err = os.Link(outside, path)
						}
					}
				case "cancel":
					cancel()
				}
				if err != nil {
					t.Fatal(err)
				}
			})
			b, err = recoveryBudget(ctx)
			if err != nil {
				t.Fatal(err)
			}
			got := s.verifyRecoveryPlan(ctx, intent, plan, b)
			if !reached || semantic != 1 {
				t.Fatalf("mutation window not reached after one semantic pass: reached=%v passes=%d err=%v", reached, semantic, got)
			}
			if checked || got == nil {
				t.Fatalf("P2/P3 handoff admitted mutation: checked=%v err=%v", checked, got)
			}
			if mutation == "cancel" {
				if !errors.Is(recoveryFailure(ctx, b, got), context.Canceled) {
					t.Fatal("P3 classification", got)
				}
			} else if !errors.Is(got, sc.ErrDurableDescribeV1) {
				t.Fatal("P2 classification", got)
			}
			t.Log("P2/P3 refused at handoff after exactly one successful semantic pass")
		})
	}
}

func TestReviewerRecoveryDescriptionHandoffBinding(t *testing.T) {
	s, q, h := reviewerRecoveryFixture(t)
	_, raw, err := s.head(q.Binding.RunID)
	if err != nil {
		t.Fatal(err)
	}
	b, err := recoveryBudget(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var handoff validatedRecoveryDescriptions
	v, _, _, err := s.validateReviewerRecoveryForHandoff(context.Background(), q, h, raw, b, &handoff)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = handoff.recheck(context.Background(), s, h.State, v, b); err != nil {
		t.Fatal("valid snapshot", err)
	}
	for _, mutation := range []string{"root", "state-ref", "state-bytes"} {
		t.Run(mutation, func(t *testing.T) {
			store, ref, state := s, h.State, v
			switch mutation {
			case "root":
				root, e := publication.OpenRoot(s.Directory)
				if e != nil {
					t.Fatal(e)
				}
				defer root.Close()
				store.Root = root
			case "state-ref":
				ref.Bytes++
			case "state-bytes":
				state.Interpreter += "changed"
			}
			if _, err := handoff.recheck(context.Background(), store, ref, state, b); !errors.Is(err, ErrReviewerRecoveryBinding) {
				t.Fatal("P2 state/root mix admitted", err)
			}
		})
	}
	t.Log("P2 exact state bytes, reference, and root capability bound")
}

func TestReviewerRecoveryDescriptionHandoffFrozenOutput(t *testing.T) {
	s, q, original := reviewerRecoveryFixture(t)
	task, err := s.RecoverReviewerPublication(context.Background(), q)
	if err != nil {
		t.Fatal(err)
	}
	intent, plan, err := s.loadRecovery(task.RunID)
	if err != nil {
		t.Fatal(err)
	}
	before := recoveryFiles(t, filepath.Join(s.Directory, "inventory-output-"+task.RunID))
	_, headBefore, err := s.head(task.RunID)
	if err != nil {
		t.Fatal(err)
	}
	planBefore, _ := json.Marshal(plan)
	var observed uint64
	for op := 0; op < 2; op++ {
		report, err := s.Result(context.Background(), task.RunID, task.TaskID)
		if err != nil {
			t.Fatal(err)
		}
		if report.SemanticReservedNS != original.SemanticNS || report.PublicationRunReservedBytes != original.Used || report.PublicationRunWork != original.Work || report.PublicationRunPackets != original.Packets {
			t.Fatal("P5 historical counters changed")
		}
		ledger, err := s.recoveryLedger(context.Background(), intent, "", false)
		if err != nil {
			t.Fatal(err)
		}
		if ledger.ObservedBytes <= observed || ledger.ObservedOperations != op+2 {
			t.Fatal("P5 actual operation not observed", ledger)
		}
		observed = ledger.ObservedBytes
	}
	_, headAfter, err := s.head(task.RunID)
	if err != nil || !bytes.Equal(headBefore, headAfter) {
		t.Fatal("P5 head changed", err)
	}
	_, afterPlan, err := s.loadRecovery(task.RunID)
	if err != nil {
		t.Fatal(err)
	}
	planAfter, _ := json.Marshal(afterPlan)
	if !bytes.Equal(planBefore, planAfter) {
		t.Fatal("P5 plan/report changed")
	}
	after := recoveryFiles(t, filepath.Join(s.Directory, "inventory-output-"+task.RunID))
	if len(before) != len(after) {
		t.Fatal("P5 output count changed")
	}
	for path, raw := range before {
		if !bytes.Equal(raw, after[path]) {
			t.Fatal("P5 output bytes changed", path)
		}
	}
	t.Log("P5 historical head, plan, report, catalog and publication bytes frozen; fresh attempts observed")
}
