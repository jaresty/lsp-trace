package sessionruntime

import (
	"context"
	"encoding/json"
	"fmt"
	"lsp-trace/internal/acquisition"
	"lsp-trace/internal/lsp"
	"testing"
	"time"
)

func TestFrozenPrepareBoundary(t *testing.T) {
	for _, fresh := range []bool{false, true} {
		for _, bad := range []bool{false, true} {
			t.Run(fmt.Sprintf("fresh=%t,bad=%t", fresh, bad), func(t *testing.T) {
				c, _ := suppliedDigestConstruction(t, 1)
				f := c.Members[0]
				raw := json.RawMessage(`[]`)
				if bad {
					raw = json.RawMessage(`[{"name":"M"}]`)
				}
				p := newSelectorReplyPeer(f.URI, nil, raw)
				defer func() { p.Close(); <-p.done }()
				c.NewStarter = func() (Starter, error) { return oneChildStarter{p}, nil }
				c.CaptureOwnedMethods = true
				c.FrozenCensusTraffic = true
				o, e := RunPrivateDiscovery(context.Background(), c, func(ctx context.Context, s *PrivateDiscoverySession) error {
					if e := s.Supply(ctx, f.URI, f.LanguageID); e != nil {
						return e
					}
					params := lsp.PrepareCallHierarchyParams{TextDocument: lsp.TextDocumentIdentifier{URI: f.URI}}
					if _, e := s.FolderDiscoveryPrepare(ctx, params); e != nil {
						return fmt.Errorf("direct decode")
					}
					z := uint32(0)
					ch := z
					if fresh {
						ch++
					}
					q := acquisition.Request{Mode: acquisition.Slice, Context: s.FolderAcquisitionContext(), Root: acquisition.Target{ID: "root", Locator: acquisition.Locator{URI: f.URI, Line: &z, Character: &ch}}, Limits: acquisition.Limits{MaxRequests: new(16), MaxNodes: 16, MaxEvidenceBytes: 1 << 20, MaxPathWork: 10000, Timeout: 3 * time.Second, RequestTimeout: time.Second, MaxResponseBytes: 65536, MaxMessages: 4}}
					g, e := acquisition.Acquire(ctx, s.FolderSliceClient(), q)
					if e != nil {
						return fmt.Errorf("coordinator")
					}
					for _, rec := range g.Requests {
						if rec.Method != "textDocument/prepareCallHierarchy" {
							continue
						}
						_, events := p.mark()
						wantN := 1
						wantH := uint64(1)
						if fresh {
							wantN++
							wantH = 0
						}
						w := s.client.w
						w.mu.Lock()
						hits := w.retainedSpend.Slice.MixedPrepare.Hits
						w.mu.Unlock()
						want := "SUCCESS"
						if bad {
							want = "FAILED"
						}
						diagnostic := acquisition.PrepareDiagnostic{}
						if bad {
							diagnostic.Path = acquisition.PrepareRetained
							if fresh {
								diagnostic.Path = acquisition.PrepareFresh
							}
							diagnostic.FailureStage = "wire_shape"
						}
						if rec.PrepareDiagnostic != diagnostic {
							return fmt.Errorf("prepare diagnostic got %+v want %+v", rec.PrepareDiagnostic, diagnostic)
						}
						if rec.Outcome != want || len(events) != wantN || hits != wantH {
							return fmt.Errorf("outcome=%s sends=%d hits=%d", rec.Outcome, len(events), hits)
						}
						t.Logf("outcome=%s prepare_sends=%d mixed_hits=%d", rec.Outcome, len(events), hits)
						return nil
					}
					return fmt.Errorf("no prepare")
				})
				if e != nil || o.Failed {
					t.Fatalf("window failed: %v", e)
				}
			})
		}
	}
}
