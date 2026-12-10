package censusacquisition

import (
	"context"
	"reflect"
	"testing"

	"lsp-trace/internal/census"
	"lsp-trace/internal/discoveryfailure"
	"lsp-trace/internal/lsp"
	"lsp-trace/internal/prepareselector"
)

type selectorFixture struct {
	prepare66Client
	items           []lsp.CallHierarchyItem
	cancel          func()
	typed, selected int
}

func (c *selectorFixture) PrepareCallHierarchy(context.Context, lsp.PrepareCallHierarchyParams) ([]lsp.CallHierarchyItem, error) {
	c.typed++
	c.cancel()
	return c.items, c.err
}

type decisionFixture struct{ *selectorFixture }

func (c decisionFixture) PrepareSelectorDecision(_ context.Context, _ lsp.PrepareCallHierarchyParams, match func(lsp.CallHierarchyItem) bool) (prepareselector.Decision, error) {
	c.selected++
	c.cancel()
	if c.err != nil {
		return 0, c.err
	}
	return prepareselector.Decide(c.items, match), nil
}
func TestPrepareSelectorRoutingParity(t *testing.T) {
	file := SourceFile{Path: "a.go", URI: "file:///offline/a.go", LanguageID: "go"}
	r := lsp.Range{Start: lsp.Position{Line: 1, Character: 1}, End: lsp.Position{Line: 1, Character: 2}}
	i := lsp.CallHierarchyItem{Name: "Run", Kind: 12, URI: file.URI, Range: r, SelectionRange: r}
	wrong := i
	wrong.URI += "x"
	rpc := prepare66Typed{discoveryfailure.RPCServer}
	for _, tc := range []struct {
		name   string
		items  []lsp.CallHierarchyItem
		err    error
		cancel bool
		want   census.SymbolDisposition
	}{
		{"none", nil, nil, false, census.SymbolPrepareMissing}, {"match", []lsp.CallHierarchyItem{i}, nil, false, census.SymbolSelected}, {"wrong", []lsp.CallHierarchyItem{wrong}, nil, false, census.SymbolIncomplete}, {"duplicates", []lsp.CallHierarchyItem{i, i}, nil, false, census.SymbolIncomplete}, {"partial-error", []lsp.CallHierarchyItem{i}, rpc, false, census.SymbolPreparationFailed}, {"cancel-error", nil, rpc, true, census.SymbolIncomplete}, {"cancel-success", []lsp.CallHierarchyItem{i}, nil, true, census.SymbolIncomplete}} {
		t.Run(tc.name, func(t *testing.T) {
			var ordinary Discovery
			for _, supported := range []bool{false, true} {
				ctx, cancel := context.WithCancel(context.Background())
				f := &selectorFixture{prepare66Client: prepare66Client{err: tc.err}, items: tc.items, cancel: func() {
					if tc.cancel {
						cancel()
					}
				}}
				var client DiscoveryClient = f
				if supported {
					client = decisionFixture{f}
				}
				d, e := (DiscoveryAdapter{Workspace: "/offline", Files: StaticFiles{file}, Supplier: prepare66Supplier{}, Client: client}).Discover(ctx, SessionIdentity{"offline", 1})
				cancel()
				if e != nil || len(d.Accounting.Symbols) != 1 || d.Accounting.Symbols[0].Disposition != tc.want {
					t.Fatalf("supported=%t symbols=%v error=%v", supported, d.Accounting.Symbols, e)
				}
				if tc.err != nil && (len(d.ProviderFailures) != 1 || d.ProviderFailures[0].PrepareCause != discoveryfailure.RPCServer) {
					t.Fatal("lost producer cause")
				}
				if supported {
					if f.selected != 1 || f.typed != 0 || !reflect.DeepEqual(d, ordinary) {
						t.Fatal("decision routing or discovery parity")
					}
				} else {
					if f.typed != 1 || f.selected != 0 {
						t.Fatal("typed routing")
					}
					ordinary = d
				}
			}
		})
	}
}
