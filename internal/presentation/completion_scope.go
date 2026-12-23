package presentation

import (
	"fmt"
	"lsp-trace/internal/graph"
	"strings"
)

func traceNodeLabel(nodes map[string]graph.Node, id, workspace string) string {
	if n, ok := nodes[id]; ok {
		return fmt.Sprintf("%s(%s@%s)", id, n.Name, formatNodeLocation(workspace, n))
	}
	if id == "" {
		return "NOT_RECORDED"
	}
	return id
}

func formatReferenceCoordinates(out *strings.Builder, ref NativeReference, target string, nodes map[string]graph.Node, workspace string) {
	status := string(ref.BindingResolution)
	if status == "" {
		status = "NOT_OBSERVED"
	}
	fmt.Fprintf(out, " ordinal=%d target=%s node=%s location=%s:%s binding_resolution=%s binding_requests=%s", ref.Ordinal, target, traceNodeLabel(nodes, ref.TargetNodeID, workspace), displayURI(ref.SourceURI, workspace), formatRange(ref.SourceRange), status, strings.Join(ref.BindingRequests, ","))
	if ref.BoundSourceNodeID != "" {
		fmt.Fprintf(out, " bound_source=%s", traceNodeLabel(nodes, ref.BoundSourceNodeID, workspace))
	}
}

func formatReferenceSummary(out *strings.Builder, nodeID, observation string, opts TraceV5Options, nodes map[string]graph.Node, workspace string) {
	var refs []NativeReference
	bound := 0
	for _, ref := range opts.references {
		if ref.TargetNodeID != nodeID {
			continue
		}
		refs = append(refs, ref)
		if ref.BoundSourceNodeID != "" {
			bound++
		}
	}
	fmt.Fprintf(out, "  reference locations: %s; retained occurrences=%d\n", observation, len(refs))
	if len(refs) > 0 {
		fmt.Fprintf(out, "  source-symbol bindings: bound=%d unresolved=%d (location observation does not imply a symbol binding)\n", bound, len(refs)-bound)
	} else if observation == "OBSERVED_EMPTY" {
		fmt.Fprintln(out, "  source-symbol bindings: no observed locations to bind (not proof of no references outside requested scope)")
	} else {
		fmt.Fprintln(out, "  source-symbol bindings: no retained locations to assess; not an observed-empty claim")
	}
	for _, ref := range refs {
		fmt.Fprintf(out, "    observed reference request=%s", ref.RequestID)
		formatReferenceCoordinates(out, ref, opts.referenceTargets[ref.RequestID], nodes, workspace)
		if ref.GapClass != "" {
			fmt.Fprintf(out, " gap_class=%s", ref.GapClass)
		}
		fmt.Fprintln(out)
	}
}

func depthQualification(depth int) string {
	if depth == 0 {
		return " (not requested; not a no-calls observation)"
	}
	return " (requested scope)"
}
