package censusacquisition

import (
	"context"
	"fmt"
	"lsp-trace/internal/lsp"
	"net/url"
	"strings"
	"testing"
)

type unboundedSymbols struct {
	symbols []lsp.DocumentSymbol
	uri     string
}

func (p unboundedSymbols) SupportsDocumentSymbols() bool { return true }
func (p unboundedSymbols) SupportsCallHierarchy() bool   { return true }
func (p unboundedSymbols) DocumentSymbols(context.Context, lsp.DocumentSymbolParams) ([]lsp.DocumentSymbol, error) {
	return p.symbols, nil
}
func (p unboundedSymbols) PrepareCallHierarchy(_ context.Context, q lsp.PrepareCallHierarchyParams) ([]lsp.CallHierarchyItem, error) {
	s := p.symbols[q.Position.Line]
	return []lsp.CallHierarchyItem{{Name: s.Name, Kind: s.Kind, URI: p.uri, Range: s.Range, SelectionRange: s.SelectionRange}}, nil
}
func (p unboundedSymbols) Supply(context.Context, SourceFile) error { return nil }
func TestUnboundedDiscoveryTargets(t *testing.T) {
	dir := t.TempDir()
	uri := (&url.URL{Scheme: "file", Path: dir + "/main.go"}).String()
	p := unboundedSymbols{uri: uri}
	for i := 0; i < 10001; i++ {
		r := lsp.Range{Start: lsp.Position{Line: uint32(i)}, End: lsp.Position{Line: uint32(i), Character: 1}}
		p.symbols = append(p.symbols, lsp.DocumentSymbol{Name: fmt.Sprintf("F%d", i), Kind: 12, Range: r, SelectionRange: r})
	}
	a := DiscoveryAdapter{Workspace: dir, Files: StaticFiles{{Path: "main.go", URI: uri, LanguageID: "go"}}, Client: p, Supplier: p}
	got, err := a.DiscoverUnbounded(context.Background(), SessionIdentity{SessionID: "s", Generation: 1})
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Targets) != 10001 || !got.Complete {
		t.Fatalf("targets=%d complete=%v", len(got.Targets), got.Complete)
	}
	if err := got.Accounting.Validate(); err != nil {
		t.Fatal(err)
	}
}
func TestUnboundedSymbolFlatten(t *testing.T) {
	for _, name := range []string{"nodes", "bytes", "depth"} {
		t.Run(name, func(t *testing.T) {
			var in []lsp.DocumentSymbol
			want := 1
			switch name {
			case "nodes":
				in = make([]lsp.DocumentSymbol, 100001)
				want = len(in)
			case "bytes":
				in = []lsp.DocumentSymbol{{Name: strings.Repeat("x", (1<<20)+1)}}
			case "depth":
				in = []lsp.DocumentSymbol{{Name: "leaf"}}
				for i := 0; i < 65; i++ {
					in = []lsp.DocumentSymbol{{Children: in}}
				}
				want = 66
			}
			got, boundary := flattenDocumentSymbolsBounded(in, 0, 0, 0)
			if boundary != "" || len(got) != want {
				t.Fatalf("count=%d want=%d boundary=%s", len(got), want, boundary)
			}
		})
	}
}
