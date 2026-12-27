package inventory

import (
	"context"
	ac "lsp-trace/internal/acquisition"
	"lsp-trace/internal/lsp"
	"testing"
)

// Pure classifier contract controls complement the real gopls acceptance. These
// are not snapshots, forged retained evidence, or a substitute for live replay.
func TestRelationshipAvailabilityDistinctions(t *testing.T) {
	for _, direction := range []string{"incoming", "outgoing"} {
		for _, c := range []struct {
			name, outcome, want string
			complete, typed     bool
			entries             int
			refused             bool
		}{
			{"empty", "SUCCESS", "SUCCESSFUL_EMPTY", true, true, 0, false},
			{"nonempty", "SUCCESS", "OBSERVED_NONEMPTY", true, true, 1, false},
			{"missing typed result", "SUCCESS", "UNKNOWN", true, false, 0, false},
			{"provider unavailable", "UNSUPPORTED", "UNAVAILABLE", true, false, 0, false},
			{"refused empty", "SUCCESS", "UNAVAILABLE", true, true, 0, true},
			{"incomplete empty", "SUCCESS", "PARTIAL", false, true, 0, false},
			{"partial observations", "FAILED", "PARTIAL", false, true, 1, false},
		} {
			t.Run(direction+"/"+c.name, func(t *testing.T) {
				event := ac.OperationEvent{Scheduled: ac.ScheduledOperation{NodeID: "selected", Method: "callHierarchy/" + direction + "Calls"}, Result: ac.OperationResult{Outcome: c.outcome, CaptureComplete: c.complete, Binding: ac.OperationBinding{ExecutionID: "controlled-execution", UseID: "controlled-use", Disposition: ac.OperationIssued}}}
				if c.refused {
					event.Result.Binding.Disposition = ac.OperationRefused
				}
				if c.typed {
					if direction == "incoming" {
						v := make([]lsp.CallHierarchyIncomingCall, c.entries)
						event.Result.Value.Incoming = &v
					} else {
						v := make([]lsp.CallHierarchyOutgoingCall, c.entries)
						event.Result.Value.Outgoing = &v
					}
				}
				state, _ := relationshipOperationState(event)
				if state != c.want {
					t.Fatalf("operation state=%s want=%s", state, c.want)
				}
				summary, err := relationshipDirection(context.Background(), ac.MixedExecutionResult{Operations: []ac.OperationEvent{event}}, RelationshipSymbol{NodeID: "selected"}, direction)
				if err != nil || summary.State != c.want {
					t.Fatalf("summary=%+v err=%v", summary, err)
				}
				if c.want == "UNAVAILABLE" && (summary.UnavailableUses != 1 || summary.SuccessfulEmptyUses != 0) {
					t.Fatalf("unavailable represented as empty: %+v", summary)
				}
				if c.want == "SUCCESSFUL_EMPTY" && (summary.SuccessfulEmptyUses != 1 || summary.UnavailableUses != 0) {
					t.Fatalf("empty represented as unavailable: %+v", summary)
				}
			})
		}
	}
}
