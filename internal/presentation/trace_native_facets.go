package presentation

import (
	"lsp-trace/internal/acquisition"
	"lsp-trace/internal/graphprovenance"
)

// nativeTraceFacets consumes admitted replay method outcomes, never edge counts.
// A known operation without a derived facet is conservatively unavailable, not
// unobserved. Conflicting target-local outcomes cannot become successful empty.
func nativeTraceFacets(opened graphprovenance.NativeOpened) map[string]map[string]string {
	out := map[string]map[string]string{}
	callsEvidence := map[string]acquisition.ExpansionStatus{}
	if report := opened.Views.RequestCompletion; report != nil {
		for _, target := range report.Targets {
			for _, direction := range []acquisition.DirectionCompletion{target.Outgoing, target.Incoming} {
				for _, observation := range direction.Observations {
					// A canceled cache use must not replace the original observation.
					if !observation.Reused {
						callsEvidence[observation.RequestID] = observation.CallsEvidence
					}
				}
			}
		}
	}
	for _, target := range opened.Views.Targets {
		for _, direction := range []acquisition.DirectionResult{target.Outgoing, target.Incoming} {
			for _, expansion := range direction.Expansions {
				for _, method := range expansion.Methods {
					if out[expansion.NodeID] == nil {
						out[expansion.NodeID] = map[string]string{}
					}
					status := method.Status
					if evidence, ok := callsEvidence[method.RequestID]; ok {
						status = evidence
					}
					label := "UNAVAILABLE (retained status: " + string(status) + ")"
					switch status {
					case acquisition.SuccessEmpty:
						label = "OBSERVED_EMPTY"
					case acquisition.SuccessNonempty:
						label = "OBSERVED_NONEMPTY"
					case acquisition.Partial:
						label = "PARTIAL"
					}
					prior := out[expansion.NodeID][method.Method]
					if prior != "" && prior != label {
						label = "PARTIAL"
					}
					out[expansion.NodeID][method.Method] = label
				}
			}
		}
	}
	for _, record := range opened.Record.Operations {
		op := record.Observation
		switch op.Method {
		case "callHierarchy/incomingCalls", "callHierarchy/outgoingCalls", "textDocument/definition", "textDocument/references":
		default:
			continue
		}
		if out[op.NodeID] == nil {
			out[op.NodeID] = map[string]string{}
		}
		if out[op.NodeID][op.Method] == "" {
			out[op.NodeID][op.Method] = "UNAVAILABLE (facet status unavailable)"
		}
	}
	// A node may serve several targets. A zero-depth declaration must not erase
	// an observation or another target's positive-depth obligation.
	if opened.Views.RequestCompletion != nil {
		requested := map[string]bool{}
		for _, t := range opened.Views.Targets {
			if t.Resolution.Identity == nil {
				continue
			}
			id := t.Resolution.Identity.ID
			if t.Requested.DownDepth > 0 {
				requested[id+":out"] = true
			}
			if t.Requested.UpDepth > 0 {
				requested[id+":in"] = true
			}
		}
		for _, t := range opened.Views.Targets {
			if t.Resolution.Identity == nil {
				continue
			}
			id := t.Resolution.Identity.ID
			if out[id] == nil {
				out[id] = map[string]string{}
			}
			for _, d := range []struct {
				key     string
				depth   int
				methods []string
			}{
				{"out", t.Requested.DownDepth, []string{"callHierarchy/outgoingCalls", "textDocument/definition"}},
				{"in", t.Requested.UpDepth, []string{"callHierarchy/incomingCalls", "textDocument/references"}},
			} {
				if d.depth != 0 || requested[id+":"+d.key] {
					continue
				}
				for _, method := range d.methods {
					if out[id][method] == "" {
						out[id][method] = "NOT_REQUESTED"
					}
				}
			}
		}
	}
	return out
}
