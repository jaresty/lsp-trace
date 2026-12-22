package censusacquisition

import (
	"context"
	"encoding/json"
	ac "lsp-trace/internal/acquisition"
	"lsp-trace/internal/graph"
	sg "lsp-trace/internal/structuralgrouping"
	wa "lsp-trace/internal/workspaceacquisition"
	"sort"
)

// GroupingFacts are pure projection inputs, not native custody or invocation
// authority. Each adapter must validate its own evidence before constructing them.
type GroupingPayload struct{ Params, Result []byte }
type GroupingExecution struct {
	ID      string
	Query   wa.QueryIdentity
	Outcome string
	Payload *GroupingPayload
	Order   int64 // observed request order, not an invented transport identity
}
type GroupingUse struct {
	ExecutionID, NodeID string
	Dependencies        []ac.OperationDependency
}
type GroupingProjection struct {
	Request     ac.Request
	Targets     []ac.TargetResult
	Graph       graph.Result
	Definitions []graph.DefinitionOccurrence
	References  []ac.ReferenceOccurrence
}
type GroupingFacts struct {
	Namespace  wa.Namespace
	Sources    map[string]wa.SourceIdentity
	Executions []GroupingExecution
	Uses       []GroupingUse
	Results    []GroupingProjection
}

func nativeGroupingFacts(c MixedCollection) (GroupingFacts, error) {
	f := GroupingFacts{Namespace: c.Namespace, Sources: map[string]wa.SourceIdentity{}}
	for _, s := range c.AllSources() {
		f.Sources[s.Supply.URI] = sourceID(s)
	}
	for _, e := range c.Executions {
		x := GroupingExecution{ID: e.ID, Query: e.Query, Outcome: e.Result.Outcome}
		if e.Pair != nil {
			x.Payload = &GroupingPayload{e.Pair.Params, e.Pair.Result}
			x.Order = int64(e.Pair.Key.ID)
		}
		f.Executions = append(f.Executions, x)
	}
	for _, u := range c.NativeUses {
		f.Uses = append(f.Uses, GroupingUse{u.Binding.ExecutionID, u.Scheduled.NodeID, u.Scheduled.Dependencies})
	}
	for _, r := range c.Results {
		var p mixedProjection
		if err := json.Unmarshal(r.Projection, &p); err != nil {
			return f, err
		}
		f.Results = append(f.Results, GroupingProjection{p.Request, p.Targets, p.Graph, p.Definitions, p.References})
	}
	return f, nil
}

func sharedFacts(f GroupingFacts) sg.GroupingFacts {
	out := sg.GroupingFacts{Namespace: f.Namespace, Results: make([]sg.GroupingProjection, 0, len(f.Results))}
	bindings := map[string]string{}
	for uri, s := range f.Sources {
		bindings[uri] = uri
		out.Sources = append(out.Sources, sg.SourceObservation{ID: uri, Namespace: f.Namespace, Identity: s, Encoding: f.Namespace.PositionEncoding})
	}
	sort.Slice(out.Sources, func(i, j int) bool { return out.Sources[i].ID < out.Sources[j].ID })
	for _, e := range f.Executions {
		x := sg.GroupingExecution{ID: e.ID, Query: e.Query, Outcome: e.Outcome, Order: e.Order, SourceID: e.Query.Source.URI, Sources: bindings}
		if e.Payload != nil {
			x.Payload = &sg.GroupingPayload{Params: e.Payload.Params, Result: e.Payload.Result}
		}
		out.Executions = append(out.Executions, x)
	}
	for _, u := range f.Uses {
		out.Uses = append(out.Uses, sg.GroupingUse{ExecutionID: u.ExecutionID, NodeID: u.NodeID, Dependencies: u.Dependencies})
	}
	for _, p := range f.Results {
		out.Results = append(out.Results, sg.GroupingProjection{Request: p.Request, Targets: p.Targets, Graph: p.Graph, Definitions: p.Definitions, References: p.References})
	}
	return out
}
func ProjectGroupingFactsV2(ctx context.Context, f GroupingFacts) (MixedGroupingInput, error) {
	return sg.ProjectGroupingFactsV2(ctx, sharedFacts(f))
}
func projectGroupingFacts(ctx context.Context, f GroupingFacts, occ MixedOccurrenceInput, out MixedGroupingInput) (MixedGroupingInput, error) {
	return sg.ProjectFacts(ctx, sharedFacts(f), occ, out)
}
