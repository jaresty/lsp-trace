package censusacquisition

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	qt "lsp-trace/internal/adr0011querytarget"
	"lsp-trace/internal/graph"
	"lsp-trace/internal/lsp"
)

// RetainedSelectedRootCorrespondence is data-only, not source admission or a live
// capability. Its private backing can only be derived from validated opaque
// evidence. It permits no caller-authored aliases or generic kind equivalence.
type RetainedSelectedRootCorrespondence struct {
	entries map[string]retainedRootCandidate
}
type retainedRootCandidate struct {
	execution string
	candidate qt.Candidate
}

func (r RetainedSelectedRootCorrespondence) Matches(nodeID, execution string, candidate qt.Candidate) bool {
	v, ok := r.entries[nodeID]
	return ok && v.execution == execution && v.candidate == candidate
}

// SelectedRootCorrespondence derives the narrow discovery-to-prepare bridge.
// MixedSeal and RetainedWorkspaceGrouping have immutable, owner-private backing;
// their constructors perform strict replay. The exact seal/namespace join below
// prevents combining independently valid but unrelated values. No file or
// provider is consulted, and no graph identity or discovery rule is changed.
func SelectedRootCorrespondence(ctx context.Context, seal MixedSeal, grouping RetainedWorkspaceGrouping) (RetainedSelectedRootCorrespondence, error) {
	out := RetainedSelectedRootCorrespondence{}
	if ctx == nil {
		return out, errors.New("selected-root context required")
	}
	if err := ctx.Err(); err != nil {
		return out, err
	}
	if len(seal.raw) == 0 || len(grouping.raw) == 0 || rawDigest(seal.raw) != seal.digest || rawDigest(grouping.raw) != grouping.digest {
		return out, errors.New("selected-root opaque evidence required")
	}
	c, err := decodeMixed(seal.raw)
	if err != nil {
		return out, err
	}
	g := grouping.Document().Input
	if g.SealDigest != seal.digest || g.Namespace != c.Namespace {
		return out, errors.New("selected-root seal/namespace mismatch")
	}
	out.entries = make(map[string]retainedRootCandidate)
	for _, n := range g.Nodes {
		if err := ctx.Err(); err != nil {
			return RetainedSelectedRootCorrespondence{}, err
		}
		if v, ok := selectedRootCandidate(c, g, n); ok {
			out.entries[n.ID] = v
		}
	}
	return out, ctx.Err()
}

func selectedRootCandidate(c MixedCollection, g MixedGroupingInput, n MixedGroupingNode) (retainedRootCandidate, bool) {
	no := retainedRootCandidate{}
	// Exactly one original root must designate this node. A nonroot or a node
	// shared by ambiguous root declarations cannot acquire fallback context.
	var root MixedGroupingRoot
	roots := 0
	for _, r := range g.Roots {
		if r.NodeID == n.ID {
			root = r
			roots++
		}
	}
	if roots != 1 {
		return no, false
	}
	var target PreparedTarget
	targets := 0
	for _, t := range c.Discovery.Discovery.Targets {
		if t.CensusOrdinal == root.Projection.CensusOrdinal && t.SymbolIdentity == root.Projection.SymbolIdentity {
			target = t
			targets++
		}
	}
	if targets != 1 || target.URI != n.Node.URI || target.LanguageID != n.Source.LanguageID {
		return no, false
	}
	symbol := lsp.DocumentSymbol{Name: target.Name, Kind: target.Kind, Range: target.Range, SelectionRange: target.SelectionRange}
	if !rangeContains(symbol.Range, symbol.SelectionRange) {
		return no, false
	}
	// Independently bind the declared identity to its source-file path and ordinal.
	files := 0
	for _, f := range c.Discovery.Files {
		if f.URI == target.URI && f.LanguageID == target.LanguageID && symbolIdentity(f, symbol, target.CensusOrdinal) == target.SymbolIdentity {
			files++
		}
	}
	if files != 1 {
		return no, false
	}
	sources := 0
	for _, s := range c.Discovery.Sources {
		if sourceID(s) == n.Source && s.Encoding == c.Namespace.PositionEncoding && s.Supply.SessionID == c.Namespace.SessionID && s.Supply.Generation == c.Namespace.Generation {
			sources++
		}
	}
	if sources != 1 {
		return no, false
	}
	var candidate qt.Candidate
	var documentExecution string
	documents, prepares := 0, 0
	// Only discovery-bound executions count. Merely finding a similarly positioned
	// prepare elsewhere in the collection is not a selected discovery binding.
	for _, use := range c.DiscoveryOperations {
		if use.Result.Outcome != "SUCCESS" {
			continue
		}
		for _, e := range c.Executions {
			if e.ID != use.Binding.ExecutionID || e.Query.Namespace != c.Namespace || e.Query.Source != n.Source || e.Result.Outcome != "SUCCESS" || e.Pair == nil {
				continue
			}
			switch e.Query.Method {
			case "textDocument/documentSymbol":
				q := qt.Query{OccurrenceID: n.ID, URI: n.Node.URI, Encoding: c.Namespace.PositionEncoding, DocumentVersion: fmt.Sprint(n.Source.Version), SourceDigest: n.Source.ContentSHA256, SessionID: c.Namespace.SessionID, Generation: c.Namespace.Generation, Line: target.SelectionRange.Start.Line, Character: target.SelectionRange.Start.Character}
				sym, err := qt.SelectDocumentSymbolCandidateV1(q, e.Pair.Result)
				if err != nil || sym.SymbolName != target.Name || sym.SymbolKind != target.Kind || candidateRange(sym.DisplayRange) != target.Range || candidateRange(sym.SelectionRange) != target.SelectionRange {
					continue
				}
				documents++
				candidate = sym
				documentExecution = e.ID
			case "textDocument/prepareCallHierarchy":
				var p lsp.PrepareCallHierarchyParams
				if json.Unmarshal(e.Pair.Params, &p) != nil || p.TextDocument.URI != target.URI || p.Position != target.SelectionRange.Start {
					continue
				}
				var items []lsp.CallHierarchyItem
				if json.Unmarshal(e.Pair.Result, &items) != nil || len(items) != 1 {
					continue
				}
				item := items[0]
				// Reuse discovery's selected rule, then strengthen exact selection ends and
				// native canonical identity. No new arbitrary name/kind alias is introduced.
				if !preparedItemMatches(item, target.URI, symbol) || item.SelectionRange != target.SelectionRange || !rangeContains(item.Range, item.SelectionRange) || !graph.SameNodeIdentity(mixedNativeNode(item), n.Node) {
					continue
				}
				linked := 0
				for _, id := range root.Projection.ExecutionIDs {
					if id == e.ID {
						linked++
					}
				}
				witnesses := 0
				for _, w := range n.Witnesses {
					if w.ExecutionID == e.ID && w.Role == "RETURNED" && w.Ordinal == 0 {
						witnesses++
					}
				}
				if linked == 1 && witnesses == 1 {
					prepares++
				}
			}
		}
	}
	if documents != 1 || prepares != 1 {
		return no, false
	}
	return retainedRootCandidate{documentExecution, candidate}, true
}

func candidateRange(r qt.Range) lsp.Range {
	return lsp.Range{Start: lsp.Position(r.Start), End: lsp.Position(r.End)}
}
