package acquisition

import (
	"encoding/json"
	"lsp-trace/internal/lsp"
	"testing"
)

func TestSourcePayloadDeepSymbols(t *testing.T) {
	s := lsp.DocumentSymbol{Name: "leaf", Kind: 5, Range: lsp.Range{}, SelectionRange: lsp.Range{}}
	for i := 0; i < 65; i++ {
		s = lsp.DocumentSymbol{Name: "parent", Kind: 5, Range: lsp.Range{}, SelectionRange: lsp.Range{}, Children: []lsp.DocumentSymbol{s}}
	}
	raw, err := json.Marshal([]lsp.DocumentSymbol{s})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = DecodeOperationPayload("textDocument/documentSymbol", raw); err != nil {
		t.Fatal(err)
	}
	if _, err = DecodeOperationPayload("textDocument/documentSymbol", []byte(`[{"name":"bad","kind":5,"range":{},"selectionRange":{}}]`)); err == nil {
		t.Fatal("missing range coordinates accepted")
	}
}
