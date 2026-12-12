package sessionruntime

import (
	"bytes"
	"context"
	"encoding/json"
	"math"
	"testing"
	"unsafe"

	"lsp-trace/internal/lsp"
)

func TestDenseOrdinaryPartitionPrepareWire(t *testing.T)    { densePartitionWire(t, false) }
func TestDenseOrdinaryPartitionGrowthOneShort(t *testing.T) { densePartitionWire(t, true) }

func densePartitionWire(t *testing.T, short bool) {
	c, _ := suppliedDigestConstruction(t, 1)
	f := c.Members[0]
	p := newSlicePeer(f.URI)
	defer func() { p.Close(); <-p.done }()
	c.NewStarter = func() (Starter, error) { return oneChildStarter{p}, nil }
	c.FrozenCensusTraffic = true
	c.CaptureOwnedMethods, c.IndexedOrdinaryAckWait, c.PartitionOnlyRecovery = true, true, true
	c.Limits.Messages, c.Limits.Requests = 256, 128
	c.Limits.RetainedBytes, c.Limits.Work = 512<<20, 1<<32
	completed := 0
	_, err := RunPrivateDiscovery(context.Background(), c, func(ctx context.Context, s *PrivateDiscoverySession) error {
		if e := s.Supply(ctx, f.URI, f.LanguageID); e != nil {
			return e
		}
		for i := 0; i < 129; i++ {
			w := s.client.w
			if short && i == 128 {
				w.mu.Lock()
				w.remaining.RetainedBytes = 8*(uint64(unsafe.Sizeof(PrivateDiscoveryResponseRecord{}))+uint64(unsafe.Sizeof([]PrivateDiscoveryResponseRecord{}))) - 1
				w.mu.Unlock()
			}
			_, e := s.FolderDiscoveryPrepare(ctx, lsp.PrepareCallHierarchyParams{TextDocument: lsp.TextDocumentIdentifier{URI: f.URI}, Position: lsp.Position{Character: uint32(i)}})
			if e != nil {
				if short && i == 128 {
					w.mu.Lock()
					defer w.mu.Unlock()
					if w.refusal.Currency != PrivateDiscoveryRetainedBytes || w.refusal.Remaining+1 != w.refusal.Requested || w.responseFacts.extra != nil || w.responseFacts.Count != 128 || len(w.ownedMethods.sliceExchanges) != 128 || len(p.originals) != 128 {
						t.Errorf("one-short growth changed evidence or sent: %+v", w.refusal)
					}
					return e
				}
				w, m := s.client.w, s.client.m
				w.mu.Lock()
				t.Logf("messages=%d requestReservations=%d exchanges=%d responseFacts=%d/%d truncated=%t", w.messagesUsed, w.requestsUsed, len(w.ownedMethods.sliceExchanges), w.responseFacts.Count, len(w.responseFacts.Records), w.responseFacts.Truncated)
				w.mu.Unlock()
				m.mu.Lock()
				t.Logf("manager requests=%d limit=%d workers=%d", len(m.sessions[s.client.id].requests), m.limits.MaxRequests, m.workers)
				m.mu.Unlock()
				return e
			}
			completed++
		}
		w := s.client.w
		w.mu.Lock()
		defer w.mu.Unlock()
		for i, x := range w.ownedMethods.sliceExchanges {
			var q lsp.PrepareCallHierarchyParams
			if json.Unmarshal(x.params, &q) != nil || q.Position.Character != uint32(i) || !bytes.Equal(x.params, p.originals[i].q.Params) || !bytes.Equal(x.result, p.originals[i].result) {
				t.Fatal("ordered original", i)
			}
		}
		if len(w.ownedMethods.sliceExchanges) != 129 || w.messagesUsed <= 256 || w.requestsUsed <= 128 || !w.responseFacts.Valid() || w.responseFacts.record(128).Ordinal != 129 {
			t.Fatal("dense accounting")
		}
		t.Logf("messages=%d requests=%d retained ordered originals=%d", w.messagesUsed, w.requestsUsed, len(w.ownedMethods.sliceExchanges))
		return nil
	})
	if short {
		if err == nil || completed != 128 {
			t.Fatalf("one-short completed=%d err=%v", completed, err)
		}
		return
	}
	if err != nil || completed != 129 {
		d, _ := PrivateDiscoveryRefusalFromError(err)
		t.Fatalf("completed=%d originals=%d stage=%v currency=%v requested=%d remaining=%d err=%v", completed, len(p.originals), d.Stage, d.Currency, d.Requested, d.Remaining, err)
	}
}

func TestPrivateDiscoverySliceCountPolicy(t *testing.T) {
	for _, indexed := range []bool{false, true} {
		for _, partition := range []bool{false, true} {
			w := privateDiscoveryWindow{indexedOrdinaryAckWait: indexed, frozenCensusTraffic: partition}
			for _, count := range []int{127, 128, 129, math.MaxInt} {
				want := count < 128 || partition && count < math.MaxInt
				if got := w.admitsSliceExchange(count); got != want {
					t.Errorf("indexed=%t partition=%t retained=%d: admitted=%t want=%t", indexed, partition, count, got, want)
				}
			}
		}
	}
}
