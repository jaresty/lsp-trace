package structuralgrouping

import (
	context "context"
	json "encoding/json"
	errors "errors"
	fmt "fmt"
	ac "lsp-trace/internal/acquisition"
	syntax "lsp-trace/internal/adr0011methodsyntax"
	graph "lsp-trace/internal/graph"
	lsp "lsp-trace/internal/lsp"
	wa "lsp-trace/internal/workspaceacquisition"
	sort "sort"
)

// GroupingFacts are pure projection inputs, not native custody or invocation
// authority. Each adapter must validate its own evidence before constructing them.
type GroupingPayload struct{ Params, Result []byte }

type GroupingExecution struct {
	ReturnedSources map[string]string // Operation-completion bindings; never prior query supplies.
	ID              string
	Query           wa.QueryIdentity
	Outcome         string
	Payload         *GroupingPayload
	Order           int64 // observed request order, not an invented transport identity
	SourceID        string
	Sources         map[string]string // URI to actual supply witness available to this execution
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
	Sources    []SourceObservation
	Executions []GroupingExecution
	Uses       []GroupingUse
	Results    []GroupingProjection
}

// ProjectGroupingFactsV2 applies exactly the native V2 occurrence and endpoint
// policy, without asserting that the caller's evidence is a native seal.
func ProjectGroupingFactsV2(ctx context.Context, facts GroupingFacts) (MixedGroupingInput, error) {
	occ, err := Occurrences(ctx, facts.Executions)
	if err != nil {
		return MixedGroupingInput{}, err
	}
	out := MixedGroupingInput{Version: InputVersion, EndpointPolicy: MixedEndpointPolicy, WeightPolicy: MixedWeightPolicyV2, PolicyStatus: "CANDIDATE_UNQUALIFIED", Completeness: "UNKNOWN", Absence: "PROHIBITED", SourceCeiling: "ANALYZED_VERSION_UNVERIFIED"}
	return ProjectFacts(ctx, facts, occ, out)
}

func ProjectFacts(ctx context.Context, c GroupingFacts, occ MixedOccurrenceInput, out MixedGroupingInput) (MixedGroupingInput, error) {
	version := out.Version
	out.Namespace, out.Occurrences = c.Namespace, occ
	sources := map[string]SourceObservation{}
	for _, s := range c.Sources {
		if _, ok := sources[s.ID]; ok {
			return out, errors.New("duplicate source observation")
		}
		sources[s.ID] = s
	}
	nodes := map[string]*MixedGroupingNode{}
	native := map[string]graph.Node{}
	returned := map[string]map[string]string{}
	executions := map[string]GroupingExecution{}
	for _, e := range c.Executions {
		if _, ok := executions[e.ID]; ok {
			return out, errors.New("duplicate execution")
		}
		executions[e.ID] = e
		if out.Version == InputVersion {
			out.Executions = append(out.Executions, ExecutionWitness{ReturnedSources: e.ReturnedSources, ID: e.ID, SourceID: e.SourceID, Order: e.Order, Sources: e.Sources})
		}
	}
	if out.Version == InputVersion {
		out.SourceObservations = append([]SourceObservation(nil), c.Sources...)
	}
	excludedSources := map[[2]string]bool{}
	sourceFor := func(execution, uri string, returned bool) (wa.SourceIdentity, bool) {
		e := executions[execution]
		sourceID := e.Sources[uri]
		if returned {
			if id, present := e.ReturnedSources[uri]; present {
				sourceID = id
			}
		}
		s, ok := sources[sourceID]
		if ok && s.Complete() && s.Identity.URI == uri && s.Namespace == c.Namespace && s.Encoding == c.Namespace.PositionEncoding {
			return s.Identity, true
		}
		key := [2]string{execution, uri}
		if out.Version == InputVersion && !excludedSources[key] {
			excludedSources[key] = true
			x := SourceExclusion{ExecutionID: execution, URI: uri, Reason: "SUPPLY_BINDING_UNAVAILABLE"}
			identities := map[wa.SourceIdentity]bool{}
			for _, candidate := range c.Sources {
				if candidate.Identity.URI == uri {
					x.CandidateSourceIDs = append(x.CandidateSourceIDs, candidate.ID)
					identities[candidate.Identity] = true
				}
			}
			sort.Strings(x.CandidateSourceIDs)
			switch {
			case ok && !s.Complete():
				x.Reason = "SOURCE_IDENTITY_INCOMPLETE"
			case ok && s.Namespace != c.Namespace:
				x.Reason = "SOURCE_NAMESPACE_MISMATCH"
			case ok && s.Encoding != c.Namespace.PositionEncoding:
				x.Reason = "SOURCE_ENCODING_MISMATCH"
			case len(identities) > 1:
				x.Reason = "SOURCE_REVISION_BINDING_AMBIGUOUS"
			}
			out.SourceExclusions = append(out.SourceExclusions, x)
		}
		return wa.SourceIdentity{}, false
	}
	// These are exact alias witnesses: different transport data may share a node,
	// but detail, ranges, namespace or supplied-source identity never disappear.
	add := func(n graph.Node, execution, role string, ordinal int) (string, error) {
		src, ok := sourceFor(execution, n.URI, role == "RETURNED")
		if !ok {
			return "", nil
		}
		if err := graph.ValidateItem(n.Item); err != nil {
			return "", err
		}
		id := mixedHash("retained-workspace-endpoint-v1", struct {
			Namespace wa.Namespace
			Source    wa.SourceIdentity
			Node      graph.Node
		}{c.Namespace, src, n})
		if prior, ok := native[id]; ok && !graph.SameNodeIdentity(prior, n) {
			return "", errors.New("endpoint identity collision")
		}
		native[id] = n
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
	endpoint := func(n graph.Node, execution string, returned bool) string {
		// Opaque provider data is retained by native evidence, not node identity.
		n.Data = nil
		src, ok := sourceFor(execution, n.URI, returned)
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
			if _, err := add(NativeNode(q.Item), e.ID, "QUERY", -1); err != nil {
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
		returned[e.ID] = map[string]string{}
		for ordinal, item := range items {
			n := NativeNode(item)
			id, err := add(n, e.ID, "RETURNED", ordinal)
			if err != nil {
				return out, err
			}
			if id != "" {
				returned[e.ID][n.ID] = id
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
				for _, id := range t.Resolution.RequestIDs {
					if ep := returned[id][n.ID]; ep != "" {
						rootNodes[ref] = ep
					}
				}
			}
		}
		for _, d := range p.Definitions {
			key := MixedOccurrenceKey{d.RequestID, "textDocument/definition", "", d.Ordinal, -1}
			a, aok := local[d.SourceNodeID]
			b, bok := local[d.TargetNodeID]
			if aok && bok {
				candidates[key] = append(candidates[key], bound{a.ID, b.ID, d.BindingRequests})
			}
		}
		for _, r := range p.References {
			key := MixedOccurrenceKey{r.RequestID, "textDocument/references", "", r.Ordinal, -1}
			a, aok := local[r.BoundSourceNodeID]
			b, bok := local[r.TargetNodeID]
			if aok && bok {
				candidates[key] = append(candidates[key], bound{a.ID, b.ID, r.BindingRequests})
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

		var n graph.Node
		id := ""
		for ep, node := range nodes {
			if node.Node.ID == u.NodeID && endpoint(node.Node, e.ID, false) == ep {
				n = node.Node
				id = ep
				break
			}
		}
		if id == "" {
			continue
		}
		var q lsp.TextDocumentPositionParams
		if json.Unmarshal(e.Query.Params, &q) != nil || q.TextDocument.URI != n.URI || graph.Position(q.Position) != n.SelectionRange.Start {
			continue
		}
		sourceJoined, priorEndpoint := false, false
		for _, dep := range u.Dependencies {
			prior := executions[dep.ExecutionID]
			if dep.Method == "source/prepareDocument" && dep.Ordinal == -1 && prior.SourceID == e.SourceID && prior.Outcome == "SUCCESS" {
				sourceJoined = true
			}
		}
		for _, prior := range c.Executions {
			if prior.Query.Method == "textDocument/prepareCallHierarchy" && prior.Payload != nil && e.Payload != nil && prior.Order < e.Order && returned[prior.ID][n.ID] == id {
				priorEndpoint = true
			}
		}
		if !sourceJoined || !priorEndpoint {
			continue
		}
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
			from, to := NativeNode(q.Item), NativeNode(v.To)
			if o.Key.Direction == ac.IncomingDirection {
				from, to = NativeNode(v.From), NativeNode(q.Item)
			}
			// Strict opening already checks every native dependency. Require both source
			// supplies here as well; a source-less external endpoint is not merged.
			if _, ok := sourceFor(e.ID, q.Item.URI, false); ok {
				incoming := o.Key.Direction == ac.IncomingDirection
				d.From, d.To = endpoint(from, e.ID, incoming), endpoint(to, e.ID, !incoming)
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
				queried, other := v.from, v.to
				if o.Unit == "REFERENCE" {
					queried, other = v.to, v.from
				}
				if qid == "" || nodes[qid] == nil || nodes[qid].Node.ID != queried {
					continue
				}
				for _, binding := range v.bindings {
					otherID := returned[binding][other]
					n := nodes[otherID]
					if n == nil || n.Node.URI != loc.URI || n.Node.SelectionRange != (graph.Range{Start: graph.Position(loc.Range.Start), End: graph.Position(loc.Range.End)}) {
						continue
					}
					from, to := qid, otherID
					if o.Unit == "REFERENCE" {
						from, to = otherID, qid
					}
					if d.From != "" && (d.From != from || d.To != to) {
						conflict = true
					}
					d.From, d.To = from, to
					d.BindingExecutions = append(d.BindingExecutions, binding)
				}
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
			if version != MixedGroupingInputVersion && o.Unit != "CALL_SITE" && d.From == d.To {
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
	sort.Slice(out.SourceExclusions, func(i, j int) bool {
		a, b := out.SourceExclusions[i], out.SourceExclusions[j]
		if a.ExecutionID != b.ExecutionID {
			return a.ExecutionID < b.ExecutionID
		}
		return a.URI < b.URI
	})
	return out, ctx.Err()
}
