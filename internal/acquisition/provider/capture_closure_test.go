package provider

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"testing"

	"lsp-trace/internal/fileuri"
)

// Capture-owned closure of execution/finalization correspondence. Genuine replay
// is a prerequisite for corruption tests, not a substitute rejection witness.
func captureClosure(t *testing.T) {
	t.Run("execution-cause-membership", func(t *testing.T) {
		for _, deadline := range []bool{false, true} {
			for _, removeAll := range []bool{false, true} {
				t.Run(fmt.Sprintf("deadline-%t/remove-all-%t", deadline, removeAll), func(t *testing.T) {
					scope, plan, _ := captureFixture(t)
					stop, cleanup := error(context.Canceled), error(context.DeadlineExceeded)
					other := CaptureDeadline
					if deadline {
						stop, cleanup = cleanup, stop
						other = CaptureCanceled
					}
					inv, state, _ := exactCapture(t, scope, plan, &captureFake{caps: `{"definitionProvider":true}`, failMethod: "textDocument/definition", failError: fmt.Errorf("write: %w", stop)}, cleanup)
					if err := repairReplay(inv, state); err != nil {
						t.Fatalf("fixture genuine replay: %v", err)
					}
					if removeAll {
						state.FinalContextStops = nil
					} else {
						state.FinalContextStops = []CaptureContextStop{other}
					}
					if err := repairReplay(inv, state); err == nil {
						t.Fatal("P2.closure.membership: missing execution cause accepted")
					}
				})
			}
		}
	})
	t.Run("producer", func(t *testing.T) {
		for _, method := range []string{"textDocument/definition", "textDocument/didOpen"} {
			for _, deadline := range []bool{false, true} {
				for _, nilFinal := range []bool{false, true} {
					t.Run(fmt.Sprintf("%s/deadline-%t/nil-final-%t", method, deadline, nilFinal), func(t *testing.T) {
						scope, plan, _ := captureFixture(t)
						stop, cleanup := error(context.Canceled), error(context.DeadlineExceeded)
						cause := CaptureCanceled
						if deadline {
							stop, cleanup = cleanup, stop
							cause = CaptureDeadline
						}
						session, err := PrepareCapture(context.Background(), scope, plan, repairPublisher)
						if err != nil {
							t.Fatal("fixture prepare:", err)
						}
						fake := &captureFake{caps: `{"definitionProvider":true}`, failMethod: method, failError: fmt.Errorf("execution: %w", stop)}
						client := fake.client(t)
						init, err := client.InitializeObserved(context.Background(), fileuri.FromPath(scope.Workspace))
						if err != nil {
							t.Fatal("fixture initialize:", err)
						}
						execution := session.Execute(context.Background(), client, init)
						if !errors.Is(execution, stop) {
							t.Fatal("fixture typed execution stop missing:", execution)
						}
						var final error
						want := []CaptureContextStop{cause}
						if !nilFinal {
							final = fmt.Errorf("cleanup: %w", cleanup)
							want = []CaptureContextStop{CaptureCanceled, CaptureDeadline}
						}
						ir, sr := session.Finish(final).Bytes()
						var inv CaptureInvocation
						var state CaptureState
						if err := json.Unmarshal(ir, &inv); err != nil {
							t.Fatal(err)
						}
						if err := json.Unmarshal(sr, &state); err != nil {
							t.Fatal(err)
						}
						captureCheck(t, "P4-aggregate-causes", func() bool { return slices.Equal(state.FinalContextStops, want) })
						captureCheck(t, "P2-producer-replay", func() bool { return repairReplay(inv, state) == nil })
						if nilFinal {
							captureCheck(t, "P4-nil-final-diagnostic", func() bool { return state.Failure == execution.Error() })
						}
					})
				}
			}
		}
	})
}
