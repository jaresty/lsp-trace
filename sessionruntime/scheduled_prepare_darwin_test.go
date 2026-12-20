package sessionruntime

import (
	"context"
	"encoding/json"
	"fmt"
	"lsp-trace/internal/acquisition"
	syntax "lsp-trace/internal/adr0011methodsyntax"
	"lsp-trace/internal/lsp"
	"lsp-trace/internal/publication"
	"os"
	"testing"
	"time"
)

type measuredPrepareClient struct {
	acquisition.Client
	measure func(context.Context, lsp.PrepareCallHierarchyParams) ([]lsp.CallHierarchyItem, error)
}

func (c measuredPrepareClient) PrepareCallHierarchy(ctx context.Context, p lsp.PrepareCallHierarchyParams) ([]lsp.CallHierarchyItem, error) {
	return c.measure(ctx, p)
}

func TestScheduledDefinitionPrepareRequest(t *testing.T) {
	for _, cached := range []bool{false, true} {
		for _, mode := range []string{"funded", "wrong-id", "wrong-ref", "one-short"} {
			if !t.Run(fmt.Sprintf("%s/cached=%t", mode, cached), func(t *testing.T) {
				c, _ := suppliedDigestConstruction(t, 1)
				f := c.Members[0]
				p := newPositionReplyPeer(f.URI, nil, nil, func(pos lsp.Position) lsp.CallHierarchyItem {
					end := pos
					end.Character++
					r := lsp.Range{Start: pos, End: end}
					return lsp.CallHierarchyItem{URI: f.URI, Kind: 12, Name: fmt.Sprintf("symbol%d", pos.Character), Range: r, SelectionRange: r}
				})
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
				seen := 0
				_, err := RunPrivateDiscovery(context.Background(), c, func(ctx context.Context, s *PrivateDiscoverySession) error {
					if e := s.Supply(ctx, f.URI, f.LanguageID); e != nil {
						return e
					}
					if cached {
						items, e := s.FolderDiscoveryPrepare(ctx, lsp.PrepareCallHierarchyParams{TextDocument: lsp.TextDocumentIdentifier{URI: f.URI}, Position: lsp.Position{Character: 2}})
						if e != nil || len(items) != 1 || items[0].Name != "symbol2" {
							return fmt.Errorf("cache seed failed: %v", e)
						}
					}
					reg := &scheduledCensus{s, map[string]censusProbeScope{}}
					ctx = context.WithValue(ctx, scheduledCensusKey{}, reg)
					base := s.FolderSliceClient()
					w := s.client.w
					observe := func() (int, uint64, bool) {
						_, events := p.mark()
						w.mu.Lock()
						defer w.mu.Unlock()
						sends := 0
						for _, tag := range events {
							if tag == "prep:symbol2" {
								sends++
							}
						}
						return sends, w.retainedSpend.Slice.MixedPrepare.Hits, w.failed
					}
					client := measuredPrepareClient{base, func(ctx context.Context, q lsp.PrepareCallHierarchyParams) ([]lsp.CallHierarchyItem, error) {
						sup, bound := acquisition.DefinitionPrepareSource(ctx)
						if !bound {
							return base.PrepareCallHierarchy(ctx, q)
						}
						seen++
						id := acquisition.ScheduledSupplyID(ctx)
						scope, ok := reg.issued[id]
						if !ok || id == "" || q.Position.Character != 2 {
							t.Fatalf("unattributed prepare id=%q pos=%v", id, q.Position)
						}
						switch mode {
						case "wrong-id":
							delete(reg.issued, id)
							reg.issued[id+"-other"] = scope
						case "wrong-ref":
							var ref censusRequestV1
							if e := json.Unmarshal(sup.Observation, &ref); e != nil {
								t.Fatal(e)
							}
							v := uint32(7)
							ref.Locator.Character = &v
							alt, e := store.capture(ctx, s, scope.request, ref.Locator)
							if e != nil || len(alt.Observation) != len(sup.Observation) || string(alt.Observation) == string(sup.Observation) {
								t.Fatalf("alternative ref: %v", e)
							}
							copy(sup.Observation, alt.Observation)
						case "one-short":
							raw, _ := json.Marshal(q)
							parse := 16*(len(raw)+1) + (len(raw)+64)*len(s.members)
							w.mu.Lock()
							w.remaining.Work = uint64(parse + 8*len(sup.Observation) + 64*len(store.bindings) - 1)
							w.mu.Unlock()
						}
						n, h, _ := observe()
						res, e := base.PrepareCallHierarchy(ctx, q)
						m, j, failed := observe()
						t.Logf("id=%s pos=%v sends=%d hits=%d results=%d window_failed=%t writer_failed=%t err=%v", id, q.Position, m-n, j-h, len(res), failed, store.failed, e)
						if mode == "funded" {
							wantSends, wantHits := 1, uint64(0)
							if cached {
								wantSends, wantHits = 0, 1
							}
							if e != nil || m-n != wantSends || j-h != wantHits || len(res) != 1 || res[0].Name != "symbol2" || failed || store.failed {
								t.Error("funded prepare did not return unique target")
							}
						} else if e == nil || m != n || j != h || len(res) != 0 || failed != (mode == "one-short") || store.failed != (mode != "wrong-id") {
							t.Error("rejected prepare progressed")
						}
						return res, e
					}}
					wrapped := acquisition.WithDocumentSupply(client, func(ctx context.Context, ac acquisition.AcquisitionContext, l acquisition.Locator) (acquisition.Supply, error) {
						id := acquisition.ScheduledSupplyID(ctx)
						out, e := store.capture(ctx, s, ac, l)
						if e == nil {
							reg.issued[id] = censusProbeScope{store, ac, l.URI, out.LanguageID, store.bindings[len(store.bindings)-1]}
						}
						return out, e
					})
					z := uint32(0)
					q := acquisition.Request{Context: s.FolderAcquisitionContext(), Mode: acquisition.Slice, Root: acquisition.Target{ID: "root", DownDepth: 1, Locator: acquisition.Locator{URI: f.URI, LanguageID: f.LanguageID, Line: &z, Character: &z}}, Limits: acquisition.Limits{MaxRequests: new(64), MaxNodes: 16, MaxEvidenceBytes: 1 << 20, MaxPathWork: 10000, Timeout: 3 * time.Second, RequestTimeout: time.Second, MaxResponseBytes: 65536, MaxMessages: 4}}
					q, e = q.WithFolderGroupsPrivate(16)
					if e != nil {
						return e
					}
					d, e := acquisition.NewFrozenQueryDeclarationPrivateV2([]string{f.URI})
					if e != nil {
						return e
					}
					q, e = q.WithFrozenQueryDeclarationPrivateV2(d)
					if e != nil {
						return e
					}
					r, e := acquisition.AcquireFrozenFolderPrivate(ctx, wrapped, q, func(ctx context.Context, ac acquisition.AcquisitionContext, sup acquisition.Supply, method string, pos lsp.Position, b, m int) (acquisition.DefinitionObservation, error) {
						raw, _ := json.Marshal([]any{map[string]any{"uri": f.URI, "range": lsp.Range{Start: lsp.Position{Character: 2}, End: lsp.Position{Character: 3}}}})
						loc, fail := syntax.ParseRaw(method, raw, b)
						if fail != nil {
							return acquisition.DefinitionObservation{}, fmt.Errorf("parse: %v", fail)
						}
						pair, _ := json.Marshal(struct{ ResultBase64 []byte }{raw})
						return acquisition.DefinitionObservation{Pair: pair, Locations: loc}, nil
					})
					if seen != 1 {
						return fmt.Errorf("attribution: bound prepares=%d acquire=%v records=%+v", seen, e, r.Requests)
					}
					if (len(r.Definitions) > 0) != (mode == "funded") {
						t.Errorf("binding progress: definitions=%d acquire=%v", len(r.Definitions), e)
					}
					return nil
				})
				if seen != 1 || err != nil && mode != "one-short" {
					t.Fatalf("attempts=%d window=%v", seen, err)
				}
			}) {
				return
			}
		}
	}
}
