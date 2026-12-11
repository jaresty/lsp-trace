package censusacquisition

import (
	"context"
	"reflect"
	"testing"

	"lsp-trace/internal/census"
	"lsp-trace/internal/lsp"
)

func TestCandidateFirstNoBackfill(t *testing.T) {
	root := t.TempDir()
	f := testSource(root, "a.go")
	g := testSource(root, "b.go")
	a, b, c := sym("A", 12, 1, 0), sym("B", 12, 2, 0), sym("C", 12, 3, 0)
	for _, tc := range []struct {
		name              string
		limit, maxSymbols int
		supported         bool
		calls             int
		lastReason        string
	}{
		{"quota", 2, 0, true, 2, "CANDIDATE_LIMIT"}, {"legacy", 0, 0, true, 3, ""}, {"symbol limit first", 2, 2, true, 2, "SYMBOL_LIMIT"}, {"unsupported", 2, 0, false, 0, "UNSUPPORTED"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := &fakeDiscoveryClient{documentSupported: true, callSupported: tc.supported, symbols: map[string][]lsp.DocumentSymbol{f.URI: {b, a}, g.URI: {c}}, prepare: map[lsp.Position][]lsp.CallHierarchyItem{b.SelectionRange.Start: {item("B", f.URI, 12, 2, 0)}, c.SelectionRange.Start: {item("C", g.URI, 12, 3, 0)}}}
			d, err := (DiscoveryAdapter{Workspace: root, Files: StaticFiles{g, f}, Supplier: &fakeSupplier{}, Client: client, Limits: DiscoveryLimits{MaxPrepareCandidates: tc.limit, MaxSymbols: tc.maxSymbols}}).Discover(context.Background(), SessionIdentity{"ready", 2})
			if err != nil {
				t.Fatal(err)
			}
			positions := []lsp.Position{a.SelectionRange.Start, b.SelectionRange.Start, c.SelectionRange.Start}
			if len(client.prepareRequests) != tc.calls || tc.calls > 0 && !reflect.DeepEqual(client.prepareRequests, positions[:tc.calls]) {
				t.Fatalf("calls: %v", client.prepareRequests)
			}
			rows := d.EnumerationSymbols
			if len(rows) != 3 || rows[2].PrepareReason != tc.lastReason {
				t.Fatalf("rows: %+v", rows)
			}
			if tc.name == "quota" {
				if !d.Complete || len(d.Targets) != 1 || d.Targets[0].CensusOrdinal != rows[1].Ordinal || d.Targets[0].SymbolIdentity != d.SymbolLedger.Entries[1].Identity || rows[0].PrepareOutcome != "QUERIED_NOT_CONFIRMED" || rows[0].PrepareReason != "NO_ITEM" || rows[1].PrepareOutcome != "CONFIRMED" || rows[2].PrepareOutcome != "NOT_QUERIED" || rows[2].Disposition != census.SymbolOmitted || rows[2].SelectionRange != c.SelectionRange || rows[2].FileOrdinal != 1 {
					t.Fatalf("discovery: %+v", d)
				}
			}
		})
	}
}
