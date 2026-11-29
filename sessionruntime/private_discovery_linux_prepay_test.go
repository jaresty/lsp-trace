package sessionruntime

import (
	"context"
	"lsp-trace/internal/managedprocess"
	"math"
	"testing"
)

func TestOrdinaryLinuxBackendPrepayment(t *testing.T) {
	q, ok := managedprocess.QuoteOrdinaryLinuxV1(managedprocess.OrdinaryLinuxPolicyRequestV1{Version: managedprocess.OrdinaryLinuxPolicyV1, Backend: managedprocess.OrdinaryLinuxBackendV1, Target: managedprocess.OrdinaryLinuxQualifiedTargetV1, ExportAttempts: 1, Input: managedprocess.OrdinaryLinuxInputV1{IdentityPasses: 2, StderrRetention: 4096}})
	if !ok {
		t.Fatal("quote")
	}
	// Independent base-only read/append byte passes. Policy pays fixed storage,
	// operation sites, descriptor/identity/export copies and census separately.
	base := PrivateDiscoveryLimits{ResponseBytes: 65536, WireBytes: 65536, RetainedBytes: 4096 + 4096, Work: 32 * (65536 + 4096)}
	limits, ok := ordinaryLinuxBackendPoolsV1(base, q)
	if !ok {
		t.Fatal("pool expansion")
	}
	want := base
	want.ResponseBytes += q.CensusResponse
	want.WireBytes += q.CensusWire
	want.RetainedBytes += 65536
	want.Work += 32*q.H + q.CensusWork
	if limits != want {
		t.Fatal("pool mismatch", limits, want)
	}
	for coordinate := -1; coordinate < 4; coordinate++ {
		w := &privateDiscoveryWindow{ctx: context.Background(), remaining: limits, ordinaryLinux: q}
		fields := []*uint64{&w.remaining.ResponseBytes, &w.remaining.WireBytes, &w.remaining.RetainedBytes, &w.remaining.Work}
		if coordinate >= 0 {
			*fields[coordinate]--
		}
		before := w.remaining
		if w.prepayBackend() != (coordinate == -1) {
			t.Fatal("capacity boundary", coordinate)
		}
		if coordinate == -1 {
			if w.remaining != (PrivateDiscoveryLimits{}) || !w.backendPaid || w.prepayBackend() {
				t.Fatal("not exact one-shot prepayment", w.remaining)
			}
		} else if w.remaining != before || w.backendPaid {
			t.Fatal("partial debit on one-below", coordinate)
		}
	}
	for coordinate := 0; coordinate < 4; coordinate++ {
		overflow := base
		fields := []*uint64{&overflow.ResponseBytes, &overflow.WireBytes, &overflow.RetainedBytes, &overflow.Work}
		*fields[coordinate] = math.MaxUint64
		if _, ok = ordinaryLinuxBackendPoolsV1(overflow, q); ok {
			t.Fatal("overflow", coordinate)
		}
	}
	calls := 0
	_, e := RunPrivateDiscovery(context.Background(), PrivateDiscoveryConstruction{OrdinaryLinuxPolicy: q, NewStarter: func() (Starter, error) { calls++; return nil, nil }}, nil)
	if e == nil || calls != 0 {
		t.Fatal("bare quote granted admission", calls, e)
	}
}
