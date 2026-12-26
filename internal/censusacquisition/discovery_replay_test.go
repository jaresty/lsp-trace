package censusacquisition

import (
	"context"
	"encoding/json"
	"path/filepath"
	"reflect"
	"testing"

	"lsp-trace/internal/fileuri"
	"lsp-trace/internal/jsonrpc"
	"lsp-trace/internal/lsp"
)

func retainedDiscoveryFixture(t *testing.T, root, uri string) RetainedDiscovery {
	t.Helper()
	f := SourceFile{Path: "sub/a.go", URI: uri, LanguageID: "go"}
	symbol := sym("Run", 12, 3, 5)
	encode := func(v any) []byte {
		raw, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	return RetainedDiscovery{Workspace: root, Session: SessionIdentity{"retained", 1}, Files: []SourceFile{f}, Sources: []SourceFile{f}, Observations: []RetainedDiscoveryObservation{
		{Method: "textDocument/documentSymbol", Params: encode(lsp.DocumentSymbolParams{TextDocument: lsp.TextDocumentIdentifier{URI: uri}}), Result: encode([]lsp.DocumentSymbol{symbol})},
		{Method: "textDocument/prepareCallHierarchy", Params: encode(lsp.PrepareCallHierarchyParams{TextDocument: lsp.TextDocumentIdentifier{URI: uri}, Position: symbol.SelectionRange.Start}), Result: encode([]lsp.CallHierarchyItem{item("Run", uri, 12, 3, 5)})},
	}}
}

func TestRetainedDataDiscoveryReplay(t *testing.T) {
	for _, tc := range []struct{ root, uri string }{{"/retained", "file:///retained/sub/a.go"}, {`C:\retained`, "file:///C:/retained/sub/a.go"}} {
		t.Run(tc.root, func(t *testing.T) {
			data := retainedDiscoveryFixture(t, tc.root, tc.uri)
			before, _ := json.Marshal(data)
			got, err := ReplayDiscovery(data)
			if err != nil || !got.Complete || len(got.Targets) != 1 || got.Workspace != tc.root || got.Targets[0].URI != tc.uri {
				t.Fatalf("portable retained discovery: %+v %v", got, err)
			}
			again, err := ReplayDiscovery(data)
			after, _ := json.Marshal(data)
			if err != nil || !reflect.DeepEqual(got, again) || string(before) != string(after) {
				t.Fatal("replay mutated retained identity/data", err)
			}
			for _, name := range []string{"bad-root", "escape", "source", "namespace", "params", "order", "extra", "missing", "payload"} {
				t.Run(name, func(t *testing.T) {
					d := retainedDiscoveryFixture(t, tc.root, tc.uri)
					switch name {
					case "bad-root":
						d.Workspace += "/../other"
					case "escape":
						d.Files[0].URI = "file:///outside/sub/a.go"
					case "source":
						d.Sources[0].Path = "other.go"
					case "namespace":
						d.Session.Generation = 0
					case "params":
						d.Observations[0].Params = []byte(`{"textDocument":{"uri":"file:///outside/a.go"}}`)
					case "order":
						d.Observations[0], d.Observations[1] = d.Observations[1], d.Observations[0]
					case "extra":
						d.Observations = append(d.Observations, d.Observations[1])
					case "missing":
						d.Observations = d.Observations[:1]
					case "payload":
						d.Observations[0].Result = []byte(`{"invalid":true}`)
					}
					if _, err := ReplayDiscovery(d); err == nil {
						t.Fatal("invalid retained data admitted")
					}
				})
			}
			t.Run("provider-failure", func(t *testing.T) {
				d := retainedDiscoveryFixture(t, tc.root, tc.uri)
				code := -32601
				d.Observations = d.Observations[:1]
				d.Observations[0].Error = "controlled unavailable"
				d.Observations[0].ErrorCode = &code
				d.Observations[0].Result = nil
				got, err := ReplayDiscovery(d)
				if err != nil || got.Complete || len(got.Targets) != 0 {
					t.Fatal("failure outcome lost", err, got)
				}
				client := &fakeDiscoveryClient{documentSupported: true, callSupported: true, documentErrors: map[string]error{tc.uri: &jsonrpc.Error{Code: code, Message: "controlled unavailable"}}}
				want, err := (DiscoveryAdapter{unbounded: true, Workspace: tc.root, Files: StaticFiles(d.Files), Supplier: &fakeSupplier{}, Client: client}).discoverRetained(context.Background(), d.Session)
				if err != nil || !reflect.DeepEqual(got, want) {
					t.Fatal("failure ledger changed", err)
				}
			})
		})
	}
}

type liveReplaySentinel struct{ calls int }

func (s *liveReplaySentinel) Supply(context.Context, SourceFile) error { s.calls++; return nil }
func (s *liveReplaySentinel) SupportsDocumentSymbols() bool            { s.calls++; return true }
func (s *liveReplaySentinel) SupportsCallHierarchy() bool              { s.calls++; return true }
func (s *liveReplaySentinel) DocumentSymbols(context.Context, lsp.DocumentSymbolParams) ([]lsp.DocumentSymbol, error) {
	s.calls++
	return nil, nil
}
func (s *liveReplaySentinel) PrepareCallHierarchy(context.Context, lsp.PrepareCallHierarchyParams) ([]lsp.CallHierarchyItem, error) {
	s.calls++
	return nil, nil
}
func TestLiveDiscoveryRejectsRetainedOnlyRoots(t *testing.T) {
	roots := []string{"relative", ""}
	for _, root := range []string{"/retained", `C:\retained`} {
		if !filepath.IsAbs(root) || filepath.Clean(root) != root {
			roots = append(roots, root)
		}
	}
	if len(roots) < 3 {
		t.Fatal("no foreign root witness")
	}
	for _, root := range roots {
		t.Run(root, func(t *testing.T) {
			sentinel := &liveReplaySentinel{}
			key, _ := fileuri.RetainedRoot(root)
			files := StaticFiles{{Path: "a.go", URI: "file://" + key + "/a.go", LanguageID: "go"}}
			adapter := DiscoveryAdapter{Workspace: root, Files: files, Supplier: sentinel, Client: sentinel}
			for _, discover := range []func(context.Context, SessionIdentity) (Discovery, error){adapter.Discover, adapter.DiscoverUnbounded} {
				if _, err := discover(context.Background(), SessionIdentity{"live", 1}); err == nil || sentinel.calls != 0 {
					t.Fatalf("live gate reached supplier/client: root=%q calls=%d err=%v", root, sentinel.calls, err)
				}
			}
		})
	}
}
