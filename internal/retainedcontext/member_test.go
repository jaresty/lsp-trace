package retainedcontext

import (
	"encoding/json"
	"testing"

	census "lsp-trace/internal/censusacquisition"
	"lsp-trace/internal/graph"
	"lsp-trace/internal/lsp"
	wa "lsp-trace/internal/workspaceacquisition"
)

func TestRetainedMemberExactUTF8AndSourceBinding(t *testing.T) {
	const body = "func É() { /* 😀 */ }\n"
	const uri = "file:///controlled/member.go"
	display := lsp.Range{Start: lsp.Position{}, End: lsp.Position{Line: 1}}
	selection := lsp.Range{Start: lsp.Position{Character: 5}, End: lsp.Position{Character: 6}}
	raw, err := json.Marshal([]lsp.DocumentSymbol{{Name: "É", Kind: 12, Range: display, SelectionRange: selection}})
	if err != nil {
		t.Fatal(err)
	}
	src := wa.SourceIdentity{URI: uri, LanguageID: "go", Version: 1, ContentSHA256: nativeDigest([]byte(body))}
	n := census.MixedGroupingNode{ID: "endpoint", Source: src, Node: graph.NewNode(graph.Item{Name: "É", Kind: 12, URI: uri, Range: graph.Range{Start: graph.Position(display.Start), End: graph.Position(display.End)}, SelectionRange: graph.Range{Start: graph.Position(selection.Start), End: graph.Position(selection.End)}})}
	collection := func() census.MixedCollection {
		return census.MixedCollection{Namespace: wa.Namespace{SessionID: "controlled", Generation: 1, PositionEncoding: "utf-16"}, Discovery: census.WorkspaceDiscoveryObservation{Discovery: census.Discovery{Workspace: "/controlled"}, Sources: []census.WorkspaceSourceObservation{{Language: "go", Encoding: "utf-16", Supply: census.WorkspaceSupplyEvidence{URI: uri, DocumentVersion: 1, Content: []byte(body)}}}}, Executions: []census.MixedExecution{{ID: "document-symbol", Query: wa.QueryIdentity{Source: src, Method: "textDocument/documentSymbol"}, Result: census.MixedResultMeta{Outcome: "SUCCESS"}, Pair: &census.WorkspaceNativePair{Result: raw}}}}
	}
	got := RetainedInventoryMember(collection(), n, census.RetainedSelectedRootCorrespondence{})
	if got.Unit.Body != body || got.DocumentSymbolExecution != "document-symbol" || got.Unit.SourceDigest != src.ContentSHA256 {
		t.Fatalf("source selection lost exact UTF-8 bytes or binding: %+v", got)
	}
	for _, tc := range []struct {
		name   string
		change func(*census.MixedCollection)
	}{
		{"source bytes", func(c *census.MixedCollection) { c.Discovery.Sources[0].Supply.Content = []byte("different") }},
		{"source version", func(c *census.MixedCollection) { c.Discovery.Sources[0].Supply.DocumentVersion++ }},
		{"encoding", func(c *census.MixedCollection) { c.Discovery.Sources[0].Encoding = "utf-8" }},
		{"query source", func(c *census.MixedCollection) { c.Executions[0].Query.Source.URI = "file:///other.go" }},
		{"unavailable", func(c *census.MixedCollection) { c.Executions[0].Result.Outcome = "UNAVAILABLE" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := collection()
			tc.change(&c)
			if got := RetainedInventoryMember(c, n, census.RetainedSelectedRootCorrespondence{}); got.Unit.Body != "" {
				t.Fatal("unbound source admitted")
			}
		})
	}
}
