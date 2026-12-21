package retainedcontext

import (
	"fmt"

	qt "lsp-trace/internal/adr0011querytarget"
	census "lsp-trace/internal/censusacquisition"
	"lsp-trace/internal/graph"
	"lsp-trace/internal/sourceposition"
	tp "lsp-trace/internal/targetpacket"
)

// RetainedInventoryMember selects source context from already validated retained
// observations. It neither stages objects nor acquires publication or session
// ownership. Correspondence can relax exact name/kind matching only when the
// selected-root proof supplies that match; the source and selection range remain exact.
func RetainedInventoryMember(c census.MixedCollection, n census.MixedGroupingNode, correspondence census.RetainedSelectedRootCorrespondence) RetainedWorkspaceMemberContext {
	out := RetainedWorkspaceMemberContext{NodeID: n.ID, Status: "DOCUMENT_SYMBOL_OR_SOURCE_UNAVAILABLE"}
	for _, s := range c.AllSources() {
		if s.Supply.URI != n.Node.URI || s.Language != n.Source.LanguageID || int64(s.Supply.DocumentVersion) != n.Source.Version || nativeDigest(s.Supply.Content) != n.Source.ContentSHA256 || s.Encoding != c.Namespace.PositionEncoding {
			continue
		}
		for _, e := range c.Executions {
			if e.Query.Method != "textDocument/documentSymbol" || e.Query.Source != n.Source || e.Result.Outcome != "SUCCESS" || e.Pair == nil {
				continue
			}
			q := qt.Query{OccurrenceID: n.ID, URI: n.Node.URI, Encoding: s.Encoding, DocumentVersion: fmt.Sprint(n.Source.Version), SourceDigest: n.Source.ContentSHA256, SessionID: c.Namespace.SessionID, Generation: c.Namespace.Generation, Line: n.Node.SelectionRange.Start.Line, Character: n.Node.SelectionRange.Start.Character}
			sym, err := qt.SelectDocumentSymbolCandidateV1(q, e.Pair.Result)
			if err != nil {
				continue
			}
			sr := graph.Range{Start: graph.Position(sym.SelectionRange.Start), End: graph.Position(sym.SelectionRange.End)}
			if sr != n.Node.SelectionRange || (sym.SymbolName != n.Node.Name || sym.SymbolKind != n.Node.Kind) && !correspondence.Matches(n.ID, e.ID, sym) {
				continue
			}
			start, end, err := sourceposition.Offsets(s.Supply.Content, s.Encoding, sourceposition.Range{Start: sourceposition.Position(sym.DisplayRange.Start), End: sourceposition.Position(sym.DisplayRange.End)})
			if err != nil || end <= start {
				out.Status = "SOURCE_RANGE_UNAVAILABLE"
				continue
			}
			out.DocumentSymbolExecution = e.ID
			out.Unit = tp.PrivateSourceUnit{Version: tp.PrivateSourceVersion, InputID: n.ID, URI: n.Node.URI, SourceDigest: n.Source.ContentSHA256, Revision: n.Source.ContentSHA256, Privacy: "RETAINED_SUPPLIED_BYTES", Workspace: c.Discovery.Discovery.Workspace, SessionID: c.Namespace.SessionID, Generation: c.Namespace.Generation, DocumentVersion: q.DocumentVersion, PositionEncoding: s.Encoding, SymbolID: sym.SymbolID, DisplayRange: sym.DisplayRange, SelectionRange: sym.SelectionRange, Body: string(s.Supply.Content[start:end]), ClaimCeiling: tp.PrivateSourceCeiling}
			out.Status = "SERVER_REPORTED_DISPLAY_RANGE;ANALYZED_VERSION_UNVERIFIED"
			if sym.DisplayRange == sym.SelectionRange {
				out.Status = "IDENTIFIER_ONLY_DISPLAY;FULL_DEFINITION_CONTEXT_UNAVAILABLE"
			}
			return out
		}
	}
	return out
}
