package inventory

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"unicode/utf16"

	"lsp-trace/internal/acquisition/provider"
	qt "lsp-trace/internal/adr0011querytarget"
	ca "lsp-trace/internal/censusacquisition"
	dr "lsp-trace/internal/describerequest"
	"lsp-trace/internal/graph"
	"lsp-trace/internal/programc"
	tp "lsp-trace/internal/targetpacket"
)

// SourceMember is source/member context, not a file feature. Ranges and graph
// identities are provider reported. Payload evidence remains reachable in Source.
type SourceMember struct {
	ID, URI, Body, Gap, SourceDigest, RangeSource string
	Range, SelectionRange                         graph.Range
}
type sourceAssignment struct {
	Target, Root, Qualification, Record string
	Members                             []SourceMember
	Outgoing, Incoming                  any
}

// SourceBatch bridges validated result-payload observations to the existing
// description/reading/grouping path. No native seal or invented wire frame enters
// this path. Numerical nominations use the existing pure Leiden implementation.
func SourceBatch(ctx context.Context, r provider.Record) (Batch, error) {
	if err := r.Validate(); err != nil {
		return Batch{}, err
	}
	b, err := projectSource(ctx, r)
	if err != nil {
		// Formatting/partition inability must not discard already recorded source
		// observations or silently admit a truncated assignment set.
		r.Failure = "source projection unable: " + err.Error()
		partial, partialErr := projectSource(context.Background(), r)
		if partialErr != nil {
			return b, partialErr
		}
		return partial, err
	}
	return b, nil
}
func projectSource(ctx context.Context, r provider.Record) (Batch, error) {
	execution, err := r.Projection()
	if err != nil {
		return Batch{}, err
	}
	raw, err := json.Marshal(r)
	if err != nil {
		return Batch{}, err
	}
	identity := digest(raw)
	b := Batch{Source: &r, Coverage: SourceCoverage{Run: identity, Plan: identity, Denominator: "selected provider-reported symbols; acquisition and semantic completeness remain separately qualified", PlanMembers: len(r.Discovery.Targets)}}
	if r.Failure != "" {
		b.Structure = &StructuralEvidence{Qualification: "Partial source observations only; input/payload correspondence checked, completed scheduler/discovery replay NOT established. No assignments admitted.", Gaps: []string{r.Failure}}
		return b, nil
	}
	sources := map[string]provider.Source{}
	for _, s := range r.Sources {
		sources[s.URI] = s
	}
	members := []SourceMember{}
	byID := map[string]SourceMember{}
	selectedRanges := map[string]graph.Range{}
	for i, target := range execution.Targets {
		if target.Resolution.Identity != nil && i < len(r.Discovery.Targets) {
			d := r.Discovery.Targets[i]
			selectedRanges[target.Resolution.Identity.ID] = graph.Range{Start: graph.Position(d.Range.Start), End: graph.Position(d.Range.End)}
		}
	}
	for _, n := range execution.Graph.Nodes {
		s, ok := sources[n.URI]
		m := SourceMember{ID: n.ID, URI: n.URI, Range: n.Range, SelectionRange: n.SelectionRange, SourceDigest: s.Digest, RangeSource: "SERVER_REPORTED_CALL_HIERARCHY_ITEM"}
		if display, selected := selectedRanges[n.ID]; selected {
			m.Range = display
			m.RangeSource = "SERVER_REPORTED_DOCUMENT_SYMBOL"
		}
		if ok {
			m.Body, err = sourceRange(s.Content, m.Range, r.Scope.Context.PositionEncoding)
			if err != nil {
				m.Gap = err.Error()
			}
		} else {
			m.Gap = "source not supplied in selected scope"
		}
		members = append(members, m)
		byID[n.ID] = m
	}
	sort.Slice(members, func(i, j int) bool { return members[i].ID < members[j].ID })
	input, err := r.GroupingInput(ctx)
	if err != nil {
		return b, err
	}
	math, err := ca.PartitionGroupingInput(ctx, input)
	if err != nil {
		return b, err
	}
	proposal, err := json.Marshal(struct {
		programc.RetainedWorkspaceMath
		Input ca.MixedGroupingInput
	}{math, input})
	if err != nil {
		return b, err
	}
	qualification := "Source result-payload observations; provider-reported symbols and bounded D/R/CALLS. Leiden nomination reuses CANDIDATE_RAW_CALL_SITE_DR_NONIDENTITY_UNIT_V2: each raw CALL site and independently bound nonidentity D/R occurrence is one unit; identity-only D/R is evidence, not weight. Exact endpoints include namespace and supplied-source identity; source-less endpoints are excluded. Method outcomes/frontiers remain in original observations. No authenticated custody, analyzed-version proof, feature identity or absence claim."
	b.Structure = &StructuralEvidence{Qualification: qualification, Proposal: proposal, Gaps: []string{"Structural nomination only; independent semantic description and review required.", fmt.Sprintf("Discovery complete=%t; bounded acquisition complete=%t; down/up=%d/%d", r.Discovery.Complete, execution.AcquisitionComplete, r.Scope.DownDepth, r.Scope.UpDepth)}}
	for _, t := range execution.Targets {
		if t.Resolution.Identity == nil {
			continue
		}
		id := t.Resolution.Identity.ID
		m, ok := byID[id]
		if !ok || m.Body == "" || m.Gap != "" {
			continue
		}
		trace, _ := json.Marshal(struct{ Target, Node, Record string }{t.Requested.ID, id, identity})
		u := SourceUnit{Version: tp.PrivateSourceVersion, ID: digest(trace), InputID: id, URI: m.URI, SourceDigest: m.SourceDigest, Body: m.Body, ClaimCeiling: tp.PrivateSourceCeiling, Workspace: r.Scope.Workspace, SessionID: r.Scope.Context.SessionID, Generation: r.Scope.Context.Generation, PositionEncoding: r.Scope.Context.PositionEncoding, SymbolID: id, DocumentVersion: "1"}
		u.DisplayRange = qt.Range{Start: qt.Position(m.Range.Start), End: qt.Position(m.Range.End)}
		u.SelectionRange = qt.Range{Start: qt.Position(m.SelectionRange.Start), End: qt.Position(m.SelectionRange.End)}
		packet, _ := json.Marshal(sourceAssignment{t.Requested.ID, id, qualification, identity, members, t.Outgoing, t.Incoming})
		q, err := dr.FormatMixedFolderRequestUnbounded(u, packet)
		if err != nil {
			return b, err
		}
		b.Evidence = append(b.Evidence, Evidence{Ref: EvidenceRef(u.ID), Unit: u, Request: q, Trace: trace})
	}
	b.Coverage.EligibleSources = len(b.Evidence)
	return b, nil
}
func sourceRange(raw []byte, r graph.Range, encoding string) (string, error) {
	lines := strings.Split(string(raw), "\n")
	offset := func(p graph.Position) (int, error) {
		if int(p.Line) >= len(lines) {
			return 0, ErrInvalid
		}
		base := 0
		for i := 0; i < int(p.Line); i++ {
			base += len(lines[i]) + 1
		}
		line := lines[p.Line]
		units := uint32(0)
		for i, c := range line {
			if units == p.Character {
				return base + i, nil
			}
			switch encoding {
			case "utf-8":
				units += uint32(len(string(c)))
			case "utf-32":
				units++
			default:
				units += uint32(len(utf16.Encode([]rune{c})))
			}
		}
		if units == p.Character {
			return base + len(line), nil
		}
		return 0, ErrInvalid
	}
	a, err := offset(r.Start)
	if err != nil {
		return "", err
	}
	b, err := offset(r.End)
	if err != nil || a > b {
		return "", ErrInvalid
	}
	return string(raw[a:b]), nil
}
