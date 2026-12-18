package censusacquisition

// This projection is retained evidence, not a policy qualification or a live
// source owner. Native tokens, not Graph.Edges, own occurrence multiplicity.
import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"

	ac "lsp-trace/internal/acquisition"
	syntax "lsp-trace/internal/adr0011methodsyntax"
	"lsp-trace/internal/graph"
	"lsp-trace/internal/lsp"
	wa "lsp-trace/internal/workspaceacquisition"
)

const MixedGroupingInputVersion = "lsp-trace.retained-workspace-grouping-input.v1"
const MixedGroupingInputVersionV2 = "lsp-trace.retained-workspace-grouping-input.v2"
const MixedWeightPolicyV2 = "CANDIDATE_RAW_CALL_SITE_DR_NONIDENTITY_UNIT_V2"
const MixedIdentityOnlyDisposition = "IDENTITY_ONLY_EVIDENCE_NOT_WEIGHT"
const MixedEndpointPolicy = "EXACT_NODE_FIELDS_NAMESPACE_LANGUAGE_ENCODING_SUPPLIED_VERSION_BYTES_V1"
const MixedWeightPolicy = "CANDIDATE_RAW_CALL_SITE_DR_UNIT_V1"

type MixedEndpointWitness struct {
	ExecutionID, Role string
	Ordinal           int
}
type MixedGroupingNode struct {
	ID        string
	Node      graph.Node
	Source    wa.SourceIdentity
	Witnesses []MixedEndpointWitness
}
type MixedGroupingDisposition struct {
	Key                                MixedOccurrenceKey
	Kind, From, To, Disposition        string
	BindingExecutions                  []string
	WeightNumerator, WeightDenominator uint64
}
type MixedGroupingRoot struct {
	Projection          MixedRootProjection
	NodeID, Disposition string
}
type MixedGroupingInput struct {
	Version, SealDigest, EndpointPolicy, WeightPolicy, PolicyStatus string
	Authority                                                       int
	Accepted                                                        bool
	Completeness, Absence, SourceCeiling                            string
	Namespace                                                       wa.Namespace
	Nodes                                                           []MixedGroupingNode
	Roots                                                           []MixedGroupingRoot
	Occurrences                                                     MixedOccurrenceInput
	Dispositions                                                    []MixedGroupingDisposition
}

func mixedNativeNode(i lsp.CallHierarchyItem) graph.Node {
	return graph.NewNode(graph.Item{Name: i.Name, Kind: i.Kind, Detail: i.Detail, URI: i.URI, Range: graph.Range{Start: graph.Position(i.Range.Start), End: graph.Position(i.Range.End)}, SelectionRange: graph.Range{Start: graph.Position(i.SelectionRange.Start), End: graph.Position(i.SelectionRange.End)}})
}

// ProjectMixedGroupingInput validates the immutable seal before every projection.
// It never accepts detached caller-authored graph rows, opens a source file, or
// obtains a session capability. Missing independent bindings remain ledger gaps.
func ProjectMixedGroupingInput(ctx context.Context, seal MixedSeal) (MixedGroupingInput, error) {
	return ProjectMixedGroupingInputForVersion(ctx, seal, MixedGroupingInputVersion)
}

// ProjectMixedGroupingInputForVersion derives a new projection from the same
// immutable evidence. It never upgrades the seal's historical traversal policy.
func ProjectMixedGroupingInputForVersion(ctx context.Context, seal MixedSeal, version string) (MixedGroupingInput, error) {
	weight := MixedWeightPolicy
	switch version {
	case MixedGroupingInputVersion:
	case MixedGroupingInputVersionV2:
		weight = MixedWeightPolicyV2
	default:
		return MixedGroupingInput{}, errors.New("unknown mixed grouping input version")
	}
	out := MixedGroupingInput{Version: version, SealDigest: seal.Digest(), EndpointPolicy: MixedEndpointPolicy, WeightPolicy: weight, PolicyStatus: "CANDIDATE_UNQUALIFIED", Completeness: "UNKNOWN", Absence: "PROHIBITED", SourceCeiling: "ANALYZED_VERSION_UNVERIFIED"}
	occ, err := ConsumeMixedOccurrences(ctx, seal)
	if err != nil {
		return out, err
	}
	c, err := decodeMixed(seal.raw)
	if err != nil {
		return out, err
	}
	out.Namespace, out.Occurrences = c.Namespace, occ
	sources := map[string]wa.SourceIdentity{}
	for _, s := range c.AllSources() {
		sources[s.Supply.URI] = sourceID(s)
	}
	nodes := map[string]*MixedGroupingNode{}
	native := map[string]graph.Node{}
	returned := map[string]map[string]bool{}
	executions := map[string]MixedExecution{}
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
		if e.Result.Outcome != "SUCCESS" || e.Pair == nil {
			continue
		}
		var items []lsp.CallHierarchyItem
		switch e.Query.Method {
		case "textDocument/prepareCallHierarchy":
			if err := json.Unmarshal(e.Pair.Result, &items); err != nil {
				return out, err
			}
		case "callHierarchy/outgoingCalls", "callHierarchy/incomingCalls":
			var q struct {
				Item lsp.CallHierarchyItem `json:"item"`
			}
			if err := json.Unmarshal(e.Pair.Params, &q); err != nil {
				return out, err
			}
			if _, err := add(mixedNativeNode(q.Item), e.ID, "QUERY", -1); err != nil {
				return out, err
			}
			var entries []struct {
				From lsp.CallHierarchyItem `json:"from"`
				To   lsp.CallHierarchyItem `json:"to"`
			}
			if err := json.Unmarshal(e.Pair.Result, &entries); err != nil {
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
		var p mixedProjection
		if err := json.Unmarshal(r.Projection, &p); err != nil {
			return out, err
		}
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
	for _, u := range c.NativeUses {
		e := executions[u.Binding.ExecutionID]
		if e.Query.Method != "textDocument/definition" && e.Query.Method != "textDocument/references" {
			continue
		}
		n, ok := native[u.Scheduled.NodeID]
		if !ok {
			continue
		}
		var q lsp.TextDocumentPositionParams
		if json.Unmarshal(e.Query.Params, &q) != nil || q.TextDocument.URI != n.URI || graph.Position(q.Position) != n.SelectionRange.Start || e.Query.Source != sources[n.URI] {
			continue
		}
		sourceJoined, priorEndpoint := false, false
		for _, dep := range u.Scheduled.Dependencies {
			prior := executions[dep.ExecutionID]
			if dep.Method == "source/prepareDocument" && dep.Ordinal == -1 && prior.Query.Source == e.Query.Source && prior.Result.Outcome == "SUCCESS" {
				sourceJoined = true
			}
		}
		for _, prior := range c.Executions {
			if prior.Query.Method == "textDocument/prepareCallHierarchy" && prior.Query.Source == e.Query.Source && prior.Pair != nil && e.Pair != nil && prior.Pair.Key.ID < e.Pair.Key.ID && returned[prior.ID][n.ID] {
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
			parsed, err := syntax.ParseRaw(e.Query.Method, e.Pair.Result, len(e.Pair.Result)+1)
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
func uniqueMixedStrings(in []string) []string {
	out := in[:0]
	for _, s := range in {
		if len(out) == 0 || out[len(out)-1] != s {
			out = append(out, s)
		}
	}
	return out
}
