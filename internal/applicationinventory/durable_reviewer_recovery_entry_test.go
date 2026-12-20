//go:build darwin || linux

package applicationinventory

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"lsp-trace/internal/publication"
)

// Root-scoped observation catches the old Result.Background path too. Negative
// fixtures stop at the payload-reader boundary, avoiding large allocations.
func entryReadObserver(t *testing.T, s DurableStore, stop bool) (*atomic.Int64, *atomic.Int64, context.Context) {
	t.Helper()
	reads := new(atomic.Int64)
	lost := new(atomic.Int64)
	ctx := context.WithValue(context.Background(), struct{ entry bool }{true}, "caller")
	inventoryHeadReadObservers.Store(s.Root.Path(), func(got context.Context, _ int64) error {
		reads.Add(1)
		if got != ctx {
			lost.Add(1)
		}
		if stop {
			return errors.New("test intercepted head payload read")
		}
		return nil
	})
	t.Cleanup(func() { inventoryHeadReadObservers.Delete(s.Root.Path()) })
	return reads, lost, ctx
}
func TestReviewerRecoveryPublicHeadEntry(t *testing.T) {
	for _, operation := range []string{"Task", "Result"} {
		t.Run(operation, func(t *testing.T) {
			for _, kind := range []string{"oversized", "missing-intent", "missing-tip", "mismatched-intent", "all-control-missing-global-cap", "all-control-missing-small", "cancelled", "healthy"} {
				t.Run(kind, func(t *testing.T) {
					s, q, _ := reviewerRecoveryFixture(t)
					task, err := s.RecoverReviewerPublication(context.Background(), q)
					if err != nil {
						t.Fatal(err)
					}
					switch kind {
					case "missing-intent":
						err = os.Remove(filepath.Join(s.Directory, recoveryName(q.Binding.RunID, "intent")))
					case "missing-tip":
						err = os.Remove(filepath.Join(s.Directory, recoveryName(q.Binding.RunID, "ledger-tip")))
					case "mismatched-intent":
						i, e := s.recoveryIntent(context.Background(), q.Binding.RunID)
						if e != nil {
							t.Fatal(e)
						}
						i.Request.RecoveryID = strings.Repeat("b", 64)
						err = entryReplaceIntent(t, s, q, i)
					case "all-control-missing-global-cap", "all-control-missing-small":
						for _, name := range []string{"intent", "admitted", "ledger-tip", "plan"} {
							if e := os.Remove(filepath.Join(s.Directory, recoveryName(q.Binding.RunID, name))); e != nil {
								t.Fatal(e)
							}
						}
					}
					if err != nil {
						t.Fatal(err)
					}
					if kind != "healthy" && kind != "cancelled" && kind != "all-control-missing-small" {
						length := int64(recoveryHeadLimit + 1)
						if kind == "all-control-missing-global-cap" {
							length = (8 << 20) + 1
						}
						if err = os.Truncate(filepath.Join(s.Directory, inventoryHeadName(q.Binding.RunID)), length); err != nil {
							t.Fatal(err)
						}
					}
					reads, lost, ctx := entryReadObserver(t, s, kind != "healthy" && kind != "all-control-missing-small")
					if kind == "cancelled" {
						cancelled, cancel := context.WithCancel(ctx)
						cancel()
						ctx = cancelled
					}
					if operation == "Task" {
						var observed DurableTask
						observed, err = s.Task(ctx, q.Binding.RunID, task.TaskID)
						if kind == "healthy" && observed.Status != "PUBLISHED" {
							t.Fatal("A healthy recovery Task", observed.Status, err)
						}
					} else {
						_, err = s.Result(ctx, q.Binding.RunID, task.TaskID)
					}
					if kind == "healthy" {
						if err != nil || reads.Load() == 0 || lost.Load() != 0 {
							t.Fatal("A healthy entry lost caller context", reads.Load(), lost.Load(), err)
						}
					} else {
						if kind == "all-control-missing-small" {
							if err == nil || reads.Load() != 1 || lost.Load() != 0 {
								t.Fatal("A orphan recovery head entered ordinary acceptance", reads.Load(), lost.Load(), err)
							}
							return
						}
						if err == nil || reads.Load() != 0 {
							t.Fatal("A head payload reader invoked before entry refusal", reads.Load(), err)
						}
						if kind == "cancelled" && !errors.Is(err, context.Canceled) {
							t.Fatal("A caller cancellation lost", err)
						}
					}
				})
			}
		})
	}
}
func entryReplaceIntent(t *testing.T, s DurableStore, q ReviewerRecoveryRequest, i reviewerRecoveryIntent) error {
	t.Helper()
	raw, e := json.Marshal(i)
	if e != nil {
		return e
	}
	return os.WriteFile(filepath.Join(s.Directory, recoveryName(q.Binding.RunID, "intent")), raw, 0600)
}

func TestReviewerRecoveryPublicEntryOrdinaryCompatibility(t *testing.T) {
	for _, large := range []bool{false, true} {
		t.Run(fmt.Sprint(large), func(t *testing.T) {
			s, task := recordFixture(t, 1)
			if large {
				h, old, e := s.headContext(context.Background(), task.RunID)
				if e != nil {
					t.Fatal(e)
				}
				// An accepted ordinary control head can legitimately exceed the recovery
				// limit. This authors a fixture precondition, not a recovery/lease renewal.
				h.Prompt = strings.Repeat("ordinary fixture prompt ", 8192)
				h.AcceptanceDeadline = time.Now().Add(10 * time.Second).UnixNano()
				id, e := newDurableID()
				if e != nil {
					t.Fatal(e)
				}
				h.Acceptance = "inventory-accepted-" + h.RunID + "-" + id
				raw, e := s.change(context.Background(), old, h)
				if e != nil {
					t.Fatal(e)
				}
				if len(raw) <= recoveryHeadLimit || len(raw) > 8<<20 {
					t.Fatal("ordinary size fixture")
				}
				if e = publication.PublishTimedCompletion(context.Background(), s.Root, h.Acceptance, inventoryAcceptance(h), time.Unix(0, h.AcceptanceDeadline)); e != nil {
					t.Fatal(e)
				}
			}
			reads, lost, ctx := entryReadObserver(t, s, false)
			got, e := s.Task(ctx, task.RunID, task.TaskID)
			if e != nil || got.Status != "PENDING" || reads.Load() == 0 || lost.Load() != 0 {
				t.Fatal("A ordinary Task compatibility", got.Status, e)
			}
			// Result is invalid for this Describe head, but its initial head observation
			// must still honor the caller context, with no recovery-size restriction.
			reads.Store(0)
			lost.Store(0)
			if _, e = s.Result(ctx, task.RunID, task.TaskID); e == nil || reads.Load() == 0 || lost.Load() != 0 {
				t.Fatal("A ordinary Result entry context", reads.Load(), lost.Load(), e)
			}
		})
	}
}
