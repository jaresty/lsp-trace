package sessionruntime

import (
	"context"
	"testing"
)

func TestPrivateDiscoveryRetainedSpendWire(t *testing.T) {
	w, c, _ := discoveryWindow(discoveryWire(`{"jsonrpc":"2.0","id":1,"result":null}`))
	initial := w.remaining.RetainedBytes
	w.retainedSpend.Initial = initial
	frame, err := w.frameRecord(c)
	if err != nil {
		t.Fatal(err)
	}
	charged := initial - w.remaining.RetainedBytes
	if charged == 0 {
		t.Fatal("no frame charge")
	}
	if _, err = w.selectedResult(frame); err != nil {
		t.Fatal(err)
	}
	d, ok := PrivateDiscoveryRefusalFromError(w.refusalError(PrivateDiscoveryConsume, false))
	want := PrivateDiscoveryRetainedSpend{Initial: initial, Remaining: initial - charged - 4, Frame: charged, SelectedResultCopy: 4}
	if !ok || d.RetainedSpend != want {
		t.Fatalf("wire accounting %+v, want %+v", d, want)
	}
}

func TestPrivateDiscoveryRetainedSpend(t *testing.T) {
	for _, cleanup := range []bool{false, true} {
		w := &privateDiscoveryWindow{ctx: context.Background(), remaining: PrivateDiscoveryLimits{RetainedBytes: 100, Work: 5}, retainedSpend: PrivateDiscoveryRetainedSpend{Initial: 100}}
		for _, q := range []struct {
			site  PrivateDiscoverySite
			stage PrivateDiscoveryRefusalStage
			n     uint64
		}{{PrivateDiscoverySlicePreDispatch, PrivateDiscoveryAccounting, 1}, {0, PrivateDiscoveryFrame, 2}, {privateDiscoverySelectedCopy, PrivateDiscoveryAccounting, 3}, {PrivateDiscoverySemanticDecode, PrivateDiscoveryAccounting, 4}, {0, PrivateDiscoveryBackend, 5}} {
			if !w.reserveAtLocked(q.site, q.stage, privateDiscoveryCharge{&w.remaining.RetainedBytes, q.n}, privateDiscoveryCharge{&w.remaining.Work, 1}) {
				t.Fatal("valid charge refused")
			}
		}
		if cleanup {
			_ = w.refusalError(PrivateDiscoveryConsume, false)
			w.mu.Lock()
			ok := w.reserveAtLocked(PrivateDiscoverySlicePreDispatch, PrivateDiscoveryAccounting, privateDiscoveryCharge{&w.remaining.RetainedBytes, 7})
			w.mu.Unlock()
			if !ok {
				t.Fatal("cleanup charge refused")
			}
		} else if w.reserveAtLocked(PrivateDiscoverySemanticDecode, PrivateDiscoveryAccounting, privateDiscoveryCharge{&w.remaining.RetainedBytes, 8}, privateDiscoveryCharge{&w.remaining.Work, 1}) || w.remaining.RetainedBytes != 85 {
			t.Fatal("failed mixed reservation was charged")
		}
		d, ok := PrivateDiscoveryRefusalFromError(w.refusalError(PrivateDiscoveryCleanup, true))
		want := PrivateDiscoveryRetainedSpend{Slice: PrivateDiscoverySliceSpend{Other: PrivateDiscoverySliceBucket{Charges: 1, Bytes: 1}}, Initial: 100, Remaining: 85, SlicePreDispatch: 1, Frame: 2, SelectedResultCopy: 3, SemanticDecode: 4, Other: 5}
		if !ok || d.RetainedSpend != want || !d.CleanupUncertain || d.Site != 0 || (!cleanup && d.Currency != PrivateDiscoveryWork) || (cleanup && d.Stage != PrivateDiscoveryConsume) {
			t.Fatalf("cleanup=%v: frozen accounting %+v, want %+v", cleanup, d, want)
		}
	}
}
