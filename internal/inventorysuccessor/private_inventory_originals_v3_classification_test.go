//go:build darwin || linux

package inventorysuccessor

import (
	"bytes"
	"lsp-trace/sessionruntime"
	"testing"
)

func TestRetainedOriginalV3ClassifierPure(t *testing.T) {
	for _, tc := range []struct {
		raw   string
		empty bool
	}{
		{"[]", true}, {"[  ]", true}, {"[\n\t\r ]", true}, {" null \n", true}, {"[1]", false}, {"[[]]", false}, {"[ ] ]", false}, {"[,]", false}, {"[\v]", false}, {"n ull", false}, {"", false},
	} {
		before := []byte(tc.raw)
		if retainedEmptyResultV3(before) != tc.empty || !bytes.Equal(before, []byte(tc.raw)) {
			t.Errorf("P1/P2 classifier %q", tc.raw)
		}
	}
	if retainedEmptyResultV3(append([]byte{'['}, append(bytes.Repeat([]byte{' '}, sessionruntime.PrivateDirectionalFrameBytesV3), ']')...)) {
		t.Fatal("P1 bound")
	}
	if retainedEmptyV1([]byte("[  ]")) || !retainedEmptyV1([]byte("[]")) {
		t.Fatal("P5 legacy semantics")
	}
	h, v, ok := retainedOriginalSupplementV3(100, 1)
	if !ok || v[4] != 64*100+819200 || h != 148*100+1638400 || v[7] != 32*h {
		t.Fatal("P3 independent library decoder debit", h, v)
	}
}
