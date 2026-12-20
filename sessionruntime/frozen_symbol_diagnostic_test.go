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

func TestFrozenSymbolRetainedReserve(t *testing.T) {
	for _, tc := range []struct {
		name        string
		max         int
		work, after uint64
		ok, failed  bool
		want        acquisition.RetainedRefusal
	}{
		{"exact-size-and-work", 12, 13, 0, true, false, acquisition.RetainedRefusal{}},
		{"short-size-before-short-work", 11, 12, 12, false, false, acquisition.RetainedRefusal{Reason: acquisition.RetainedSize, Requested: 12, Available: 11}},
		{"exact-size-short-work", 12, 12, 12, false, true, acquisition.RetainedRefusal{Reason: acquisition.RetainedWorkReserve, Requested: 13, Available: 12}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := privateDiscoveryWindow{ctx: context.Background(), frozenCensusTraffic: true}
			w.remaining.Work = tc.work
			var d acquisition.RetainedRefusal
			ok := w.reserveRetainedResultLocked(12, acquisition.WireRequest{MaxBytes: tc.max, RetainedRefusal: &d})
			if ok != tc.ok || w.remaining.Work != tc.after || w.failed != tc.failed || d != tc.want {
				t.Fatalf("ok=%v work=%d failed=%v diagnostic=%+v", ok, w.remaining.Work, w.failed, d)
			}
		})
	}
}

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
					q := acquisition.Request{Mode: acquisition.Slice, Context: s.FolderAcquisitionContext(), Root: acquisition.Target{ID: "root", Locator: acquisition.Locator{URI: f.URI, Symbol: "M"}}, Limits: acquisition.Limits{MaxRequests: new(16), MaxNodes: 16, MaxEvidenceBytes: 1 << 20, MaxPathWork: 10000, Timeout: 3 * time.Second, RequestTimeout: time.Second, MaxResponseBytes: 65536, MaxMessages: 4}}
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
