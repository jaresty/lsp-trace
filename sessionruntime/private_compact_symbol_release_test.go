package sessionruntime

import (
	"bytes"
	"context"
	"crypto/sha256"
	"testing"

	"lsp-trace/internal/acquisition"
)

func TestCompactSymbolReleasedOwnerConsumption(t *testing.T) {
	live := syntheticRetainedJoin()
	s := live.state
	s.pairs[0].Key.Generation = s.generation
	want := bytes.Clone(s.pairs[0].Result)
	binding := compactSymbolBinding{request: "401", supply: "197", pairIndex: 0, original: sha256.Sum256(want)}
	if !s.symbolBindings.issue("symbol", binding) {
		t.Fatal("fixture issuance failed")
	}
	s.mixed = &acquisition.Result{Targets: []acquisition.TargetResult{{Requested: acquisition.Target{ID: "X"}}}}
	ctx := context.Background()
	w := privateDiscoveryWindow{ctx: ctx, remaining: PrivateDiscoveryLimits{Work: 65536, RetainedBytes: 65536}, ownedMethods: s}
	released := w.takeOwnedMethods(false)
	if r, ok := released.TakeFolderMixed(); !ok || len(r.Targets) != 1 || r.Targets[0].Requested.ID != "X" {
		t.Fatal("missing mixed result")
	}
	if _, ok := live.lookupCompactSymbol("symbol", "401", "197"); ok {
		t.Fatal("old owner retained binding")
	}
	for i := 0; i < 2; i++ {
		if got, ok := released.lookupCompactSymbol("symbol", "401", "197"); !ok || got != binding {
			t.Fatal("released binding unavailable", i)
		}
	}
	// Keep a valid JSON reply of the same size, from the same owner and pair.
	p := &released.state.pairs[binding.pairIndex]
	p.Result = bytes.Replace(want, []byte(`"X"`), []byte(`"Y"`), 1)
	if bytes.Equal(p.Result, want) {
		t.Fatal("fixture did not substitute the symbol")
	}
	if _, ok := released.lookupCompactSymbol("symbol", "401", "197"); ok {
		t.Fatal("same-length replacement accepted")
	}
	p.Result = bytes.Clone(want)
	if _, ok := released.lookupCompactSymbol("symbol", "401", "197"); !ok {
		t.Fatal("refusal consumed authentic binding")
	}
	calls := 0
	consume := func(_ []byte, p OwnedMethodPair) error {
		calls++
		if !bytes.Equal(p.Result, want) {
			t.Fatal("wrong original")
		}
		return nil
	}
	if err := released.ConsumeRetainedMethodV1(ctx, binding.pairIndex, consume); err != nil || calls != 1 {
		t.Fatal("first consume", err, calls)
	}
	if err := released.ConsumeRetainedMethodV1(ctx, binding.pairIndex, consume); err == nil || calls != 1 {
		t.Fatal("duplicate consumption", err, calls)
	}
	if _, ok := released.lookupCompactSymbol("symbol", "401", "197"); ok {
		t.Fatal("retired binding accepted")
	}
}
