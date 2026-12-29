package refactoring

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"sort"
	"strings"

	"lsp-trace/census"
	ac "lsp-trace/internal/acquisition"
	"lsp-trace/internal/acquisition/provider"
	"lsp-trace/internal/graph"
	"lsp-trace/internal/lsp"
	"lsp-trace/internal/sourceobject"
	sg "lsp-trace/internal/structuralgrouping"
	"lsp-trace/structure"
)

// Analyze verifies native observations afresh before any inventory exists. Policy
// projection supplies exact source/endpoint witnesses, not a numerical partition.
// There is no scoring cache, workspace fallback, graph reversal or hidden Leiden run.
func Analyze(ctx context.Context, ref census.Reference, direction string, partition *structure.Result, deps census.Dependencies) (Report, error) {
	r := Report{Completeness: "UNKNOWN", Absence: "PROHIBITED", SourceCeiling: "ANALYZED_VERSION_UNVERIFIED", Version: Version, Direction: direction, Scope: "ALL_ELIGIBLE_PAIRS", Policy: Policy, Qualification: Qualification, Census: ref, Candidates: []Candidate{}, Pairs: []Pair{}, Families: []Family{}, Excluded: []Symbol{}, Limitations: []string{}}
	if ctx == nil || direction != "outgoing" && direction != "incoming" {
		return r, ErrInvalid
	}
	outcome, err := census.Outcome(ctx, ref, deps)
	if err != nil {
		return r, err
	}
	r.CensusStatus = outcome.Status
	r.Availability = "AVAILABLE"
	retained, e, err := census.Open(ctx, ref, deps)
	if err != nil {
		return r, err
	}
	r.PositionEncoding = e.Scope().Context.PositionEncoding
	r.GlobalDependencies, err = provider.GlobalReferenceObjects(retained)
	if err != nil {
		return r, err
	}
	if partition != nil {
		if partition.Census != ref {
			return r, ErrInvalid
		}
		if _, err = structure.Open(ctx, *partition, deps); err != nil {
			return r, err
		}
		r.Structure = partition
		r.Scope = "CROSS_COMMUNITY"
	}
	if e.Failure() != "" {
		r.Availability = "PARTIAL"
		r.Limitations = append(r.Limitations, "Partial locally validated census has no global source-policy admission; eligible sets and similarity are unassessed, not empty.")
		for _, n := range e.Projection().Graph.Nodes {
			r.Excluded = append(r.Excluded, Symbol{NativeID: n.ID, Name: n.Name, Kind: n.Kind, URI: n.URI, Range: n.Range, SelectionRange: n.SelectionRange})
		}
		return r, nil
	}
	input, err := e.GroupingInput(ctx)
	if err != nil {
		return r, err
	}
	view, err := e.View()
	if err != nil {
		return r, err
	}
	r.Candidates, r.Excluded, err = observe(ctx, direction, input, e.Projection(), view.Observations, retained)
	if err != nil {
		return r, err
	}
	if len(input.SourceExclusions) > 0 {
		r.Limitations = append(r.Limitations, fmt.Sprintf("%d source-policy exclusions remain outside the eligible endpoint universe; retained input witnesses qualify scope, not repository completeness", len(input.SourceExclusions)))
	}
	if outcome.Status != "ready" {
		r.Availability = "PARTIAL"
		r.Limitations = append(r.Limitations, "Terminal acquisition outcome is "+outcome.Status+"; diagnostic observations do not authorize similarity scores.")
		for i := range r.Candidates {
			r.Candidates[i].Limitations = append(r.Candidates[i].Limitations, "Terminal outcome prohibits scoring; native direction state is diagnostic only")
		}
	}
	if partition != nil {
		memberships := map[string]string{}
		native := map[string]string{}
		for _, c := range partition.Communities {
			for _, id := range c.Members {
				if _, exists := memberships[id]; exists {
					return r, fmt.Errorf("%w: duplicate structural membership", ErrInvalid)
				}
				memberships[id] = c.ID
			}
		}
		for i := range r.Candidates {
			c := &r.Candidates[i]
			community, ok := memberships[c.Symbol.ID]
			if !ok {
				return r, fmt.Errorf("%w: missing structural member", ErrInvalid)
			}
			if prior, ok := native[c.Symbol.NativeID]; ok && prior != c.Symbol.ID {
				return r, fmt.Errorf("%w: ambiguous native membership", ErrInvalid)
			}
			native[c.Symbol.NativeID] = c.Symbol.ID
			c.Community = community
		}
	}
	if err := ctx.Err(); err != nil {
		return r, err
	}
	err = compare(ctx, &r)
	return r, err
}

type observedSet struct {
	state       string
	neighbors   []Symbol
	binding     Binding
	limitations []string
}

func observe(ctx context.Context, direction string, input sg.MixedGroupingInput, ex ac.MixedExecutionResult, observations []provider.ReferenceObservationView, retained provider.RetainedRecord) ([]Candidate, []Symbol, error) {
	method := "callHierarchy/" + direction + "Calls"
	symbols := map[string]Symbol{}
	eligible := map[string]bool{}
	native := map[string][]string{}
	queries := map[string][]string{}
	returned := map[string]map[int]string{}
	sources := map[string]sourceobject.Identity{}
	for _, s := range retained.Sources {
		sources[s.URI] = s.Object
	}
	excluded := []Symbol{}
	for _, n := range input.Nodes {
		if _, ok := symbols[n.ID]; ok {
			return nil, nil, ErrInvalid
		}
		s := Symbol{ID: n.ID, NativeID: n.Node.ID, Name: n.Node.Name, Kind: n.Node.Kind, URI: n.Node.URI, Range: n.Node.Range, SelectionRange: n.Node.SelectionRange}
		if id, ok := sources[n.Source.URI]; ok && strings.TrimPrefix(id.Digest, "sha256:") == strings.TrimPrefix(n.Source.ContentSHA256, "sha256:") {
			copy := id
			s.Source = &copy
		}
		symbols[n.ID] = s
		native[n.Node.ID] = append(native[n.Node.ID], n.ID)
		eligible[n.ID] = s.Source != nil && (s.Kind == 6 || s.Kind == 12)
		if !eligible[n.ID] {
			excluded = append(excluded, s)
		}
		for _, w := range n.Witnesses {
			switch w.Role {
			case "QUERY":
				queries[w.ExecutionID] = appendUnique(queries[w.ExecutionID], n.ID)
			case "RETURNED":
				if returned[w.ExecutionID] == nil {
					returned[w.ExecutionID] = map[int]string{}
				}
				if prior, ok := returned[w.ExecutionID][w.Ordinal]; ok && prior != n.ID {
					return nil, nil, ErrInvalid
				}
				returned[w.ExecutionID][w.Ordinal] = n.ID
			}
		}
	}
	bindings := map[string]provider.RetainedObservation{}
	for _, b := range retained.Observations {
		if _, ok := bindings[b.ID]; ok {
			return nil, nil, ErrInvalid
		}
		bindings[b.ID] = b
	}
	operations := map[string][]ac.OperationEvent{}
	for _, op := range ex.Operations {
		if op.Scheduled.Method == method {
			operations[op.Result.Binding.ExecutionID] = append(operations[op.Result.Binding.ExecutionID], op)
		}
	}
	sets := map[string][]observedSet{}
	seen := map[string]bool{}
	for _, o := range observations {
		if seen[o.ID] {
			return nil, nil, fmt.Errorf("%w: duplicate observation", ErrInvalid)
		}
		seen[o.ID] = true
		if o.Method != method {
			continue
		}
		if err := ctx.Err(); err != nil {
			return nil, nil, err
		}
		var params struct {
			Item lsp.CallHierarchyItem `json:"item"`
		}
		if json.Unmarshal(o.Params, &params) != nil {
			return nil, nil, ErrInvalid
		}
		query := sg.NativeNode(params.Item)
		ids := queries[o.ID]
		exact := len(ids) == 1
		if !exact {
			ids = native[query.ID]
		}
		b, ok := bindings[o.ID]
		if !ok || b.Result == nil {
			return nil, nil, ErrInvalid
		}
		state := "OBSERVED_NONEMPTY"
		limitations := []string{}
		entries := []json.RawMessage{}
		resultPresent := len(o.Result) > 0 && !bytes.Equal(bytes.TrimSpace(o.Result), []byte("null"))
		if resultPresent && json.Unmarshal(o.Result, &entries) != nil {
			return nil, nil, ErrInvalid
		}
		if o.Error != "" || o.ErrorCode != nil || o.ContextStop != "" {
			state = "FAILED"
			if len(entries) > 0 {
				state = "PARTIAL"
			}
		} else if !resultPresent {
			state = "UNAVAILABLE"
		} else if len(entries) == 0 {
			state = "OBSERVED_EMPTY"
		}
		ops := operations[o.ID]
		uses := []string{}
		if len(ops) == 0 {
			state = "UNAVAILABLE"
			limitations = append(limitations, "No operation completion witness")
		}
		for _, op := range ops {
			uses = appendUnique(uses, op.Result.Binding.UseID)
			if op.Result.Binding.Disposition == ac.OperationRefused {
				state = "UNAVAILABLE"
			} else if op.Result.Outcome != "SUCCESS" {
				state = "FAILED"
				if len(entries) > 0 {
					state = "PARTIAL"
				}
			} else if !op.Result.CaptureComplete {
				state = "PARTIAL"
			}
		}
		for _, local := range ex.LocalUses {
			if local.Binding.ExecutionID == o.ID {
				uses = appendUnique(uses, local.Binding.UseID)
			}
		}
		sort.Strings(uses)
		neighbors := map[string]Symbol{}
		ordinals := []int{}
		for ordinal, raw := range entries {
			var entry struct{ From, To lsp.CallHierarchyItem }
			if json.Unmarshal(raw, &entry) != nil {
				return nil, nil, ErrInvalid
			}
			item := entry.To
			if direction == "incoming" {
				item = entry.From
			}
			id, ok := returned[o.ID][ordinal]
			n := sg.NativeNode(item)
			if !ok || !sameSymbol(symbols[id], n) || symbols[id].Source == nil {
				state = "PARTIAL"
				limitations = append(limitations, fmt.Sprintf("Returned entry %d lacks exact qualified source/endpoint binding", ordinal))
				continue
			}
			neighbors[id] = symbols[id]
			ordinals = append(ordinals, ordinal)
		}
		list := []Symbol{}
		for _, n := range neighbors {
			list = append(list, n)
		}
		sort.Slice(list, func(i, j int) bool { return list[i].ID < list[j].ID })
		for _, id := range ids {
			if !eligible[id] {
				continue
			}
			if !sameSymbol(symbols[id], query) {
				return nil, nil, ErrInvalid
			}
			localState := state
			localLimits := append([]string{}, limitations...)
			if !exact {
				if known(localState) {
					localState = "PARTIAL"
				}
				localLimits = append(localLimits, "Query lacks unique exact source/endpoint witness")
			}
			sets[id] = append(sets[id], observedSet{localState, list, Binding{ExecutionID: o.ID, Method: method, State: localState, Params: b.Params, Result: b.Result, EntryOrdinals: ordinals, Uses: uses}, localLimits})
		}
	}
	out := []Candidate{}
	for id, symbol := range symbols {
		if !eligible[id] {
			continue
		}
		c := Candidate{Symbol: symbol, State: "ABSENT", Neighbors: []Symbol{}, Evidence: []Binding{}, Limitations: []string{}}
		values := sets[id]
		neighbors := map[string]Symbol{}
		var complete []Symbol
		haveComplete := false
		unknown := false
		states := map[string]bool{}
		for _, v := range values {
			states[v.state] = true
			c.Evidence = append(c.Evidence, v.binding)
			c.Limitations = append(c.Limitations, v.limitations...)
			for _, n := range v.neighbors {
				neighbors[n.ID] = n
			}
			if known(v.state) {
				if haveComplete && !reflect.DeepEqual(complete, v.neighbors) {
					states["CONTRADICTORY"] = true
				}
				complete = v.neighbors
				haveComplete = true
			} else {
				unknown = true
			}
		}
		switch {
		case states["CONTRADICTORY"]:
			c.State = "CONTRADICTORY"
			c.Limitations = append(c.Limitations, "Complete selected-direction observations disagree; no union is treated as a complete set")
		case states["PARTIAL"] || unknown && haveComplete:
			c.State = "PARTIAL"
		case states["FAILED"]:
			c.State = "FAILED"
		case states["UNAVAILABLE"]:
			c.State = "UNAVAILABLE"
		case haveComplete:
			if len(complete) == 0 {
				c.State = "OBSERVED_EMPTY"
			} else {
				c.State = "OBSERVED_NONEMPTY"
			}
		}
		if len(values) == 0 {
			for _, op := range ex.Operations {
				if op.Scheduled.Method == method && op.Scheduled.NodeID == symbol.NativeID {
					c.State = "UNAVAILABLE"
					if op.Result.Outcome != "SUCCESS" && op.Result.Binding.Disposition != ac.OperationRefused {
						c.State = "FAILED"
					}
					c.Limitations = append(c.Limitations, "Selected-direction use lacks a bound native observation")
				}
			}
		}
		for _, n := range neighbors {
			c.Neighbors = append(c.Neighbors, n)
		}
		sort.Slice(c.Neighbors, func(i, j int) bool { return c.Neighbors[i].ID < c.Neighbors[j].ID })
		c.ObservedNeighborCount = len(c.Neighbors)
		sort.Slice(c.Evidence, func(i, j int) bool { return c.Evidence[i].ExecutionID < c.Evidence[j].ExecutionID })
		out = append(out, c)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Symbol.ID < out[j].Symbol.ID })
	sort.Slice(excluded, func(i, j int) bool { return excluded[i].ID < excluded[j].ID })
	return out, excluded, nil
}
func appendUnique(values []string, value string) []string {
	for _, v := range values {
		if v == value {
			return values
		}
	}
	return append(values, value)
}
func sameSymbol(s Symbol, n graph.Node) bool {
	return s.NativeID == n.ID && s.Name == n.Name && s.Kind == n.Kind && s.URI == n.URI && s.Range == n.Range && s.SelectionRange == n.SelectionRange
}
