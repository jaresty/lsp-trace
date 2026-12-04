package sessionruntime

import (
	"context"
	"testing"

	"lsp-trace/internal/lsp"
	"lsp-trace/internal/lspwire"
)

// Probe the existing private client and manager, not the hosted provider. Each
// input gets a fresh pending key. Absence of a selected response is not EOF proof.
func TestRetainedDocumentSymbolDiscriminator(t *testing.T) {
	empty := discoveryWire(`{"jsonrpc":"2.0","id":1,"result":[]}`)
	for _, tc := range []struct {
		name                string
		wire                []byte
		fail, selected, rpc bool
	}{
		{"keyed-error", discoveryWire(`{"jsonrpc":"2.0","id":1,"error":{"code":-32603,"message":"private"}}`), true, true, true},
		{"close", nil, true, false, false},
		{"empty", empty, false, true, false},
		{"wrong-key-then-empty", append(discoveryWire(`{"jsonrpc":"2.0","id":2,"error":{"code":-32603}}`), empty...), false, true, false},
		{"selected-wrong-symbol-shape", discoveryWire(`{"jsonrpc":"2.0","id":1,"result":{}}`), true, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w, c, _ := discoveryWindow(tc.wire)
			if !w.prepayResponseFacts() {
				t.Fatal("prepay")
			}
			client := privateDiscoveryClient{m: response76Runtime(w, c), w: w, id: "inert", generation: 1}
			symbols, err := client.DocumentSymbols(context.Background(), lsp.DocumentSymbolParams{TextDocument: lsp.TextDocumentIdentifier{URI: "fixture"}})
			d := w.responseFactsSnapshot()
			if !d.Valid() || d.Count != 1 {
				t.Fatal("expected one valid record")
			}
			r := d.Records[0]
			selected := r.Selected.Association == lspwire.ResponseIDMatched
			rpc := selected && r.Selected.Error == lspwire.ResponseObject
			if (err != nil) != tc.fail || selected != tc.selected || rpc != tc.rpc || !r.Classification.Observed || (r.Classification.Status == PrivateClassificationFailure) != tc.fail || r.Correlation.Method != PrivateMethodDocumentSymbol || len(symbols) != 0 {
				t.Fatalf("failed=%t selected=%t selectedError=%t classified=%t status=%d method=%d", err != nil, selected, rpc, r.Classification.Observed, r.Classification.Status, r.Correlation.Method)
			}
			t.Logf("failed=%t selected=%t selectedError=%t", err != nil, selected, rpc)
		})
	}
}
