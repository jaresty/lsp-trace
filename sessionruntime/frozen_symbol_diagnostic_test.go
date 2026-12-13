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

func TestFrozenSymbolBoundary(t *testing.T) {
	for _, retained := range []bool{false, true} {
		for _, bad := range []bool{false, true} {
			t.Run(fmt.Sprintf("retained=%t/bad=%t", retained, bad), func(t *testing.T) {
				c, _ := suppliedDigestConstruction(t, 1)
				f := c.Members[0]
				raw := json.RawMessage(`[]`)
				if bad {
					raw = json.RawMessage(`[{"name":"M","kind":12}]`)
				}
				peer := newMethodReplyPeer(f.URI, nil, nil, nil, raw)
				defer func() { peer.Close(); <-peer.done }()
				c.NewStarter = func() (Starter, error) { return oneChildStarter{peer}, nil }
				c.CaptureOwnedMethods = true
				c.FrozenCensusTraffic = true
				_, err := RunPrivateDiscovery(context.Background(), c, func(ctx context.Context, s *PrivateDiscoverySession) error {
					if err := s.Supply(ctx, f.URI, f.LanguageID); err != nil {
						return err
					}
					if retained {
						_, e := s.DocumentSymbols(ctx, lsp.DocumentSymbolParams{TextDocument: lsp.TextDocumentIdentifier{URI: f.URI}})
						if e != nil {
							return fmt.Errorf("initial symbol: %w", e)
						}
					}
					q := acquisition.Request{Mode: acquisition.Slice, Context: s.FolderAcquisitionContext(), Root: acquisition.Target{ID: "root", Locator: acquisition.Locator{URI: f.URI, Symbol: "M"}}, Limits: acquisition.Limits{MaxRequests: 16, MaxNodes: 16, MaxEvidenceBytes: 1 << 20, MaxPathWork: 10000, Timeout: 3 * time.Second, RequestTimeout: time.Second, MaxResponseBytes: 65536, MaxMessages: 4}}
					g, e := acquisition.Acquire(ctx, s.FolderSliceClient(), q)
					if e != nil {
						return e
					}
					for _, r := range g.Requests {
						if r.Method != "textDocument/documentSymbol" {
							continue
						}
						want := acquisition.PrepareDiagnostic{}
						outcome := "SUCCESS"
						if bad {
							outcome = "FAILED"
							want.FailureStage = "wire_shape"
							want.Path = acquisition.PrepareFresh
							if retained {
								want.Path = acquisition.PrepareRetained
							}
						}
						_, events := peer.mark()
						if len(events) != 1 || r.Outcome != outcome || r.PrepareDiagnostic != want {
							return fmt.Errorf("sends=%v record=%s diagnostic=%+v want=%+v", events, r.Outcome, r.PrepareDiagnostic, want)
						}
						t.Logf("sends=%d outcome=%s path=%s stage=%s", len(events), r.Outcome, r.Path, r.FailureStage)
						return nil
					}
					return fmt.Errorf("no symbol record")
				})
				if err != nil {
					t.Fatal(err)
				}
			})
		}
	}
}
