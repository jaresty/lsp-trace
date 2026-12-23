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
	for _, target := range opened.Views.Targets {
		for _, direction := range []acquisition.DirectionResult{target.Outgoing, target.Incoming} {
			for _, expansion := range direction.Expansions {
				for _, method := range expansion.Methods {
					if out[expansion.NodeID] == nil {
						out[expansion.NodeID] = map[string]string{}
					}
					label := "UNAVAILABLE (retained status: " + string(method.Status) + ")"
					switch method.Status {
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
	return out
}
