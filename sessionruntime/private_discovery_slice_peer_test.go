package sessionruntime

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"reflect"
	"sync"
	"testing"
	"time"

	"lsp-trace/internal/acquisition"
	"lsp-trace/internal/discoveryfailure"
	"lsp-trace/internal/lsp"
	"lsp-trace/internal/lspwire"
	"lsp-trace/internal/prepareselector"
)

// Capture accepted stdin bytes, including a partial frame; decoded peer events alone cannot prove no write.
type slicePeer struct {
	*discoveryPipeChild
	mu        sync.Mutex
	bytes     int
	events    []string
	originals []struct {
		q      lspwire.Message
		result json.RawMessage
	}
	done chan struct{}
}
type slicePeerInput struct{ p *slicePeer }

func (i slicePeerInput) Write(b []byte) (int, error) {
	n, e := i.p.stdin.Write(b)
	i.p.mu.Lock()
	i.p.bytes += n
	i.p.mu.Unlock()
	return n, e
}
func (i slicePeerInput) Close() error      { return i.p.stdin.Close() }
func (p *slicePeer) Stdin() io.WriteCloser { return slicePeerInput{p} }
func (p *slicePeer) mark() (int, []string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.bytes, append([]string(nil), p.events...)
}
func newSlicePeer(uri string) *slicePeer { return newSlicePeerWithReplyGate(uri, nil) }
func newSlicePeerWithReplyGate(uri string, beforeReply func(string)) *slicePeer {
	return newSelectorReplyPeer(uri, beforeReply, nil)
}
func newSelectorReplyPeer(uri string, beforeReply func(string), prepare json.RawMessage) *slicePeer {
	return newPositionReplyPeer(uri, beforeReply, prepare, nil)
}
func newPositionReplyPeer(uri string, beforeReply func(string), prepare json.RawMessage, at func(lsp.Position) lsp.CallHierarchyItem) *slicePeer {
	return newMethodReplyPeer(uri, beforeReply, prepare, at, nil)
}

func newMethodReplyPeer(uri string, beforeReply func(string), prepare json.RawMessage, at func(lsp.Position) lsp.CallHierarchyItem, symbol json.RawMessage, failPrepare ...func() *lspwire.RPCError) *slicePeer {
	in, wi := io.Pipe()
	out, wo := io.Pipe()
	p := &slicePeer{discoveryPipeChild: &discoveryPipeChild{input: in, stdin: wi, stdout: out, output: wo}, done: make(chan struct{})}
	item := func(name string, col uint32) lsp.CallHierarchyItem {
		r := lsp.Range{Start: lsp.Position{Character: col}, End: lsp.Position{Character: col + 1}}
		return lsp.CallHierarchyItem{Name: name, Kind: 12, URI: uri, Range: r, SelectionRange: r}
	}
	m, c := item("M", 0), item("C", 2)
	go func() {
		defer close(p.done)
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
			var v any
			tag := ""
			switch q.Method {
			case "initialize":
				v = map[string]any{"capabilities": map[string]bool{"documentSymbolProvider": true, "callHierarchyProvider": true, "definitionProvider": true, "referencesProvider": true}}
			case "textDocument/documentSymbol":
				v = []any{}
				if symbol != nil {
					v, tag = symbol, "symbol"
				}
			case "textDocument/definition", "textDocument/references":
				tag = q.Method
				v = []any{map[string]any{"uri": uri, "range": c.Range}}
			case "textDocument/prepareCallHierarchy":
				if len(failPrepare) > 0 {
					failure := failPrepare[0]()
					if failure == nil {
						wo.Close()
						return
					}
					if wr.Write(lspwire.Message{JSONRPC: lspwire.Version, ID: q.ID, Error: failure}) != nil {
						return
					}
					continue
				}
				v = []lsp.CallHierarchyItem{m}
				if prepare != nil {
					v = prepare
				}
				tag = "prep:M"
				if at != nil {
					var params lsp.PrepareCallHierarchyParams
					if json.Unmarshal(q.Params, &params) != nil {
						return
					}
					i := at(params.Position)
					v = []lsp.CallHierarchyItem{i}
					tag = "prep:" + i.Name
				}
			case "callHierarchy/outgoingCalls", "callHierarchy/incomingCalls":
				var a struct {
					Item lsp.CallHierarchyItem `json:"item"`
				}
				if json.Unmarshal(q.Params, &a) != nil {
					return
				}
				if q.Method == "callHierarchy/outgoingCalls" {
					tag = "out:" + a.Item.Name
					v = []lsp.CallHierarchyOutgoingCall{{To: c, FromRanges: []lsp.Range{m.Range}}}
				} else {
					tag = "in:" + a.Item.Name
					v = []lsp.CallHierarchyIncomingCall{{From: m, FromRanges: []lsp.Range{m.Range}}}
				}
			}
			raw, _ := json.Marshal(v)
			if tag != "" {
				p.mu.Lock()
				p.events = append(p.events, tag)
				p.originals = append(p.originals, struct {
					q      lspwire.Message
					result json.RawMessage
				}{q, raw})
				p.mu.Unlock()
			}
			if beforeReply != nil {
				beforeReply(q.Method)
			}
			if wr.Write(lspwire.Message{JSONRPC: lspwire.Version, ID: q.ID, Result: raw}) != nil {
				return
			}
		}
	}()
	return p
}

// Signature bridge only: the coordinator chooses every item and direction.
type sliceWindowClient struct {
	typed acquisition.Client
	*PrivateDiscoverySession
	p                    *slicePeer
	t                    *testing.T
	short                bool
	prep, attempt, first bool
	start                int
}

func (a *sliceWindowClient) PrepareCallHierarchy(ctx context.Context, q lsp.PrepareCallHierarchyParams) ([]lsp.CallHierarchyItem, error) {
	_, before := a.p.mark()
	v, e := a.typed.PrepareCallHierarchy(ctx, q)
	_, after := a.p.mark()
	a.start = len(after)
	a.prep = e == nil && len(v) == 1 && v[0].Name == "M"
	if !a.prep || !reflect.DeepEqual(after[len(before):], []string{"prep:M"}) {
		a.t.Errorf("P1 prepare-only: peer=%v resolved=%v err=%v", after[len(before):], a.prep, e)
	}
	return v, e
}
func (a *sliceWindowClient) OutgoingCalls(ctx context.Context, i lsp.CallHierarchyItem) ([]lsp.CallHierarchyOutgoingCall, bool, error) {
	_, before := a.p.mark()
	v, null, e := a.typed.OutgoingCalls(ctx, i)
	_, after := a.p.mark()
	a.first = i.Name == "M" && e == nil && len(v) == 1 && v[0].To.Name == "C" && reflect.DeepEqual(after[len(before):], []string{"out:M"})
	return v, null, e
}
func (a *sliceWindowClient) IncomingCalls(ctx context.Context, i lsp.CallHierarchyItem) ([]lsp.CallHierarchyIncomingCall, bool, error) {
	b, _ := a.p.mark()
	v, null, e := a.typed.IncomingCalls(ctx, i)
	n, events := a.p.mark()
	a.attempt = i.Name == "C"
	w := a.client.w
	w.mu.Lock()
	failed := w.failed
	left := w.remaining.Requests
	w.mu.Unlock()
	if a.short {
		if !a.first || !a.attempt || e == nil || !failed || left != 0 || n != b {
			a.t.Errorf("P3 one-short: fundedFirst=%v item=%s err=%v ownerFailed=%v requestsLeft=%d written=%d", a.first, i.Name, e, failed, left, n-b)
		}
	} else if !a.first || !a.attempt || e != nil || len(v) != 1 || v[0].From.Name != "M" || !reflect.DeepEqual(events[a.start:], []string{"out:M", "in:C"}) {
		a.t.Errorf("P2 funded order: firstExchange=%v item=%s postPrepare=%v err=%v", a.first, i.Name, events[a.start:], e)
	}
	a.t.Logf("incoming attempted=%v written=%d requestsLeft=%d failure=%v", a.attempt, n-b, left, e)
	return v, null, e
}

// A cached wire reply must not turn the caller's mutable result into shared state.
func TestFolderDiscoveryPrepareCachedOwnership(t *testing.T) {
	c, _ := suppliedDigestConstruction(t, 1)
	f := c.Members[0]
	p := newSlicePeer(f.URI)
	defer func() { p.Close(); <-p.done }()
	c.NewStarter = func() (Starter, error) { return oneChildStarter{p}, nil }
	c.CaptureOwnedMethods = true
	o, err := RunPrivateDiscovery(context.Background(), c, func(ctx context.Context, s *PrivateDiscoverySession) error {
		if err := s.Supply(ctx, f.URI, f.LanguageID); err != nil {
			return err
		}
		q := lsp.PrepareCallHierarchyParams{TextDocument: lsp.TextDocumentIdentifier{URI: f.URI}}
		r := lsp.Range{End: lsp.Position{Character: 1}}
		want := []lsp.CallHierarchyItem{{Name: "M", Kind: 12, URI: f.URI, Range: r, SelectionRange: r}}
		decodes := 0
		decode := func(raw json.RawMessage) ([]lsp.CallHierarchyItem, error) {
			decodes++
			return decodeFolderPrepare(raw)
		}
		var results [3][]lsp.CallHierarchyItem
		for i := range results {
			items, err := s.folderDiscoveryPrepare(ctx, q, decode)
			if err != nil {
				return fmt.Errorf("prepare %d: %w", i+1, err)
			}
			results[i] = items
			if !reflect.DeepEqual(items, want) {
				return fmt.Errorf("prepare %d returned %#v; want %#v", i+1, items, want)
			}
			_, events := p.mark()
			w := s.client.w
			w.mu.Lock()
			entries := len(w.ownedMethods.sliceExchanges)
			w.mu.Unlock()
			if !reflect.DeepEqual(events, []string{"prep:M"}) || entries != 1 {
				return fmt.Errorf("after prepare %d: events=%v raw entries=%d", i+1, events, entries)
			}
		}
		rawParams, err := json.Marshal(q)
		if err != nil {
			return err
		}
		ac := s.FolderAcquisitionContext()
		req := acquisition.WireRequest{Context: ac, Method: "textDocument/prepareCallHierarchy", Params: rawParams, MaxBytes: 65536, MaxMessages: 4}
		if _, err := s.folderSliceExchange(ctx, mixedAcquisition, req); err != nil {
			return err
		}
		req.MaxBytes = 1 // A cached reply that doesn't fit is not a successful hit.
		if _, err := s.folderSliceExchange(ctx, mixedAcquisition, req); err == nil {
			return fmt.Errorf("accepted oversized cached reply")
		}
		if decodes != len(results) {
			return fmt.Errorf("decoder entries=%d; want %d", decodes, len(results))
		}
		for i := range results {
			results[i][0].Name = fmt.Sprint(i)
		}
		for i, items := range results {
			if items[0].Name != fmt.Sprint(i) {
				return fmt.Errorf("result %d aliases another result: %q", i, items[0].Name)
			}
		}
		w := s.client.w
		w.mu.Lock()
		defer w.mu.Unlock()
		p.mu.Lock()
		defer p.mu.Unlock()
		spend := w.retainedSpend
		wantBytes := 64 * (min(uint64(65536), w.limits.FrameBytes) + uint64(len(rawParams)) + 4096)
		wantSlice := PrivateDiscoverySliceSpend{DirectPrepare: PrivateDiscoverySliceBucket{Charges: 1, Bytes: wantBytes, Hits: 2}, MixedPrepare: PrivateDiscoverySliceBucket{Hits: 1}}
		if spend.Slice != wantSlice || spend.SlicePreDispatch != wantBytes {
			return fmt.Errorf("slice attribution: got %+v total %d; want %+v", spend.Slice, spend.SlicePreDispatch, wantSlice)
		}
		if !bytes.Equal(w.ownedMethods.sliceExchanges[0].result, p.originals[0].result) {
			return fmt.Errorf("cached raw differs from peer reply after mutation")
		}
		return nil
	})
	if err != nil || o.Failed || !o.CleanupJoined {
		t.Fatalf("prepare window: err=%v failed=%v joined=%v", err, o.Failed, o.CleanupJoined)
	}
}

func TestFolderSelectorRequestFailureCause(t *testing.T) {
	c, _ := suppliedDigestConstruction(t, 1)
	f := c.Members[0]
	calls := 0
	p := newMethodReplyPeer(f.URI, nil, nil, nil, nil, func() *lspwire.RPCError {
		calls++
		switch calls {
		case 1:
			return &lspwire.RPCError{Code: -32602, Message: "private"}
		case 2:
			return &lspwire.RPCError{Code: -31999, Message: "private"}
		default:
			return nil
		}
	})
	defer func() { p.Close(); <-p.done }()
	c.NewStarter = func() (Starter, error) { return oneChildStarter{p}, nil }
	c.CaptureOwnedMethods = true
	checked := 0
	RunPrivateDiscovery(context.Background(), c, func(ctx context.Context, s *PrivateDiscoverySession) error {
		if err := s.Supply(ctx, f.URI, f.LanguageID); err != nil {
			return err
		}
		for i, want := range []discoveryfailure.ServerCodeCategory{discoveryfailure.InvalidParams, discoveryfailure.ServerCodeOther, discoveryfailure.ServerCodeUnknown} {
			q := lsp.PrepareCallHierarchyParams{TextDocument: lsp.TextDocumentIdentifier{URI: f.URI}}
			_, err := s.FolderPrepareDecision(ctx, q, func(lsp.CallHierarchyItem) bool { return false })
			cause, category := discoveryfailure.DetailsFromError(err)
			expected := discoveryfailure.RPCServer
			if i == 2 {
				expected = discoveryfailure.SessionCrashed
			}
			if cause != expected || category != want {
				t.Errorf("request %d: got (%v,%v), want (%v,%v)", i, cause, category, expected, want)
			}
			checked++
		}
		return ErrPrivateDiscovery
	})
	if checked != 3 {
		t.Fatalf("checked %d requests", checked)
	}
}

func TestFolderPrepareDecisionRawCache(t *testing.T) {
	for _, tc := range []struct {
		name, raw string
		want      prepareselector.Decision
		bad       bool
	}{
		{"null", "null", prepareselector.NoItem, false},
		{"match", `[{"name":"M","data":{"unknown":true}}]`, prepareselector.SingletonMatch, false},
		{"mismatch", `[{"name":"N"}]`, prepareselector.SingletonMismatch, false},
		{"duplicates", `[{"name":"M"},{"name":"M"}]`, prepareselector.Multiple, false},
		{"invalid-second", `[{"name":"M"},{"kind":"bad"}]`, 0, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, _ := suppliedDigestConstruction(t, 1)
			f := c.Members[0]
			p := newSelectorReplyPeer(f.URI, nil, json.RawMessage(tc.raw))
			defer func() { p.Close(); <-p.done }()
			c.NewStarter = func() (Starter, error) { return oneChildStarter{p}, nil }
			c.CaptureOwnedMethods = true
			o, err := RunPrivateDiscovery(context.Background(), c, func(ctx context.Context, s *PrivateDiscoverySession) error {
				if err := s.Supply(ctx, f.URI, f.LanguageID); err != nil {
					return err
				}
				q := lsp.PrepareCallHierarchyParams{TextDocument: lsp.TextDocumentIdentifier{URI: f.URI}}
				n := 0
				d, e := s.FolderPrepareDecision(ctx, q, func(i lsp.CallHierarchyItem) bool { n++; return i.Name == "M" })
				wantCalls := 0
				if tc.want == prepareselector.SingletonMatch || tc.want == prepareselector.SingletonMismatch {
					wantCalls = 1
				}
				if (e != nil) != tc.bad || d != tc.want || n != wantCalls {
					return fmt.Errorf("decision=%d err=%v predicate calls=%d", d, e, n)
				}
				items, typedErr := s.FolderDiscoveryPrepare(ctx, q)
				want, wantErr := decodeFolderPrepare(json.RawMessage(tc.raw))
				if !reflect.DeepEqual(items, want) || !reflect.DeepEqual(typedErr, wantErr) || !reflect.DeepEqual(e, typedErr) {
					return fmt.Errorf("typed reply or error differs: %#v %v", items, typedErr)
				}
				_, events := p.mark()
				w := s.client.w
				w.mu.Lock()
				defer w.mu.Unlock()
				x := w.ownedMethods.sliceExchanges
				if len(events) != 1 || len(x) != 1 || string(x[0].result) != tc.raw {
					return fmt.Errorf("raw cache mismatch: events=%v entries=%d", events, len(x))
				}
				return nil
			})
			if err != nil || o.Failed || !o.CleanupJoined {
				t.Fatalf("err=%v failed=%v joined=%v", err, o.Failed, o.CleanupJoined)
			}
		})
	}
}

func TestDecodeFolderPrepareMatchesUnmarshal(t *testing.T) {
	for name, raw := range map[string]string{
		"null": "null", "empty": "[]", "duplicate": `[{"name":"first","name":"last"}]`,
		"malformed": `[{`, "trailing": `[] null`,
		"partial": `[{"name":"first"},{"kind":"wrong","name":"second"}]`,
	} {
		t.Run(name, func(t *testing.T) {
			var want []lsp.CallHierarchyItem
			wantErr := json.Unmarshal([]byte(raw), &want)
			got, err := decodeFolderPrepare(json.RawMessage(raw))
			if !reflect.DeepEqual(got, want) || !reflect.DeepEqual(err, wantErr) {
				t.Fatalf("got (%#v, %v); want (%#v, %v)", got, err, want, wantErr)
			}
		})
	}
}

func TestPrivateDiscoverySlicePeer(t *testing.T) {
	var setup uint64
	calibrated := false
	for _, mode := range []string{"funded", "short", "frozen_census"} {
		short := mode == "short"
		t.Run(mode, func(t *testing.T) {
			c, digests := suppliedDigestConstruction(t, 1)
			f := c.Members[0]
			p := newSlicePeer(f.URI)
			defer func() { p.Close(); <-p.done }()
			c.NewStarter = func() (Starter, error) { return oneChildStarter{p}, nil }
			c.CaptureOwnedMethods = true
			c.CaptureCallDirections = PrivateCallsIncoming | PrivateCallsOutgoing
			c.FrozenCensusTraffic = mode == "frozen_census"
			if short {
				if !calibrated {
					t.Fatal("P3 NOT EVALUATED: missing setup calibration")
				}
				c.Limits.Requests = setup + 2
			}
			var a *sliceWindowClient
			o, e := RunPrivateDiscovery(context.Background(), c, func(ctx context.Context, s *PrivateDiscoverySession) error {
				if e := s.Supply(ctx, f.URI, "go"); e != nil {
					return e
				}
				w := s.client.w
				w.mu.Lock()
				left := w.remaining.Requests
				w.mu.Unlock()
				if !short {
					setup = c.Limits.Requests - left
					calibrated = true
				} else if left != 2 {
					return fmt.Errorf("unmatched initial balance %d", left)
				}
				a = &sliceWindowClient{typed: s.FolderSliceClient(), PrivateDiscoverySession: s, p: p, t: t, short: short}
				z := uint32(0)
				q := acquisition.Request{Mode: acquisition.Slice, Context: acquisition.AcquisitionContext{ID: "fixture", SessionID: s.SessionID(), Generation: s.Generation(), PositionEncoding: "utf-16"}, Root: acquisition.Target{ID: "root", Locator: acquisition.Locator{URI: f.URI, Line: &z, Character: &z}, DownDepth: 1, UpDepth: 1}, Limits: acquisition.Limits{MaxRequests: new(16), MaxNodes: 16, MaxEvidenceBytes: 1 << 20, MaxPathWork: 10000, Timeout: time.Second * 3, RequestTimeout: time.Second, MaxResponseBytes: 65536, MaxMessages: 4}}
				_, err := acquisition.Acquire(ctx, a, q)
				if !short && err == nil {
					w.mu.Lock()
					spend := w.retainedSpend
					w.mu.Unlock()
					slots := spend.Slice
					wantCharges := uint64(1)
					if c.FrozenCensusTraffic {
						wantCharges = 0
					}
					if slots.MixedPrepare.Charges != wantCharges || slots.MixedOutgoing.Charges != wantCharges || slots.MixedIncoming.Charges != wantCharges || slots.DirectPrepare != (PrivateDiscoverySliceBucket{}) || !slots.valid(spend.SlicePreDispatch) {
						return fmt.Errorf("mixed wire attribution: %+v total %d", slots, spend.SlicePreDispatch)
					}
				}
				return err
			})
			_, events := p.mark()
			t.Logf("setup requests=%d peer=%v enclosureFailed=%v err=%v", setup, events, o.Failed, e)
			if a == nil || !a.attempt {
				t.Errorf("directional assertion NOT EVALUATED: short=%v second typed request in:C not reached", short)
			}
			if !short && o.OwnedMethods.state != nil {
				p.mu.Lock()
				defer p.mu.Unlock()
				xs := o.OwnedMethods.state.sliceExchanges
				if len(xs) != 3 || len(p.originals) != 3 {
					t.Fatalf("expected three retained and peer originals: %d %d", len(xs), len(p.originals))
				}
				for i, x := range xs {
					peer := p.originals[i]
					if x.session != a.SessionID() || x.key.Generation != a.Generation() || fmt.Sprint(x.key.ID) != string(peer.q.ID) || x.method != peer.q.Method || !bytes.Equal(x.params, peer.q.Params) || !bytes.Equal(x.result, peer.result) || x.source == nil || x.source.URI != f.URI || x.source.Generation != x.key.Generation || x.source.SessionID != x.session || sha256.Sum256(x.source.Content) != digests[0] {
						t.Fatalf("peer/custody mismatch for original %d", i)
					}
					t.Logf("original method=%s key=%v suppliedVersion=%d", x.method, x.key, x.source.DocumentVersion)
				}
			} else if !short {
				t.Error("missing released originals")
			}
			if !short && (e != nil || o.Failed) {
				t.Error("funded enclosure did not finish")
			}
		})
	}
}
