package censusacquisition

import (
	"bytes"
	"context"
	"lsp-trace/internal/lsp"
	"reflect"
	"runtime"
	"testing"
)

// Synthetic replay inputs only: no provider, filesystem or producer qualification.
func TestRetainedDiscoveryPortability(t *testing.T) {
	var seed, batch []byte
	for _, tc := range []struct{ root, uri string }{{"/synthetic", "file:///synthetic/sub/a.go"}, {`C:\synthetic`, "file:///C:/synthetic/sub/a.go"}} {
		file := SourceFile{Path: "sub/a.go", URI: tc.uri, LanguageID: "go"}
		symbol := sym("Run", 12, 3, 5)
		client := &fakeDiscoveryClient{documentSupported: true, callSupported: true, symbols: map[string][]lsp.DocumentSymbol{file.URI: {symbol}}, prepare: map[lsp.Position][]lsp.CallHierarchyItem{symbol.SelectionRange.Start: {item("Run", file.URI, 12, 3, 5)}}}
		supplier := &fakeSupplier{}
		a := DiscoveryAdapter{Workspace: tc.root, Files: StaticFiles{file}, Supplier: supplier, Client: client}
		session := SessionIdentity{"synthetic", 1}
		got, err := a.discoverRetained(context.Background(), session)
		if err != nil || !got.Complete || len(got.Targets) != 1 {
			t.Fatalf("retained discovery %q: %+v %v", tc.root, got, err)
		}
		if got.Workspace != tc.root || got.Targets[0].URI != tc.uri || got.Targets[0].SymbolIdentity != "sub/a.go#3:5:12:Run:0" {
			t.Fatal("source identity rewritten")
		}
		selected, err := SelectedSourceFiles(tc.root, []SourceFile{file}, Filters{})
		if err != nil || !reflect.DeepEqual(selected, []SourceFile{file}) {
			t.Fatalf("metadata selection: %v", err)
		}
		planned, _, err := planWorkspace(session, got, nil)
		if err != nil || len(planned) != 1 {
			t.Fatalf("retained planning: %v", err)
		}
		if seed == nil {
			seed = bytes.Clone(got.Targets[0].CanonicalSeedV2)
			batch = bytes.Clone(planned[0].CanonicalSeedsV2)
		} else if !bytes.Equal(seed, got.Targets[0].CanonicalSeedV2) || !bytes.Equal(batch, planned[0].CanonicalSeedsV2) {
			t.Fatal("cross-origin seed byte drift")
		}
		again, err := a.discoverRetained(context.Background(), session)
		if err != nil || !reflect.DeepEqual(got, again) {
			t.Fatal("replay changed")
		}
		foreign := runtime.GOOS == "windows" && tc.root[0] == '/' || runtime.GOOS != "windows" && tc.root[0] != '/'
		if foreign {
			supplier.calls = nil
			client.documentRequests = nil
			client.prepareRequests = nil
			if _, err := a.Discover(context.Background(), session); err == nil {
				t.Fatal("live discovery admitted foreign root")
			}
			if _, err := a.DiscoverUnbounded(context.Background(), session); err == nil {
				t.Fatal("live unbounded discovery admitted foreign root")
			}
			if len(supplier.calls) != 0 || len(client.documentRequests) != 0 || len(client.prepareRequests) != 0 {
				t.Fatal("foreign live call reached supplier/provider")
			}
		}
	}
}
