package censusacquisition

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	ac "lsp-trace/internal/acquisition"
	syntax "lsp-trace/internal/adr0011methodsyntax"
	"lsp-trace/internal/graph"
	"lsp-trace/internal/lsp"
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

// ProjectGroupingFactsV2 applies exactly the native V2 occurrence and endpoint
// policy, without asserting that the caller's evidence is a native seal.
func ProjectGroupingFactsV2(ctx context.Context, facts GroupingFacts) (MixedGroupingInput, error) {
	occ, err := groupingOccurrences(ctx, facts.Executions)
	if err != nil {
		return MixedGroupingInput{}, err
	}
	out := MixedGroupingInput{Version: MixedGroupingInputVersionV2, EndpointPolicy: MixedEndpointPolicy, WeightPolicy: MixedWeightPolicyV2, PolicyStatus: "CANDIDATE_UNQUALIFIED", Completeness: "UNKNOWN", Absence: "PROHIBITED", SourceCeiling: "ANALYZED_VERSION_UNVERIFIED"}
	return projectGroupingFacts(ctx, facts, occ, out)
}
func projectGroupingFacts(ctx context.Context, c GroupingFacts, occ MixedOccurrenceInput, out MixedGroupingInput) (MixedGroupingInput, error) {
	version := out.Version
	out.Namespace, out.Occurrences = c.Namespace, occ
	sources := c.Sources
	nodes := map[string]*MixedGroupingNode{}
	native := map[string]graph.Node{}
	returned := map[string]map[string]bool{}
	executions := map[string]GroupingExecution{}
	// These are exact alias witnesses: different transport data may share a node,
	// but detail, ranges, namespace or supplied-source identity never disappear.
	add := func(n graph.Node, execution, role string, ordinal int) (string, error) {
		src, ok := sources[n.URI]
		if !ok {
			return "", nil
		}
		if err := graph.ValidateItem(n.Item); err != nil {
			return "", err
		}
		if prior, ok := native[n.ID]; ok && !graph.SameNodeIdentity(prior, n) {
			return "", errors.New("native identity collision")
		}
		native[n.ID] = n
		id := mixedHash("retained-workspace-endpoint-v1", struct {
			Namespace wa.Namespace
			Source    wa.SourceIdentity
			Node      graph.Node
		}{c.Namespace, src, n})
		v := nodes[id]
		if v == nil {
			v = &MixedGroupingNode{ID: id, Node: n, Source: src}
			nodes[id] = v
		}
		w := MixedEndpointWitness{execution, role, ordinal}
		found := false
		for _, old := range v.Witnesses {
			if old == w {
				found = true
			}
		}
		if !found {
			v.Witnesses = append(v.Witnesses, w)
		}
		return id, nil
	}
	endpoint := func(n graph.Node) string {
		// Opaque provider data is retained by native evidence, not node identity.
		n.Data = nil
		src, ok := sources[n.URI]
		if !ok {
			return ""
		}
		return mixedHash("retained-workspace-endpoint-v1", struct {
			Namespace wa.Namespace
			Source    wa.SourceIdentity
			Node      graph.Node
		}{c.Namespace, src, n})
	}
	for _, e := range c.Executions {
		if err := ctx.Err(); err != nil {
			return out, err
		}
		executions[e.ID] = e
		if e.Outcome != "SUCCESS" || e.Payload == nil {
			continue
		}
		var items []lsp.CallHierarchyItem
		switch e.Query.Method {
		case "textDocument/prepareCallHierarchy":
			if err := json.Unmarshal(e.Payload.Result, &items); err != nil {
				return out, err
			}
		case "callHierarchy/outgoingCalls", "callHierarchy/incomingCalls":
			var q struct {
				Item lsp.CallHierarchyItem `json:"item"`
			}
			if err := json.Unmarshal(e.Payload.Params, &q); err != nil {
				return out, err
			}
			if _, err := add(mixedNativeNode(q.Item), e.ID, "QUERY", -1); err != nil {
				return out, err
			}
			var entries []struct {
				From lsp.CallHierarchyItem `json:"from"`
				To   lsp.CallHierarchyItem `json:"to"`
			}
			if err := json.Unmarshal(e.Payload.Result, &entries); err != nil {
				return out, err
			}
			for _, v := range entries {
				if e.Query.Method == "callHierarchy/incomingCalls" {
					items = append(items, v.From)
				} else {
					items = append(items, v.To)
				}
			}
		}
		returned[e.ID] = map[string]bool{}
		for ordinal, item := range items {
			n := mixedNativeNode(item)
			id, err := add(n, e.ID, "RETURNED", ordinal)
			if err != nil {
				return out, err
			}
			if id != "" {
				returned[e.ID][n.ID] = true
			}
		}
	}
	// Replayed projections supply D/R resolution decisions, never CALL weights.
	// Each D/R decision must additionally join its raw ordinal, query source and
	// independently returned exact endpoint. Repeated batches must agree.
	type bound struct {
		from, to string
		bindings []string
	}
	candidates := map[MixedOccurrenceKey][]bound{}
	rootNodes := map[MixedRootRef]string{}
	for _, r := range c.Results {
		p := r
		local := map[string]graph.Node{}
		for _, n := range p.Graph.Nodes {
			local[n.ID] = n
		}
		for _, t := range p.Targets {
			ref := MixedRootRef{r.Request.Context.ID, t.Requested.ID}
			if t.Resolution.Identity != nil {
				n := *t.Resolution.Identity
				if actual, ok := native[n.ID]; ok && graph.SameNodeIdentity(actual, n) {
					rootNodes[ref] = endpoint(actual)
				}
			}
		}
		for _, d := range p.Definitions {
			key := MixedOccurrenceKey{d.RequestID, "textDocument/definition", "", d.Ordinal, -1}
			a, aok := local[d.SourceNodeID]
			b, bok := local[d.TargetNodeID]
			if aok && bok {
				candidates[key] = append(candidates[key], bound{endpoint(a), endpoint(b), d.BindingRequests})
			}
		}
		for _, r := range p.References {
			key := MixedOccurrenceKey{r.RequestID, "textDocument/references", "", r.Ordinal, -1}
			a, aok := local[r.BoundSourceNodeID]
			b, bok := local[r.TargetNodeID]
			if aok && bok {
				candidates[key] = append(candidates[key], bound{endpoint(a), endpoint(b), r.BindingRequests})
			}
		}
	}
	queryNodes := map[string]string{}
	queryConflict := map[string]bool{}
	for _, u := range c.Uses {
		e := executions[u.ExecutionID]
		if e.Query.Method != "textDocument/definition" && e.Query.Method != "textDocument/references" {
			continue
		}
		n, ok := native[u.NodeID]
		if !ok {
			continue
		}
		var q lsp.TextDocumentPositionParams
		if json.Unmarshal(e.Query.Params, &q) != nil || q.TextDocument.URI != n.URI || graph.Position(q.Position) != n.SelectionRange.Start || e.Query.Source != sources[n.URI] {
			continue
		}
		sourceJoined, priorEndpoint := false, false
		for _, dep := range u.Dependencies {
			prior := executions[dep.ExecutionID]
			if dep.Method == "source/prepareDocument" && dep.Ordinal == -1 && prior.Query.Source == e.Query.Source && prior.Outcome == "SUCCESS" {
				sourceJoined = true
			}
		}
		for _, prior := range c.Executions {
			if prior.Query.Method == "textDocument/prepareCallHierarchy" && prior.Query.Source == e.Query.Source && prior.Payload != nil && e.Payload != nil && prior.Order < e.Order && returned[prior.ID][n.ID] {
				priorEndpoint = true
			}
		}
		if !sourceJoined || !priorEndpoint {
			continue
		}
		id := endpoint(n)
		if prior := queryNodes[e.ID]; prior != "" && prior != id {
			queryConflict[e.ID] = true
		}
		queryNodes[e.ID] = id
	}
	entries := map[MixedOccurrenceKey]MixedOccurrence{}
	for _, o := range occ.Occurrences {
		if o.Key.SiteOrdinal == -1 {
			entries[o.Key] = o
		}
	}
	for _, o := range occ.Occurrences {
		if err := ctx.Err(); err != nil {
			return out, err
		}
		d := MixedGroupingDisposition{Key: o.Key, Disposition: "ENDPOINT_UNRESOLVED", WeightDenominator: 1}
		e := executions[o.Key.ExecutionID]
		if o.Unit == "CALL_ENTRY" {
			d.Kind = "CALLS"
			d.Disposition = "ENTRY_EVIDENCE_NOT_WEIGHT"
			out.Dispositions = append(out.Dispositions, d)
			continue
		}
		if o.Unit == "CALL_SITE" {
			d.Kind = "CALLS"
			k := o.Key
			k.SiteOrdinal = -1
			var v struct {
				From lsp.CallHierarchyItem `json:"from"`
				To   lsp.CallHierarchyItem `json:"to"`
			}
			var q struct {
				Item lsp.CallHierarchyItem `json:"item"`
			}
			if json.Unmarshal(entries[k].Raw, &v) != nil || json.Unmarshal(e.Query.Params, &q) != nil {
				return out, errors.New("CALL native endpoint decode")
			}
			from, to := mixedNativeNode(q.Item), mixedNativeNode(v.To)
			if o.Key.Direction == ac.IncomingDirection {
				from, to = mixedNativeNode(v.From), mixedNativeNode(q.Item)
			}
			// Strict opening already checks every native dependency. Require both source
			// supplies here as well; a source-less external endpoint is not merged.
			if e.Query.Source == sources[q.Item.URI] {
				d.From, d.To = endpoint(from), endpoint(to)
			}
		} else {
			d.Kind = "RESOLVES_TO_DEFINITION"
			if o.Unit == "REFERENCE" {
				d.Kind = "REFERENCES_SYMBOL"
			}
			parsed, err := syntax.ParseRaw(e.Query.Method, e.Payload.Result, len(e.Payload.Result)+1)
			if err != nil {
				return out, err
			}
			if o.Key.EntryOrdinal < 0 || o.Key.EntryOrdinal >= len(parsed.Items) {
				return out, errors.New("D/R ordinal")
			}
			loc := parsed.Items[o.Key.EntryOrdinal]
			qid := queryNodes[e.ID]
			conflict := queryConflict[e.ID]
			for _, v := range candidates[o.Key] {
				a, b := nodes[v.from], nodes[v.to]
				if a == nil || b == nil {
					continue
				}
				queried, other := v.from, b
				if o.Unit == "REFERENCE" {
					queried, other = v.to, a
				}
				if queried != qid || qid == "" || other.Node.URI != loc.URI || other.Node.SelectionRange != (graph.Range{Start: graph.Position(loc.Range.Start), End: graph.Position(loc.Range.End)}) {
					continue
				}
				independentlyBound := false
				for _, id := range v.bindings {
					if returned[id][other.Node.ID] {
						independentlyBound = true
					}
				}
				if !independentlyBound {
					continue
				}
				if d.From != "" && (d.From != v.from || d.To != v.to) {
					conflict = true
				}
				d.From, d.To = v.from, v.to
				d.BindingExecutions = append(d.BindingExecutions, v.bindings...)
			}
			if conflict {
				d.From, d.To = "", ""
				d.Disposition = "CONFLICTING_EXACT_BINDING"
			}
			sort.Strings(d.BindingExecutions)
			d.BindingExecutions = uniqueMixedStrings(d.BindingExecutions)
		}
		if d.From != "" && d.To != "" && nodes[d.From] != nil && nodes[d.To] != nil {
			d.Disposition = "INCLUDED_UNIT"
			d.WeightNumerator = 1
			// Exact endpoint hashes include namespace, supplied-source identity and
			// every node identity field. D/R reached here only after ordinal and
			// independent exact-selection binding. Recursive CALL sites stay units.
			if version == MixedGroupingInputVersionV2 && o.Unit != "CALL_SITE" && d.From == d.To {
				d.Disposition = MixedIdentityOnlyDisposition
				d.WeightNumerator = 0
			}
		} else {
			d.From, d.To = "", ""
		}
		out.Dispositions = append(out.Dispositions, d)
	}
	for _, r := range occ.Roots {
		id := rootNodes[r.Root]
		status := "SOURCE_OR_IDENTITY_UNRESOLVED"
		if nodes[id] != nil {
			status = "BOUND"
		}
		out.Roots = append(out.Roots, MixedGroupingRoot{r, id, status})
	}
	for _, n := range nodes {
		sort.Slice(n.Witnesses, func(i, j int) bool {
			a, b := n.Witnesses[i], n.Witnesses[j]
			if a.ExecutionID != b.ExecutionID {
				return a.ExecutionID < b.ExecutionID
			}
			if a.Role != b.Role {
				return a.Role < b.Role
			}
			return a.Ordinal < b.Ordinal
		})
		out.Nodes = append(out.Nodes, *n)
	}
	sort.Slice(out.Nodes, func(i, j int) bool { return out.Nodes[i].ID < out.Nodes[j].ID })
	if len(out.Roots) != len(occ.Roots) {
		return out, fmt.Errorf("root denominator mismatch")
	}
	return out, ctx.Err()
}
