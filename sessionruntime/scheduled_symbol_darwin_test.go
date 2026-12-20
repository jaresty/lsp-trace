package sessionruntime

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"lsp-trace/internal/acquisition"
	"lsp-trace/internal/lsp"
	"lsp-trace/internal/publication"
	"os"
	"testing"
	"time"
)

func TestScheduledSymbolExchangeSource(t *testing.T) {
	for _, cached := range []bool{false, true} {
		for _, wrong := range []bool{false, true} {
			t.Run(fmt.Sprintf("cached=%t/wrong=%t", cached, wrong), func(t *testing.T) {
				c, _ := suppliedDigestConstruction(t, 1)
				f := c.Members[0]
				p := newMethodReplyPeer(f.URI, nil, nil, nil, json.RawMessage(`[]`))
				defer p.Close()
				c.NewStarter = func() (Starter, error) { return oneChildStarter{p}, nil }
				c.CaptureOwnedMethods = true
				c.FrozenCensusTraffic = true
				c.CaptureCallDirections = PrivateCallsOutgoing
				dir := t.TempDir()
				if e := os.Chmod(dir, 0700); e != nil {
					t.Fatal(e)
				}
				root, e := publication.OpenRoot(dir)
				if e != nil {
					t.Fatal(e)
				}
				defer root.Close()
				store := &censusDocumentWriter{root: root}
				checked := false
				_, e = RunPrivateDiscovery(context.Background(), c, func(ctx context.Context, s *PrivateDiscoverySession) error {
					if e := s.Supply(ctx, f.URI, f.LanguageID); e != nil {
						return e
					}
					if cached {
						if _, e := s.DocumentSymbols(ctx, lsp.DocumentSymbolParams{TextDocument: lsp.TextDocumentIdentifier{URI: f.URI}}); e != nil {
							return e
						}
					}
					reg := &scheduledCensus{s, map[string]censusProbeScope{}}
					ctx = context.WithValue(ctx, scheduledCensusKey{}, reg)
					client := acquisition.WithDocumentSupply(s.FolderSliceClient(), func(ctx context.Context, ac acquisition.AcquisitionContext, l acquisition.Locator) (acquisition.Supply, error) {
						out, e := store.capture(ctx, s, ac, l)
						if e != nil {
							return out, e
						}
						id := acquisition.ScheduledSupplyID(ctx)
						if id != "request-000001" {
							t.Fatalf("unexpected supply %q", id)
						}
						reg.issued[id] = censusProbeScope{store, ac, l.URI, out.LanguageID, store.bindings[len(store.bindings)-1]}
						if wrong {
							l.Symbol = "Y"
							alt, e := store.capture(ctx, s, ac, l)
							if e != nil {
								return alt, e
							}
							if bytes.Equal(out.Observation, alt.Observation) || len(out.Observation) != len(alt.Observation) {
								t.Fatal("not a same-size substitution")
							}
							return alt, nil
						}
						return out, nil
					})
					observe := func() (int, uint64) {
						_, events := p.mark()
						n := 0
						for _, tag := range events {
							if tag == "symbol" {
								n++
							}
						}
						w := s.client.w
						w.mu.Lock()
						defer w.mu.Unlock()
						return n, w.retainedSpend.Slice.MixedSymbols.Hits
					}
					n, h := observe()
					q := acquisition.Request{Context: s.FolderAcquisitionContext(), Mode: acquisition.Slice, Root: acquisition.Target{ID: "root", Locator: acquisition.Locator{URI: f.URI, LanguageID: f.LanguageID, Symbol: "X"}}, Limits: acquisition.Limits{MaxRequests: new(64), MaxNodes: 16, MaxEvidenceBytes: 1 << 20, MaxPathWork: 10000, Timeout: 3 * time.Second, RequestTimeout: time.Second, MaxResponseBytes: 65536, MaxMessages: 4}}
					q, e := q.WithFolderGroupsPrivate(16)
					if e != nil {
						return e
					}
					decl, e := acquisition.NewFrozenQueryDeclarationPrivateV2([]string{f.URI})
					if e != nil {
						return e
					}
					q, e = q.WithFrozenQueryDeclarationPrivateV2(decl)
					if e != nil {
						return e
					}
					owner := PrivateDiscoveryOwnedMethods{s.client.w.ownedMethods}
					ctx = acquisition.WithSymbolOriginal(ctx, owner.SymbolOriginal)
					r, e := acquisition.AcquireFrozenFolderPrivate(ctx, client, q, func(context.Context, acquisition.AcquisitionContext, acquisition.Supply, string, lsp.Position, int, int) (acquisition.DefinitionObservation, error) {
						return acquisition.DefinitionObservation{}, fmt.Errorf("unexpected relation probe")
					})
					if e != nil {
						return e
					}
					if len(r.Requests) != 2 || r.Requests[1].Method != "textDocument/documentSymbol" {
						return fmt.Errorf("unexpected acquisition sequence: %d", len(r.Requests))
					}
					m, j := observe()
					sends, hits := m-n, j-h
					outcome := r.Requests[1].Outcome
					if cached && !wrong {
						rec := r.Requests[1]
						var token string
						if json.Unmarshal(rec.Response, &token) != nil || token == "" {
							t.Fatal("missing owner-issued compact response")
						}
						if acquisition.ValidateResult(r) == nil {
							t.Fatal("compact replay accepted without issuer")
						}
						if err := acquisition.ValidateResultWithSymbolOwner(r, owner.SymbolOriginal); err != nil {
							t.Fatal(err)
						}
						src := owner.state.sources[f.URI]
						authentic := src.Content
						src.Content = bytes.Clone(authentic)
						src.Content[0] ^= 1
						bad := acquisition.ValidateResultWithSymbolOwner(r, owner.SymbolOriginal)
						src.Content = authentic
						if bad == nil {
							t.Fatal("replay accepted replaced owner source")
						}
						t.Logf("retained symbol charge=%d excluding params", rec.EvidenceBytes-len(rec.Params)-1)
					}
					t.Logf("symbol=%s outcome=%s sends=%d hits=%d writer_failed=%t", r.Requests[1].ID, outcome, sends, hits, store.failed)
					checked = true
					if wrong {
						if outcome != "FAILED" || sends != 0 || hits != 0 || !store.failed {
							t.Error("substituted supply progressed")
						}
					} else if outcome != "SUCCESS" || store.failed || cached && (sends != 0 || hits != 1) || !cached && (sends != 1 || hits != 0) {
						t.Error("valid supply did not reach expected exchange")
					}
					return nil
				})
				if e != nil || !checked {
					t.Fatalf("exchange not completed: %v", e)
				}
			})
		}
	}
}
