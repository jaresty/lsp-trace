package census

import (
	"encoding/json"
	"lsp-trace/internal/acquisition/provider"
	"testing"
)

func TestRepairRangeDuplicateOrder(t *testing.T) {
	valid := `{"start":{"line":1,"character":5},"end":{"line":1,"character":6}}`
	item := `{"name":"a","kind":12,"uri":"file:///x.go","range":` + valid + `,"selectionRange":` + valid + `}`
	for _, tc := range []struct{ name, wrapper string }{
		{"wrapper-duplicate", `{"to":null,"to":` + item + `,"fromRanges":[` + valid + `]}`},
		{"endpoint-duplicate", `{"to":{"name":"a","name":"b","kind":12,"uri":"file:///x.go","range":` + valid + `,"selectionRange":` + valid + `},"fromRanges":[` + valid + `]}`},
		{"nested-endpoint-range", `{"to":{"name":"a","kind":12,"uri":"file:///x.go","range":{"start":null,"end":{"line":1,"line":2,"character":6}},"selectionRange":` + valid + `},"fromRanges":[` + valid + `]}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := provider.CaptureAttempt{ID: "prepare", Method: "textDocument/prepareCallHierarchy", Result: []byte("[" + item + "]")}
			a := provider.CaptureAttempt{ID: "calls", Preparation: p.ID, Method: "callHierarchy/outgoingCalls", Params: []byte(`{"item":` + item + `}`), Result: []byte("[" + tc.wrapper + "]")}
			symbols := decodeCaptureSymbols(p, CaptureSymbolLocator{ID: p.ID})
			returned := decodeCaptureSymbols(a, CaptureSymbolLocator{ID: a.ID})
			if len(returned) != 1 || len(returned[0].Limitations) == 0 {
				t.Fatal("global interpreted endpoint/wrapper duplication not denied")
			}
			rows := decodeCaptureRelationships(a, CaptureSymbolLocator{ID: a.ID}, append(symbols, returned...), []provider.CaptureAttempt{p, a})
			if len(rows) != 1 || len(rows[0].Diagnostics) == 0 {
				t.Fatal("global wrapper/endpoint duplication lost")
			}
		})
	}
	for _, tc := range []struct {
		name, site string
		global     bool
	}{
		{"malformed-start-duplicate-end", `{"start":null,"end":{"line":1,"line":2,"character":6}}`, true},
		{"invalid-start-coordinate-duplicate-end", `{"start":{"line":null,"character":5},"end":{"line":1,"character":5,"character":6}}`, true},
		{"reversed-key-order", `{"end":{"line":1,"line":2,"character":6},"start":null}`, true},
		{"duplicate-start-malformed-end", `{"end":null,"start":{"line":1,"line":2,"character":5}}`, true},
		{"local-malformed", `{"start":null,"end":{"line":1,"character":6}}`, false},
		{"opaque-extension", `{"start":null,"end":{"line":1,"character":6,"extension":{"line":1,"line":2}}}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := symbolRange([]byte(tc.site))
			if symbolDuplicateKey(err) != tc.global {
				t.Errorf("P2 duplicate classification depends on shape order: %v", err)
			}
			p := provider.CaptureAttempt{ID: "prepare", Method: "textDocument/prepareCallHierarchy", Result: []byte("[" + item + "]")}
			a := provider.CaptureAttempt{ID: "calls", Preparation: p.ID, Method: "callHierarchy/outgoingCalls", Params: []byte(`{"item":` + item + `}`), Result: []byte(`[{"to":` + item + `,"fromRanges":[` + valid + `,` + tc.site + `]}]`)}
			symbols := decodeCaptureSymbols(p, CaptureSymbolLocator{ID: p.ID})
			returned := decodeCaptureSymbols(a, CaptureSymbolLocator{ID: a.ID})
			if len(returned) != 1 || (len(returned[0].Limitations) > 0) != tc.global {
				t.Errorf("P2 symbol wrapper duplicate denial: %+v", returned)
			}
			rows := decodeCaptureRelationships(a, CaptureSymbolLocator{ID: a.ID}, append(symbols, returned...), []provider.CaptureAttempt{p, a})
			if len(rows) != 1 || (len(rows[0].Diagnostics) > 0) != tc.global {
				raw, _ := json.Marshal(rows)
				t.Errorf("P2 relationship global/local distinction: %s", raw)
			}
		})
	}
}
