package sessionruntime

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"testing"
	"time"

	"lsp-trace/internal/acquisition"
	syntax "lsp-trace/internal/adr0011methodsyntax"
	"lsp-trace/internal/lsp"
	"lsp-trace/internal/lspwire"
)

// This pipe peer performs no provider or network I/O. One selected root fans out
// to 520 children so the real scheduler, not an injected usage counter, crosses 1000.
func countFolderPeer(uri string) (*discoveryPipeChild, <-chan int) {
	in, wi := io.Pipe()
	out, wo := io.Pipe()
	p := &discoveryPipeChild{input: in, stdin: wi, stdout: out, output: wo}
	done := make(chan int, 1)
	item := func(i int) lsp.CallHierarchyItem {
		r := lsp.Range{Start: lsp.Position{Line: uint32(i)}, End: lsp.Position{Line: uint32(i), Character: 1}}
		return lsp.CallHierarchyItem{Name: fmt.Sprintf("f%d", i), Kind: 12, URI: uri, Range: r, SelectionRange: r}
	}
	go func() {
		count := 0
		defer func() { done <- count; close(done) }()
		rd := lspwire.NewReader(in, lspwire.DefaultLimits())
		wr := lspwire.NewWriter(wo, lspwire.DefaultLimits())
		for {
			q, e := rd.Read()
			if e != nil || q.Method == "exit" {
				return
			}
			if len(q.ID) == 0 {
				continue
			}
			var v any = []any{}
			switch q.Method {
			case "initialize":
				v = map[string]any{"capabilities": map[string]bool{"documentSymbolProvider": true, "callHierarchyProvider": true, "definitionProvider": true, "referencesProvider": true}}
			case "textDocument/prepareCallHierarchy":
				v = []lsp.CallHierarchyItem{item(0)}
				count++
			case "textDocument/documentSymbol", "textDocument/definition", "textDocument/references":
				count++
			case "callHierarchy/outgoingCalls":
				count++
				var params struct{ Item lsp.CallHierarchyItem }
				if json.Unmarshal(q.Params, &params) != nil {
					return
				}
				if params.Item.Name == "f0" {
					edges := make([]lsp.CallHierarchyOutgoingCall, 520)
					for i := range edges {
						edges[i] = lsp.CallHierarchyOutgoingCall{To: item(i + 1), FromRanges: []lsp.Range{item(0).Range}}
					}
					v = edges
				}
			case "callHierarchy/incomingCalls":
				count++
			}
			raw, _ := json.Marshal(v)
			if wr.Write(lspwire.Message{JSONRPC: lspwire.Version, ID: q.ID, Result: raw}) != nil {
				return
			}
		}
	}()
	return p, done
}

func TestFrozenFolderOwnerRequestCountOffline(t *testing.T) {
	c, _ := suppliedDigestConstruction(t, 1)
	f := c.Members[0]
	p, done := countFolderPeer(f.URI)
	defer p.Close()
	c.NewStarter = func() (Starter, error) { return oneChildStarter{p}, nil }
	c.FrozenCensusTraffic = true
	c.CaptureOwnedMethods, c.IndexedOrdinaryAckWait, c.PartitionOnlyRecovery = true, true, true
	c.CaptureCallDirections = PrivateCallsOutgoing
	c.FolderDepths = FolderMixedDepths{Enabled: true, Down: 3}
	c.Limits.RetainedBytes, c.Limits.Work = 512<<20, 1<<32
	c.Limits.Requests, c.Limits.Messages = 128, 256
	o, err := RunPrivateDiscovery(context.Background(), c, func(ctx context.Context, s *PrivateDiscoverySession) error {
		if e := s.Supply(ctx, f.URI, f.LanguageID); e != nil {
			return e
		}
		z := uint32(0)
		q := acquisition.Request{Context: s.FolderAcquisitionContext(), Mode: acquisition.Slice, Root: acquisition.Target{ID: "root", Locator: acquisition.Locator{URI: f.URI, LanguageID: f.LanguageID, Line: &z, Character: &z}, DownDepth: 3}, Limits: acquisition.Limits{MaxNodes: 600, MaxEvidenceBytes: 32 << 20, MaxPathWork: 10000, Timeout: 30 * time.Second, RequestTimeout: time.Second, MaxResponseBytes: 1 << 20, MaxMessages: 64}}
		return s.RunFolderMixed(ctx, q, func(_ context.Context, _ acquisition.AcquisitionContext, _ acquisition.Supply, method string, _ lsp.Position, _, _ int) (acquisition.DefinitionObservation, error) {
			raw := []byte(`[]`)
			locations, failure := syntax.ParseRaw(method, raw, 1000)
			if failure != nil {
				return acquisition.DefinitionObservation{}, fmt.Errorf("parse: %v", failure)
			}
			pair, e := json.Marshal(struct{ ResultBase64 []byte }{raw})
			return acquisition.DefinitionObservation{Pair: pair, Locations: locations}, e
		})
	})
	p.Close()
	wire := <-done
	if err != nil {
		t.Fatal(err)
	}
	r, ok := o.OwnedMethods.TakeFolderMixed()
	if !ok {
		t.Fatal("missing owned result")
	}
	if r.Usage.Requests <= 1000 {
		for _, rec := range r.Requests {
			if rec.Outcome != "SUCCESS" {
				t.Logf("blocked %s %s: %s", rec.Method, rec.Outcome, rec.Reason)
			}
		}
		t.Fatalf("owner attempts=%d wire=%d; want >1000", r.Usage.Requests, wire)
	}
	if err := acquisition.ValidateResult(r); err != nil {
		t.Fatalf("owner replay: %v", err)
	}
	if _, ok := o.OwnedMethods.TakeFolderMixed(); ok {
		t.Fatal("spent owner replayed")
	}
	t.Logf("owner attempts=%d fake wire requests=%d", r.Usage.Requests, wire)
}
