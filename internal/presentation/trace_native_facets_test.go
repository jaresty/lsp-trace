package presentation

import (
	"encoding/json"
	"strings"
	"testing"

	"lsp-trace/internal/acquisition"
	"lsp-trace/internal/graphprovenance"
)

// Presentation-only inputs exercise conflict reduction, not native admission.
func TestNativeTraceFacetConflictsAndSecretSuppression(t *testing.T) {
	const method = "callHierarchy/incomingCalls"
	const secret = "RAW_FIXTURE_REASON_OR_PROTOCOL_DO_NOT_RENDER"
	for _, tc := range []struct {
		name     string
		statuses []acquisition.ExpansionStatus
		want     string
	}{
		{"empty", []acquisition.ExpansionStatus{acquisition.SuccessEmpty}, "OBSERVED_EMPTY"},
		{"repeated-empty", []acquisition.ExpansionStatus{acquisition.SuccessEmpty, acquisition.SuccessEmpty}, "OBSERVED_EMPTY"},
		{"empty-then-unavailable", []acquisition.ExpansionStatus{acquisition.SuccessEmpty, acquisition.Unsupported}, "PARTIAL"},
		{"unavailable-then-empty", []acquisition.ExpansionStatus{acquisition.Unsupported, acquisition.SuccessEmpty}, "PARTIAL"},
		{"empty-then-nonempty", []acquisition.ExpansionStatus{acquisition.SuccessEmpty, acquisition.SuccessNonempty}, "PARTIAL"},
		{"conflict-stays-partial", []acquisition.ExpansionStatus{acquisition.SuccessEmpty, acquisition.Unsupported, acquisition.SuccessEmpty}, "PARTIAL"},
		{"known-operation-without-facet", nil, "UNAVAILABLE (facet status unavailable)"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var opened graphprovenance.NativeOpened
			for _, status := range tc.statuses {
				opened.Views.Targets = append(opened.Views.Targets, acquisition.TargetResult{Incoming: acquisition.DirectionResult{Expansions: []acquisition.Expansion{{NodeID: "root", Reason: secret, Methods: []acquisition.MethodOutcome{{Method: method, Status: status, Reason: secret}}}}}})
			}
			opened.Record.Operations = []graphprovenance.NativeOperationRecord{{Observation: acquisition.SemanticObservation{NodeID: "root", Method: method, Reason: secret, Params: json.RawMessage(`"` + secret + `"`), Protocol: json.RawMessage(`"` + secret + `"`)}}}
			// A different facet and a different node must not overwrite this CALLS facet.
			opened.Views.Targets = append(opened.Views.Targets, acquisition.TargetResult{Outgoing: acquisition.DirectionResult{Expansions: []acquisition.Expansion{{NodeID: "root", Methods: []acquisition.MethodOutcome{{Method: "textDocument/definition", Status: acquisition.SuccessNonempty, Reason: secret}}}, {NodeID: "other", Methods: []acquisition.MethodOutcome{{Method: method, Status: acquisition.SuccessNonempty, Reason: secret}}}}}})
			got := nativeTraceFacets(opened)
			if got["root"][method] != tc.want || got["other"][method] != "OBSERVED_NONEMPTY" {
				t.Fatalf("facets=%v", got)
			}
			raw, err := json.Marshal(got)
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(string(raw), secret) {
				t.Fatal("raw diagnostic/protocol leaked into presentation")
			}
		})
	}
}
