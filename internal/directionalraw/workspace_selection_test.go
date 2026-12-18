package directionalraw

import (
	"bytes"
	"testing"
)

func TestWorkspaceItemTokenOrdinals(t *testing.T) {
	raw := []byte(`[{"from":{"data": { "n":1 }},"fromRanges":[]},{"from":{"data": { "n":1 }},"fromRanges":[]}]`)
	first, err := ItemToken(raw, "callHierarchy/incomingCalls", 0)
	if err != nil {
		t.Fatal(err)
	}
	second, err := ItemToken(raw, "callHierarchy/incomingCalls", 1)
	if err != nil || !bytes.Equal(first, second) || !bytes.Equal(first, []byte(`{"data": { "n":1 }}`)) {
		t.Fatalf("nested lexical selection: %s %s %v", first, second, err)
	}
	first[0] = '!'
	if bytes.Equal(first, second) || raw[0] != '[' {
		t.Fatal("mutable selection alias")
	}
	for _, ordinal := range []int{-1, 2} {
		if _, err := ItemToken(raw, "callHierarchy/incomingCalls", ordinal); err == nil {
			t.Fatal("out-of-range selection accepted")
		}
	}
	if _, err := ItemToken(raw, "textDocument/definition", 0); err == nil {
		t.Fatal("non-item origin accepted")
	}
}
