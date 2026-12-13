package sessionruntime

import (
	"crypto/sha256"
	"testing"
	"time"
)

func TestCompactSymbolBindingsShareOriginalNotAuthority(t *testing.T) {
	owner := func() PrivateDiscoveryOwnedMethods {
		return PrivateDiscoveryOwnedMethods{&privateDiscoveryOwnedMethods{deadline: time.Now().Add(time.Minute), pairs: make([]OwnedMethodPair, 1)}}
	}
	a, b := owner(), owner()
	x := compactSymbolBinding{request: "401", supply: "197", original: sha256.Sum256(a.state.pairs[0].Result)}
	y := x
	y.request = "402"
	if !a.state.symbolBindings.issue("one", x) || !a.state.symbolBindings.issue("two", y) || a.state.symbolBindings.issue("one", y) {
		t.Fatal("issuance replaced or lost a binding")
	}
	for _, token := range []string{"one", "two", "one"} {
		req := "401"
		if token == "two" {
			req = "402"
		}
		if _, ok := a.lookupCompactSymbol(token, req, "197"); !ok {
			t.Fatal("repeat issuer lookup lost binding", token)
		}
	}
	if _, ok := b.lookupCompactSymbol("one", "401", "197"); ok {
		t.Fatal("nonissuer accepted")
	}
	if _, ok := a.lookupCompactSymbol("two", "401", "197"); ok {
		t.Fatal("cross-request acceptance")
	}
	if _, ok := a.lookupCompactSymbol("one", "401", "198"); ok {
		t.Fatal("wrong supply accepted")
	}
	a.state.takeGroupingLocked(0)
	if _, ok := a.lookupCompactSymbol("two", "402", "197"); ok {
		t.Fatal("retired original accepted")
	}
}
