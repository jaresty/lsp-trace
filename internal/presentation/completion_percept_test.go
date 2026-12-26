package presentation

import (
	"lsp-trace/internal/acquisition"
	"lsp-trace/internal/graph"
	"strings"
	"testing"
)

func TestCompletionPerceptTable(t *testing.T) {
	for _, tc := range []struct {
		name              string
		partial, boundary bool
		down              int
	}{
		{"depth-zero", false, false, 0}, {"depth-boundary", false, true, 1}, {"node-cap", true, false, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			n := makeNode("A", "file:///w/a.go", 0, 0)
			g := graph.Result{Nodes: []graph.Node{n}, Targets: []string{n.ID}, Summary: graph.Summary{NodeCount: 1, Complete: !tc.partial}, Diagnostics: []graph.Diagnostic{{Message: "MULTI_TARGET_ACQUISITION_PARTIAL: consult coordinator accounting"}, {Message: "HARMLESS_PROVIDER_DETAIL_4634"}}}
			d := acquisition.DirectionCompletion{Status: acquisition.CompletionComplete}
			if tc.down == 0 {
				d.Status = acquisition.CompletionNotRequested
			}
			if tc.boundary {
				d.Boundaries = []acquisition.CompletionBoundary{{Cause: "DEPTH_BOUNDARY", NodeID: n.ID, Depth: 1}}
			}
			status := acquisition.CompletionComplete
			if tc.partial {
				status = acquisition.CompletionPartial
				d.Status = status
				d.Blockers = []acquisition.CompletionBlocker{{Code: "MAX_NODES"}}
				d.Observations = []acquisition.CompletionObservation{{Candidates: &acquisition.CallCandidates{Observed: 31, Admitted: 15, OmittedMaxNodes: 16}}}
			}
			report := &acquisition.RequestCompletion{Policy: acquisition.RequestScopeV1, Status: status, Targets: []acquisition.TargetCompletion{{TargetID: "root", Resolution: acquisition.CompletionComplete, Outgoing: d, Incoming: acquisition.DirectionCompletion{Status: acquisition.CompletionNotRequested}}}}
			opts := TraceV5Options{requestCompletion: report, requestedDepths: map[string][2]int{"root": {tc.down, 0}}}
			got, e := renderTraceGraph(g, g.Targets, graph.Unknown, "UNVERIFIED", "fixture", opts)
			if e != nil {
				t.Fatal(e)
			}
			if strings.Contains(got, "MULTI_TARGET_ACQUISITION_PARTIAL") || strings.Contains(got, "HARMLESS_PROVIDER_DETAIL_4634") {
				t.Fatal("legacy diagnostic or provider detail leaked")
			}
			if !strings.Contains(got, "analyzed_version: UNVERIFIED") {
				t.Fatal("version qualification hidden")
			}
			if !strings.Contains(got, "incoming depth0 (not requested; not a no-calls observation)") {
				t.Fatal("zero depth scope missing")
			}
			historical, e := renderTraceGraph(g, g.Targets, graph.Unknown, "VERIFIED", "fixture", TraceV5Options{censusEvidence: true})
			if e != nil {
				t.Fatal(e)
			}
			if !strings.Contains(historical, string(acquisition.CensusEvidenceV1)) || !strings.Contains(historical, "MULTI_TARGET_ACQUISITION_PARTIAL") || !strings.Contains(historical, "analyzed_version: VERIFIED") {
				t.Fatal("census evidence meaning or supplied qualification rewritten")
			}
			if tc.partial {
				if !strings.Contains(got, "Incomplete work: MAX_NODES") || !strings.Contains(got, "omitted_MAX_NODES=16") {
					t.Fatal("known incomplete work hidden")
				}
			} else if !strings.Contains(got, "COMPLETE within requested scope") {
				t.Fatal("unqualified headline")
			}
			if tc.boundary && !strings.Contains(got, "Boundary: depth1 node not expanded") {
				t.Fatal("intentional boundary conflated")
			}
		})
	}
}
