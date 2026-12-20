package censusresult_test

import (
	"encoding/json"
	"strings"
	"testing"

	. "lsp-trace/internal/censusresult"
	"lsp-trace/internal/schema"
)

func TestReviewerRecoveryDiagnosticSchema(t *testing.T) {
	for _, op := range []string{"recovery-binding", "recover-review", "result"} {
		for _, cause := range []string{"BINDING", "UNSUPPORTED", "OUTPUT", "BUDGET", "CANCELED", "DEADLINE", "OVERFLOW", "ACCOUNTING", "BUSY", "UNCONFIRMED"} {
			d := ReviewerRecoveryDiagnostic{OperationDiagnostic: OperationDiagnostic{SchemaVersion: ReviewerRecoveryDiagnosticSchemaVersion, Operation: op, Reason: OperationUnconfirmed, Action: "OBSERVE_CURRENT_TASK", Recovery: &OperationRecovery{RunID: strings.Repeat("a", 64), StoreContext: "SAME_SELECTION"}}, Cause: cause}
			raw, e := MarshalReviewerRecoveryDiagnostic(d)
			if e != nil {
				t.Fatal(e)
			}
			if _, e = DecodeReviewerRecoveryDiagnostic(raw); e != nil {
				t.Fatal(e)
			}
			if _, e = schema.ValidateFor(raw, schema.FamilyReviewerRecoveryDiagnostic, "v2"); e != nil {
				t.Fatal(e)
			}
			for _, kind := range []string{"unknown", "retry", "cause", "operation", "missing", "alias", "action", "nested"} {
				var m map[string]any
				json.Unmarshal(raw, &m)
				switch kind {
				case "unknown":
					m["secret"] = "private"
				case "retry":
					m["retry"] = true
				case "cause":
					m["recovery_cause"] = "UNKNOWN"
				case "operation":
					m["operation"] = "submit"
				case "missing":
					delete(m, "retry")
				case "alias":
					m["Retry"] = false
				case "action":
					m["action"] = "STOP"
				case "nested":
					m["recovery"].(map[string]any)["Run_ID"] = strings.Repeat("a", 64)
				}
				bad, _ := json.Marshal(m)
				if _, e = DecodeReviewerRecoveryDiagnostic(bad); e == nil {
					t.Fatal("closed decoder accepted", kind)
				}
				if _, e = schema.ValidateFor(bad, schema.FamilyReviewerRecoveryDiagnostic, "v2"); e == nil {
					t.Fatal("closed schema accepted", kind)
				}
			}
		}
	}
	for _, tc := range []struct {
		reason        OperationReason
		cause, action string
	}{{InvalidOperation, "INPUT", "STOP"}, {StorePathInvalid, "CONFIG", "CORRECT_CONFIG"}, {RunUnavailable, "UNSUPPORTED", "STOP"}} {
		raw, e := MarshalReviewerRecoveryDiagnostic(ReviewerRecoveryDiagnostic{OperationDiagnostic: OperationDiagnostic{SchemaVersion: ReviewerRecoveryDiagnosticSchemaVersion, Operation: "recover-review", Reason: tc.reason, Action: tc.action}, Cause: tc.cause})
		if e != nil {
			t.Fatal(e)
		}
		if _, e = schema.ValidateFor(raw, schema.FamilyReviewerRecoveryDiagnostic, "v2"); e != nil {
			t.Fatal(e)
		}
	}
}
