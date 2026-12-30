package refactoring

import (
	"context"
	"fmt"
	"reflect"
	"sort"

	"lsp-trace/census"
	"lsp-trace/internal/graph"
	"lsp-trace/internal/sourceobject"
	"lsp-trace/internal/sourceposition"
	"lsp-trace/structure"
)

// Analyze freshly projects retained capture-v3 evidence. It neither acquires a
// provider nor derives a partition, and never consults an inventory or manifest.
func Analyze(ctx context.Context, ref census.Reference, direction string, partition *structure.CaptureResult, deps census.Dependencies) (Report, error) {
	r := Report{Completeness: "UNKNOWN", Absence: "PROHIBITED", SourceCeiling: "ANALYZED_VERSION_UNVERIFIED", Version: Version, Direction: direction, Scope: "ALL_ELIGIBLE_PAIRS", Policy: Policy, Qualification: Qualification, CandidateSelection: CandidateSelection, Census: ref, Candidates: []Candidate{}, Pairs: []Pair{}, Families: []Family{}, Excluded: []Symbol{}, Limitations: []string{}}
	if ctx == nil || direction != "incoming" && direction != "outgoing" {
		return r, ErrInvalid
	}
	if err := ctx.Err(); err != nil {
		return r, err
	}
	p, err := census.ProjectCaptureReference(ctx, ref, deps)
	if err != nil {
		return r, err
	}
	r.CensusStatus, r.PositionEncoding = p.Inspection.Manifest.Status, p.Symbols.Encoding
	r.Calls = p.Calls
	r.Availability = "AVAILABLE"
	r.Candidates, r.Excluded, err = observeCapture(ctx, direction, p)
	if err != nil {
		return r, err
	}
	if r.CensusStatus != "completed" {
		r.Availability = "PARTIAL"
		r.Limitations = append(r.Limitations, "Terminal capture outcome is "+r.CensusStatus+"; diagnostic observations do not authorize similarity scores.")
	}
	if partition != nil {
		if partition.Version != structure.CaptureVersion || partition.Request.Mode != structure.CaptureCommunities || partition.Capture != ref {
			return r, fmt.Errorf("%w: exact capture-community context required", ErrInvalid)
		}
		if err := structure.RevalidateCapture(ctx, *partition, deps); err != nil {
			return r, err
		}
		memberships := map[string]string{}
		for _, community := range partition.Communities {
			for _, id := range community.Members {
				if _, exists := memberships[id]; exists {
					return r, fmt.Errorf("%w: duplicate structural membership", ErrInvalid)
				}
				memberships[id] = community.ID
			}
		}
		for i := range r.Candidates {
			c := &r.Candidates[i]
			community, ok := memberships[c.Symbol.ID]
			if !ok || community == "" {
				return r, fmt.Errorf("%w: missing structural member", ErrInvalid)
			}
			c.Community = community
		}
		r.Structure, r.Scope = partition, "CROSS_COMMUNITY"
	}
	if err := compare(ctx, &r); err != nil {
		return r, err
	}
	sealReport(&r)
	return r, ctx.Err()
}

type observedSet struct {
	state       string
	neighbors   []Symbol
	binding     Binding
	limitations []string
}

func qualified(s census.CaptureSymbol) bool {
	return s.Subject != "" && s.Readable && s.Range != nil && s.SelectionRange != nil && (s.SourceResolution == "verified-selected-source" || s.SourceResolution == "verified-support-source")
}
func symbolRange(r sourceposition.Range) graph.Range {
	return graph.Range{Start: graph.Position{Line: r.Start.Line, Character: r.Start.Character}, End: graph.Position{Line: r.End.Line, Character: r.End.Character}}
}

// collectSubjects never chooses a representative conflicting extent. Occurrences
// are the only source-reading selectors; summary Range is populated only if unique.
func collectSubjects(rows []census.CaptureSymbol) (map[string]Symbol, []Symbol) {
	subjects := map[string]Symbol{}
	excluded := []Symbol{}
	for _, row := range rows {
		if !qualified(row) {
			excluded = append(excluded, Symbol{ID: row.Occurrence, Name: row.Name, Kind: int(row.Kind), URI: row.URI, Occurrences: []census.CaptureSymbol{row}, ExclusionReason: "Shared qualified subject unavailable"})
			continue
		}
		s := subjects[row.Subject]
		s.ID, s.Name, s.Kind, s.URI = row.Subject, row.Name, int(row.Kind), row.URI
		s.SelectionRange = symbolRange(*row.SelectionRange)
		if row.Source != nil {
			s.Source = &sourceobject.Identity{Digest: row.Source.Digest, ByteLength: row.Source.ByteLength}
		}
		s.SelectedSource = s.SelectedSource || row.SourceResolution == "verified-selected-source"
		s.SupportSource = s.SupportSource || row.SourceResolution == "verified-support-source"
		s.Occurrences = append(s.Occurrences, row)
		found := false
		for i := range s.Extents {
			if s.Extents[i].Range == *row.Range {
				s.Extents[i].Occurrences = append(s.Extents[i].Occurrences, row.Occurrence)
				found = true
				break
			}
		}
		if !found {
			s.Extents = append(s.Extents, CaptureExtent{*row.Range, []string{row.Occurrence}})
		}
		if len(s.Extents) == 1 {
			s.Range = symbolRange(*row.Range)
		} else {
			s.Range = graph.Range{}
		}
		subjects[s.ID] = s
	}
	for id, s := range subjects {
		sort.Slice(s.Occurrences, func(i, j int) bool { return s.Occurrences[i].Occurrence < s.Occurrences[j].Occurrence })
		sort.Slice(s.Extents, func(i, j int) bool {
			a, b := s.Extents[i].Range, s.Extents[j].Range
			if a.Start.Line != b.Start.Line {
				return a.Start.Line < b.Start.Line
			}
			if a.Start.Character != b.Start.Character {
				return a.Start.Character < b.Start.Character
			}
			if a.End.Line != b.End.Line {
				return a.End.Line < b.End.Line
			}
			return a.End.Character < b.End.Character
		})
		for i := range s.Extents {
			sort.Strings(s.Extents[i].Occurrences)
		}
		subjects[id] = s
	}
	sort.Slice(excluded, func(i, j int) bool { return excluded[i].ID < excluded[j].ID })
	return subjects, excluded
}
func observeCapture(ctx context.Context, direction string, p census.CaptureProjection) ([]Candidate, []Symbol, error) {
	subjects, excluded := collectSubjects(p.Symbols.Occurrences)
	rows := map[string]census.CaptureRelationship{}
	for _, row := range p.Relationships.Occurrences {
		rows[row.Occurrence] = row
	}
	sets := map[string][]observedSet{}
	for _, call := range p.Calls {
		if err := ctx.Err(); err != nil {
			return nil, nil, err
		}
		a := call.Attempt
		if a.Locator.Method != "callHierarchy/"+direction+"Calls" {
			continue
		}
		// Only exact shared attribution can attach an attempt, never a name lookup.
		q := call.Query.Item
		if q == nil || !qualified(*q) {
			continue
		}
		if _, ok := subjects[q.Subject]; !ok {
			continue
		}
		v := observedSet{state: "UNAVAILABLE", neighbors: []Symbol{}, limitations: append([]string{}, call.Diagnostics...)}
		neighbors := map[string]Symbol{}
		incomplete := len(call.Diagnostics) > 0 || len(a.Diagnostics) > 0
		v.limitations = append(v.limitations, a.Diagnostics...)
		ordinals := []int{}
		for _, token := range call.Relationships {
			row, ok := rows[token]
			if !ok || len(row.Diagnostics) > 0 {
				incomplete = true
				continue
			}
			role := "callee"
			if direction == "incoming" {
				role = "caller"
			}
			resolved := false
			for _, component := range row.Components {
				if component.Role == "call-site" && len(component.Limitations) > 0 {
					v.limitations = append(v.limitations, component.Limitations...)
				}
				if component.Role != role {
					continue
				}
				if component.Symbol == nil || !qualified(*component.Symbol) {
					continue
				}
				n, ok := subjects[component.Symbol.Subject]
				if !ok {
					continue
				}
				neighbors[n.ID] = n
				resolved = true
			}
			if !resolved {
				incomplete = true
				v.limitations = append(v.limitations, "Returned endpoint lacks exact qualified subject")
			} else if len(row.Locator.ResultPath) > 0 {
				ordinals = append(ordinals, row.Locator.ResultPath[0].Index)
			}
		}
		for _, n := range neighbors {
			v.neighbors = append(v.neighbors, n)
		}
		sort.Slice(v.neighbors, func(i, j int) bool { return v.neighbors[i].ID < v.neighbors[j].ID })
		switch {
		case a.Error != "" || a.ErrorCode != nil || a.Fatal || a.ContextStop != "":
			v.state = "FAILED"
			if len(call.Relationships) > 0 {
				v.state = "PARTIAL"
			}
		case !a.Attempted:
			v.state = "UNAVAILABLE"
		case a.Outcome != "empty" && a.Outcome != "nonempty":
			v.state = "FAILED"
			if len(call.Relationships) > 0 {
				v.state = "PARTIAL"
			}
		case incomplete || a.RawResult == "malformed":
			v.state = "PARTIAL"
		case a.RawResult == "empty-array":
			v.state = "OBSERVED_EMPTY"
		case a.RawResult == "nonempty":
			v.state = "OBSERVED_NONEMPTY"
			if len(v.neighbors) == 0 {
				v.state = "PARTIAL"
			}
		}
		v.binding = Binding{ExecutionID: a.Locator.ID, Method: a.Locator.Method, State: v.state, EntryOrdinals: ordinals, Observation: call}
		sets[q.Subject] = append(sets[q.Subject], v)
	}
	out := []Candidate{}
	for id, symbol := range subjects {
		if !symbol.SelectedSource || symbol.Kind != 6 && symbol.Kind != 12 {
			symbol.ExclusionReason = "Not a selected-file function/method candidate; support observations may remain neighbors"
			excluded = append(excluded, symbol)
			continue
		}
		c := Candidate{Symbol: symbol, State: "ABSENT", Neighbors: []Symbol{}, Evidence: []Binding{}, Limitations: []string{}}
		if len(symbol.Extents) > 1 {
			c.Limitations = append(c.Limitations, "Conflicting outer extents: an explicit occurrence is required; no default extent")
		}
		neighbors := map[string]Symbol{}
		var complete []string
		haveComplete, unknown, contradictory := false, false, false
		states := map[string]bool{}
		for _, v := range sets[id] {
			states[v.state] = true
			c.Evidence = append(c.Evidence, v.binding)
			c.Limitations = append(c.Limitations, v.limitations...)
			ids := []string{}
			for _, n := range v.neighbors {
				neighbors[n.ID] = n
				ids = append(ids, n.ID)
			}
			if known(v.state) {
				if haveComplete && !reflect.DeepEqual(complete, ids) {
					contradictory = true
				}
				complete = ids
				haveComplete = true
			} else {
				unknown = true
			}
		}
		switch {
		case contradictory:
			c.State = "CONTRADICTORY"
			c.Limitations = append(c.Limitations, "Complete selected-direction observations disagree; no union is treated as complete")
		case states["PARTIAL"] || unknown && haveComplete:
			c.State = "PARTIAL"
		case states["FAILED"]:
			c.State = "FAILED"
		case states["UNAVAILABLE"]:
			c.State = "UNAVAILABLE"
		case haveComplete:
			c.State = "OBSERVED_NONEMPTY"
			if len(complete) == 0 {
				c.State = "OBSERVED_EMPTY"
			}
		}
		for _, n := range neighbors {
			c.Neighbors = append(c.Neighbors, n)
		}
		sort.Slice(c.Neighbors, func(i, j int) bool { return c.Neighbors[i].ID < c.Neighbors[j].ID })
		sort.Slice(c.Evidence, func(i, j int) bool { return c.Evidence[i].ExecutionID < c.Evidence[j].ExecutionID })
		c.ObservedNeighborCount = len(c.Neighbors)
		out = append(out, c)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Symbol.ID < out[j].Symbol.ID })
	sort.Slice(excluded, func(i, j int) bool { return excluded[i].ID < excluded[j].ID })
	return out, excluded, ctx.Err()
}
