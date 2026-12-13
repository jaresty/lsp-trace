package sessionruntime

import (
	"bytes"
	"context"
	"encoding/json"
	"lsp-trace/internal/acquisition"
	"lsp-trace/internal/lsp"
	"lsp-trace/internal/lspwire"
	"testing"
)

func TestOperationSizedBodyRead(t *testing.T) {
	body := `{"jsonrpc":"2.0","id":1,"result":[1]}`
	wire := discoveryWire(body)
	var endB uint64
	for _, short := range []bool{false, true} {
		budget := uint64(1 << 20)
		if short {
			budget = endB - 1
		}
		r := bytes.NewReader(wire)
		w, _, _ := discoveryWindow(nil)
		w.remaining.Work = budget
		calls := 0
		complete := false
		m, _, raw, _, _, e := lspwire.ReadPartitionDiscoveryFrameCapture(context.Background(), r, lspwire.Limits{MaxBodyBytes: 65536, MaxHeaderBytes: 8192}, 65536, func(q lspwire.PrivateDiscoveryCharge) error {
			calls++
			if !short && calls == 2 {
				endB = budget - w.remaining.Work + q.Work
			}
			if !w.work(q.Work) {
				return lspwire.ErrPrivateDiscoveryAdmission
			}
			return nil
		}, 1, nil, func(s lspwire.PrivateDiscoveryReadStage) {
			if s == lspwire.PrivateDiscoveryFrameComplete {
				complete = true
			}
		})
		read := len(wire) - r.Len()
		t.Logf("short=%v calls=%d bytes read=%d header=%d requested=%d remaining=%d frame complete=%v", short, calls, read, len(wire)-len(body), w.refusal.Requested, w.remaining.Work, complete)
		if short && (e == nil || len(raw) != 0 || len(m.Result) > 0 || complete || calls != 2 || read != len(wire)-len(body) || w.refusal.Requested != w.remaining.Work+1) || !short && (e != nil || !complete || len(m.Result) == 0) {
			t.Fail()
		}
	}
}
func TestOperationSizedDecoder(t *testing.T) {
	wire := discoveryWire(`{"jsonrpc":"2.0","id":1,"result":[1]}`)
	var used uint64
	for _, short := range []bool{false, true} {
		w, c, r := discoveryWindow(wire)
		w.frozenCensusTraffic = true
		if short {
			w.remaining.Work = used - 1
		}
		start := w.remaining.Work
		f, e := w.frameRecord(c, 1)
		if f == nil {
			t.Fatal("missing authenticated frame metadata")
		}
		used = start - w.remaining.Work
		t.Logf("short=%v wire=%d read=%d work=%d requested=%d remaining=%d complete=%v decode=%v", short, len(wire), r.reads, used, w.refusal.Requested, w.refusal.Remaining, f.stages.FrameComplete, f.stages.Outcome)
		if r.reads != len(wire) || !f.stages.FrameComplete || (!short && (e != nil || f.stages.Outcome != PrivateDecodeSucceeded)) || (short && (e == nil || w.refusal.Requested != w.refusal.Remaining+1 || f.stages.Outcome != PrivateDecodeRefused || len(f.message.Result) > 0)) {
			t.Fail()
		}
	}
}
func TestOperationSizedComparison(t *testing.T) {
	base, _ := suppliedDigestConstruction(t, 1)
	var used uint64
	for _, name := range []string{"funded", "noncensus", "hashshort", "copyshort", "oversize"} {
		t.Run(name, func(t *testing.T) {
			c := base
			f := c.Members[0]
			p := newSlicePeer(f.URI)
			defer func() { p.Close(); <-p.done }()
			c.NewStarter = func() (Starter, error) { return oneChildStarter{p}, nil }
			c.CaptureOwnedMethods = true
			c.IndexedOrdinaryAckWait = true
			c.PartitionOnlyRecovery = true
			c.FrozenCensusTraffic = name != "noncensus"
			observed := false
			_, err := RunPrivateDiscovery(context.Background(), c, func(ctx context.Context, s *PrivateDiscoverySession) error {
				if e := s.Supply(ctx, f.URI, f.LanguageID); e != nil {
					return e
				}
				raw, _ := json.Marshal(lsp.PrepareCallHierarchyParams{TextDocument: lsp.TextDocumentIdentifier{URI: f.URI}})
				raw = append(raw, bytes.Repeat([]byte(" "), 400-len(raw))...)
				q := acquisition.WireRequest{Context: s.FolderAcquisitionContext(), Method: "textDocument/prepareCallHierarchy", Params: raw, MaxBytes: 65536, MaxMessages: 4}
				if name == "oversize" {
					q.MaxBytes = 48
				}
				w := s.client.w
				w.mu.Lock()
				initial := uint64(8964095)
				src := len(w.ownedMethods.sources[f.URI].Content)
				if name == "hashshort" {
					initial = uint64(2*src+4*len(raw)+256+16*(len(raw)+1)+(len(raw)+64)*len(s.members)) - 1
				}
				if name == "copyshort" {
					initial = used - 1
				}
				if initial > w.remaining.Work {
					t.Fatalf("would widen grant: %d > %d", initial, w.remaining.Work)
				}
				w.remaining.Work = initial
				if name == "oversize" {
					w.limits.FrameBytes = 48
				}
				capbytes := min(uint64(q.MaxBytes), w.limits.FrameBytes, w.remaining.ResponseBytes)
				w.mu.Unlock()
				start, _ := p.mark()
				result, e := s.folderSliceExchange(ctx, directSelector, q)
				end, events := p.mark()
				w.mu.Lock()
				defer w.mu.Unlock()
				observed = true
				t.Logf("params=%d cap=%d source=%d budget=%d used=%d write=%d reply=%d exchanges=%d events=%v refusal=%v requested=%d remaining=%d", len(raw), capbytes, src, initial, initial-w.remaining.Work, end-start, len(result), len(w.ownedMethods.sliceExchanges), events, w.refusal.Currency, w.refusal.Requested, w.refusal.Remaining)
				if name == "funded" {
					used = initial - w.remaining.Work
					if e != nil || len(result) == 0 || len(w.ownedMethods.sliceExchanges) != 1 {
						t.Errorf("no funded exchange: %v", e)
					}
				} else {
					if e == nil || len(result) != 0 || len(w.ownedMethods.sliceExchanges) != 0 || w.acquisition.Partition.LastSliceMember != 0 {
						t.Error("unearned evidence or progress")
					}
					if (name == "noncensus") && (w.refusal.Requested != 8964096 || end != start) {
						t.Error("not historical debit")
					}
					if name == "hashshort" && (w.refusal.Requested != w.refusal.Remaining+1 || end != start) {
						t.Error("not hash refusal")
					}
					if name == "copyshort" && (w.refusal.Requested != w.refusal.Remaining+1 || end == start) {
						t.Error("not one short after RPC")
					}
				}
				return nil
			})
			if !observed {
				t.Fatalf("missing exchange: %v", err)
			}
		})
	}
}
