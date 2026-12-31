package structure

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"sort"

	"lsp-trace/census"
	"lsp-trace/internal/acquisition/provider"
	"lsp-trace/internal/programc"
	"lsp-trace/internal/sourceposition"
)

func projectCapture(ctx context.Context, ref census.Reference, p census.CaptureProjection, request CaptureRequest) (CaptureResult, error) {
	out := CaptureResult{
		Version: CaptureVersion, Capture: ref, Request: request,
		Policy:        CapturePolicy{CapturePolicyID, "EXACT_SHARED_SOURCE_ENCODING_SELECTION_START_OR_ENDPOINT_LOCATOR", "DIRECTED_SINGLE_OBSERVATION_LAYER", "ORIGINAL_ATTEMPT_RESULT_SITE;TRAVERSAL_REUSE_ZERO", 1, 0, 1, 1, 0},
		Parameters:    programc.StructuralParameters{Seed: 1, Resolution: 1},
		Qualification: census.Qualification + " Capture-qualified numerical suggestions only; no semantic acceptance. ANALYZED_VERSION_UNVERIFIED.",
		Completeness:  "UNKNOWN", Absence: "PROHIBITED", AnalyzedVersion: "ANALYZED_VERSION_UNVERIFIED",
		CaptureStatus: p.Inspection.Manifest.Status, CaptureFailure: p.Inspection.Manifest.Failure,
		SymbolAvailability: p.Symbols.Availability, RelationshipAvailability: p.Relationships.Availability,
		Relationships: p.Relationships.Occurrences,
		Phase:         p.Relationships.Phase, ContextStop: p.Relationships.ContextStop, ContextBoundary: p.Relationships.ContextBoundary, FinalContextStops: p.Relationships.FinalContextStops,
	}
	if p.Inspection.Invocation == nil || p.Inspection.State == nil {
		return CaptureResult{}, errors.New("structure capture: invocation/state unavailable")
	}
	inv, state := p.Inspection.Invocation, p.Inspection.State
	out.Traversals, out.Anchors, out.SupportSources = state.Traversals, state.Anchors, state.SupportSources
	out.Plan, out.Scope, out.SelectedSources, out.Refusal = inv.Plan, inv.Scope, inv.Sources, inv.Refusal
	out.OpenErrors, out.OpenAttempted = state.OpenErrors, state.OpenAttempted
	out.Encoding, out.EncodingBasis = state.Encoding, state.EncodingBasis
	subjectIndex := map[string]int{}
	occurrenceIndex := map[string]int{}
	for _, s := range p.Symbols.Occurrences {
		if err := ctx.Err(); err != nil {
			return CaptureResult{}, err
		}
		row := CaptureOccurrence{Symbol: s, Disposition: "EXCLUDED", Reason: "shared subject unavailable"}
		for _, source := range inv.Sources {
			if source.File.URI == s.URI {
				row.SelectedFile = true
			}
		}
		for _, source := range state.SupportSources {
			if source.Source.File.URI == s.URI {
				row.SupportSource = true
			}
		}
		if s.Subject != "" && s.Readable && (s.SourceResolution == "verified-selected-source" || s.SourceResolution == "verified-support-source") {
			row.Disposition, row.Reason = "QUALIFIED", ""
			i, ok := subjectIndex[s.Subject]
			if !ok {
				i = len(out.Subjects)
				subjectIndex[s.Subject] = i
				out.Subjects = append(out.Subjects, CaptureSubject{ID: s.Subject, SelectedFile: row.SelectedFile, SupportSource: row.SupportSource})
			}
			subject := &out.Subjects[i]
			subject.Occurrences = append(subject.Occurrences, s.Occurrence)
			if s.Range != nil {
				extent := -1
				for j, x := range subject.Extents {
					if x.Range == *s.Range {
						extent = j
						break
					}
				}
				if extent < 0 {
					extent = len(subject.Extents)
					subject.Extents = append(subject.Extents, CaptureExtent{Range: *s.Range})
				}
				subject.Extents[extent].Occurrences = append(subject.Extents[extent].Occurrences, s.Occurrence)
			}
		}
		occurrenceIndex[s.Occurrence] = len(out.Occurrences)
		out.Occurrences = append(out.Occurrences, row)
	}
	for i := range out.Subjects {
		s := &out.Subjects[i]
		sort.Strings(s.Occurrences)
		for j := range s.Extents {
			sort.Strings(s.Extents[j].Occurrences)
		}
		sort.Slice(s.Extents, func(i, j int) bool {
			return string(canonical(s.Extents[i].Range)) < string(canonical(s.Extents[j].Range))
		})
		ranges := make([]sourceposition.Range, len(s.Extents))
		for j, extent := range s.Extents {
			ranges[j] = extent.Range
		}
		largest, conflicting := sourceposition.NestedExtent(ranges)
		s.ExtentDisposition = "UNAVAILABLE"
		if conflicting {
			s.ExtentDisposition = "CONFLICTING_EXTENT"
		} else if largest >= 0 {
			s.ExtentDisposition = "UNIQUE"
			s.DefaultOccurrence = s.Extents[largest].Occurrences[0]
		}
	}
	// A root is a seed, not a document-symbol row. Use depth-zero operation uses
	// (including reused operations) to recover its actual preparation origins.
	if inv.Plan != nil {
		for seed, q := range inv.Plan.Queries {
			if err := ctx.Err(); err != nil {
				return CaptureResult{}, err
			}
			root := captureRoot(seed, q, p, out.Subjects, subjectIndex)
			out.Roots = append(out.Roots, root)
			for _, token := range root.Candidates {
				if i, ok := occurrenceIndex[token]; ok {
					out.Occurrences[i].Seeds = append(out.Occurrences[i].Seeds, seed)
				}
			}
			if root.Subject != "" {
				i := subjectIndex[root.Subject]
				out.Subjects[i].Seeds = append(out.Subjects[i].Seeds, seed)
			}
		}
	}
	if request.Mode == CaptureSubjects {
		seen := map[string]bool{}
		out.Request.Occurrences = append([]string(nil), request.Occurrences...)
		sort.Strings(out.Request.Occurrences)
		for _, token := range out.Request.Occurrences {
			i, ok := occurrenceIndex[token]
			if !ok {
				return CaptureResult{}, errors.New("structure capture: unknown or foreign subject occurrence")
			}
			s := out.Occurrences[i]
			if !s.SelectedFile || s.Disposition != "QUALIFIED" || s.Symbol.Range == nil || s.Symbol.SelectionRange == nil {
				return CaptureResult{}, errors.New("structure capture: explicit occurrence requires a readable selected-source shared subject")
			}
			unique, _, why := captureAnchorSubjects(p, s.Symbol.URI, s.Symbol.Encoding, &s.Symbol.SelectionRange.Start, nil)
			if why != "" || unique != s.Symbol.Subject {
				return CaptureResult{}, errors.New("structure capture: ambiguous explicit source subject")
			}
			if seen[s.Symbol.Subject] {
				return CaptureResult{}, errors.New("structure capture: duplicate canonical subject selection")
			}
			seen[s.Symbol.Subject] = true
			out.Selections = append(out.Selections, CaptureSelection{Occurrence: token, Subject: s.Symbol.Subject, Extent: *s.Symbol.Range})
		}
		out.Disposition, out.Reason = "PROVISIONAL", "explicit occurrence selection; numerical grouping bypassed"
	} else {
		out.Units = captureUnits(p)
		nodes := map[string]bool{}
		units := []programc.RetainedWorkspaceUnit{}
		for _, u := range out.Units {
			if u.Disposition != "EXCLUDED" && u.From != "" && u.To != "" {
				nodes[u.From] = true
				nodes[u.To] = true
			}
			if u.Mass == 1 {
				units = append(units, programc.RetainedWorkspaceUnit{Identity: u.ID, From: u.From, To: u.To})
			}
		}
		for _, r := range out.Roots {
			if r.Disposition == "ELIGIBLE" {
				nodes[r.Subject] = true
			}
		}
		out.Nodes = captureKeys(nodes)
		out.Disposition = "INSUFFICIENT"
		switch {
		case len(out.Nodes) == 0:
			out.Reason = "NO_ELIGIBLE_ENDPOINTS"
		case len(units) == 0:
			out.Reason = "NO_POSITIVE_UNITS"
		default:
			numerical, _, err := programc.ComputeStructuralCandidate(ctx, out.Nodes, units, out.Parameters, nil)
			if err != nil {
				return CaptureResult{}, err
			}
			out.Numerical = &numerical
			eligible := false
			for _, c := range numerical.Partition.Communities {
				group := CaptureCommunity{Members: append([]string(nil), c.Members...), Disposition: "NO_ELIGIBLE_ROOT"}
				members := map[string]bool{}
				for _, s := range c.Members {
					members[s] = true
				}
				for _, r := range out.Roots {
					if r.Disposition == "ELIGIBLE" && members[r.Subject] {
						group.Seeds = append(group.Seeds, r.Seed)
					}
				}
				group.DescriptionEligible = len(group.Seeds) > 0
				if group.DescriptionEligible {
					group.Disposition = "ROOTED_PROVISIONAL"
					eligible = true
				}
				group.ID = digest(canonical(struct {
					Capture   census.Reference
					Policy    string
					Partition string
					Members   []string
				}{ref, CapturePolicyID, numerical.Partition.LogicalDigest, c.Members}))
				out.Communities = append(out.Communities, group)
			}
			if eligible {
				out.Disposition, out.Reason = "PROVISIONAL", "qualified partial observations; completeness and absence not established"
			} else {
				out.Reason = "NO_ELIGIBLE_ROOTS"
			}
		}
	}
	sort.Slice(out.Subjects, func(i, j int) bool { return out.Subjects[i].ID < out.Subjects[j].ID })
	return out, ctx.Err()
}

func captureKeys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func captureRoot(seed int, q provider.CaptureQuery, p census.CaptureProjection, subjects []CaptureSubject, index map[string]int) CaptureRoot {
	root := CaptureRoot{Seed: seed, Query: q, Disposition: "UNRESOLVED", Reason: "no attributable exact selected-source subject"}
	operations := map[string]bool{}
	for i, tr := range p.Inspection.State.Traversals {
		if tr.Seed != seed || tr.Depth != 0 {
			continue
		}
		root.Traversals = append(root.Traversals, i)
		for _, id := range tr.Operations {
			operations[id] = true
		}
	}
	root.Operations = captureKeys(operations)
	origins := map[string]bool{}
	positional := false
	for _, a := range p.Inspection.State.Attempts {
		if !operations[a.ID] || !a.Attempted || a.Error != "" {
			continue
		}
		if a.Method == "textDocument/prepareCallHierarchy" {
			origins[a.ID] = true
		}
		if a.Method == "textDocument/definition" || a.Method == "textDocument/references" {
			// Parameters and their traversal correspondence were checked by replay.
			// Invalid responses do not authorize a root through their query alone.
			if a.Outcome == "empty" || a.Outcome == "null" || a.Outcome == "nonempty" {
				positional = true
			}
		}
	}
	candidates := map[string]bool{}
	for _, s := range p.Symbols.Occurrences {
		if origins[s.Locator.ID] {
			candidates[s.Occurrence] = true
		}
		if positional && s.Path == q.Path && s.Encoding == q.Encoding && s.SelectionRange != nil && s.SelectionRange.Start.Line == q.Position.Line && s.SelectionRange.Start.Character == q.Position.Character {
			candidates[s.Occurrence] = true
		}
	}
	// Incoming/outgoing query items point to their exact originating result. A
	// returned callee/caller is never promoted simply because it was reached.
	for _, r := range p.Relationships.Occurrences {
		if operations[r.Locator.ID] && r.Query.Item != nil {
			candidates[r.Query.Item.Occurrence] = true
		}
	}
	// An attributable origin nominates its exact source/selection anchor, not
	// its name or the query file. Retain competing shared identities at that
	// anchor rather than letting one originating occurrence hide ambiguity.
	for _, origin := range p.Symbols.Occurrences {
		if !candidates[origin.Occurrence] || origin.SelectionRange == nil {
			continue
		}
		for _, s := range p.Symbols.Occurrences {
			if s.URI == origin.URI && s.Encoding == origin.Encoding && s.SelectionRange != nil && s.SelectionRange.Start == origin.SelectionRange.Start && reflect.DeepEqual(s.Source, origin.Source) && reflect.DeepEqual(s.Repository, origin.Repository) {
				candidates[s.Occurrence] = true
			}
		}
	}
	root.Candidates = captureKeys(candidates)
	ids := map[string]bool{}
	unavailable, ineligible, ambiguous := false, false, false
	for _, s := range p.Symbols.Occurrences {
		if !candidates[s.Occurrence] {
			continue
		}
		if s.SourceResolution == "unavailable" || s.SourceResolution == "selected-unverified" {
			unavailable = true
		}
		if s.SourceResolution == "ambiguous" {
			ambiguous = true
		}
		if s.Subject == "" || !s.Readable || s.SourceResolution != "verified-selected-source" || s.Encoding != q.Encoding {
			ineligible = true
			continue
		}
		ids[s.Subject] = true
	}
	root.Subjects = captureKeys(ids)
	switch {
	case len(ids) > 1 || ambiguous:
		root.Disposition, root.Reason = "AMBIGUOUS", "multiple attributable shared subjects or ambiguous source resolution"
	case unavailable:
		root.Disposition, root.Reason = "SOURCE_UNAVAILABLE", "candidate committed source is unavailable"
	case ineligible:
		root.Disposition, root.Reason = "INELIGIBLE", "candidate is not a qualified selected-source subject of this seed"
	case len(ids) == 1:
		root.Subject = root.Subjects[0]
		subject := subjects[index[root.Subject]]
		if subject.ExtentDisposition != "UNIQUE" {
			root.Disposition, root.Reason = "CONFLICTING_EXTENT", "shared subject does not select a unique reported outer extent"
		} else {
			root.Disposition, root.Reason, root.ExtentOccurrence = "ELIGIBLE", "", subject.DefaultOccurrence
		}
	}
	return root
}

// captureAnchorSubjects is exact source+encoding+selection-start equality, not
// containment or a name match. All matching occurrence locators remain visible.
func captureAnchorSubjects(p census.CaptureProjection, uri, encoding string, position *sourceposition.Position, source *census.CaptureRelationshipComponent) (string, []string, string) {
	ids := map[string]bool{}
	tokens := map[string]bool{}
	if position == nil {
		return "", nil, "query/selection position unavailable"
	}
	for _, s := range p.Symbols.Occurrences {
		if s.URI != uri || s.Encoding != encoding || s.SelectionRange == nil || s.SelectionRange.Start != *position {
			continue
		}
		if source != nil && (!reflect.DeepEqual(source.Source, s.Source) || !reflect.DeepEqual(source.Repository, s.Repository)) {
			continue
		}
		tokens[s.Occurrence] = true
		if s.Subject != "" && s.Readable && (s.SourceResolution == "verified-selected-source" || s.SourceResolution == "verified-support-source") {
			ids[s.Subject] = true
		}
	}
	candidates := captureKeys(tokens)
	if len(ids) != 1 {
		return "", candidates, fmt.Sprintf("exact selection-start subject cardinality %d", len(ids))
	}
	return captureKeys(ids)[0], candidates, ""
}

func captureEndpoint(p census.CaptureProjection, c *census.CaptureRelationshipComponent) (string, []string, string) {
	if c == nil || !c.Readable || len(c.Limitations) > 0 || c.Symbol == nil {
		return "", nil, "qualified exact endpoint locator unavailable"
	}
	s := c.Symbol
	// Verify the component selects exactly one current shared occurrence, even if
	// several occurrences have the same subject identity.
	count := 0
	for _, o := range p.Symbols.Occurrences {
		if o.Occurrence == s.Occurrence && o.Locator.ID == s.Locator.ID && reflect.DeepEqual(o.Locator.ResultPath, s.Locator.ResultPath) && o.Subject == s.Subject {
			count++
		}
	}
	if count != 1 || s.Subject == "" || !s.Readable {
		return "", []string{s.Occurrence}, "endpoint is not one current qualified shared occurrence"
	}
	return s.Subject, []string{s.Occurrence}, ""
}

func captureUnits(p census.CaptureProjection) []CaptureUnit {
	out := []CaptureUnit{}
	for _, r := range p.Relationships.Occurrences {
		component := func(role string) *census.CaptureRelationshipComponent {
			for i := range r.Components {
				if r.Components[i].Role == role {
					return &r.Components[i]
				}
			}
			return nil
		}
		base := CaptureUnit{Relationship: r.Occurrence, Locator: r.Locator, Ordinal: -1, Disposition: "EXCLUDED"}
		global := ""
		if len(r.Diagnostics) > 0 {
			global = "relationship diagnostics: " + fmt.Sprint(r.Diagnostics)
		}
		for _, a := range p.Inspection.State.Attempts {
			if a.ID == r.Locator.ID && (!a.Attempted || a.Error != "") {
				global = "attempt did not complete successfully"
			}
		}
		var fromReason, toReason string
		switch r.Locator.Method {
		case "callHierarchy/incomingCalls", "callHierarchy/outgoingCalls":
			base.From, base.FromCandidates, fromReason = captureEndpoint(p, component("caller"))
			base.To, base.ToCandidates, toReason = captureEndpoint(p, component("callee"))
			base.Kind = "call-entry"
			base.Reason = captureUnitReason(global, fromReason, toReason)
			if base.Reason == "" {
				base.Disposition = "CALL_ENTRY_ZERO"
			}
			base.ID = captureUnitID(base)
			out = append(out, base)
			for _, c := range r.Components {
				if c.Role != "call-site" {
					continue
				}
				u := base
				u.Kind, u.Component, u.Ordinal = "call-site", c.Token, c.Ordinal
				u.Disposition = "EXCLUDED"
				if u.Reason == "" && (!c.Readable || len(c.Limitations) > 0) {
					u.Reason = "call-site unavailable: " + fmt.Sprint(c.Limitations)
				}
				if u.Reason == "" {
					u.Disposition = "INCLUDED"
					u.Mass = 1
				}
				u.ID = captureUnitID(u)
				out = append(out, u)
			}
		case "textDocument/definition", "textDocument/references":
			base.Kind = "definition"
			if r.Locator.Method == "textDocument/references" {
				base.Kind = "reference"
			}
			base.From, base.FromCandidates, fromReason = captureAnchorSubjects(p, r.Query.URI, p.Symbols.Encoding, r.Query.Position, nil)
			target := component("target-selection")
			if target == nil {
				target = component("location")
			}
			if target == nil || !target.Readable || len(target.Limitations) > 0 || target.Range == nil {
				toReason = "qualified target selection unavailable"
			} else {
				base.Component = target.Token
				base.Ordinal = target.Ordinal
				base.To, base.ToCandidates, toReason = captureAnchorSubjects(p, target.URI, target.Encoding, &target.Range.Start, target)
			}
			if base.Kind == "reference" {
				base.From, base.To = base.To, base.From
				base.FromCandidates, base.ToCandidates = base.ToCandidates, base.FromCandidates
			}
			base.Reason = captureUnitReason(global, fromReason, toReason)
			if base.Reason == "" {
				base.Disposition = "INCLUDED"
				base.Mass = 1
				if base.From == base.To {
					base.Disposition = "IDENTITY_ZERO"
					base.Mass = 0
				}
			}
			base.ID = captureUnitID(base)
			out = append(out, base)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}
func captureUnitReason(global, from, to string) string {
	if global != "" {
		return global
	}
	if from != "" {
		return "from: " + from
	}
	if to != "" {
		return "to: " + to
	}
	return ""
}
func captureUnitID(u CaptureUnit) string {
	return digest(canonical(struct {
		Relationship, Component, Kind string
		Ordinal                       int
	}{u.Relationship, u.Component, u.Kind, u.Ordinal}))
}
