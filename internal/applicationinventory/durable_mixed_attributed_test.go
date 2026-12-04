//go:build darwin || linux

package applicationinventory

import (
	"encoding/json"
	"lsp-trace/internal/scopejob"
	"strings"
	"testing"
)

func TestAttributedForm(t *testing.T) {
	for _, tc := range []struct {
		lang, body string
		known      bool
	}{
		{"typescript", "function A() { A(); }", true}, {"go", "func A() { B() }", true}, {"php", "function A() { A(); }", false}, {"go", "function A() { A(); }", false}, {"typescript", "func A() { A(); }", false}, {"typescript", "function A() { $this->A(); }", false}, {"typescript", `function A() { "A()"; }`, false}, {"go", "func A() { /* A() */ }", false}, {"typescript", "function A() { B(); C(); }", false}, {"typescript", "function A() { if(); }", false}, {"go", "func A() { return() }", false}} {
		t.Run(tc.lang+tc.body, func(t *testing.T) {
			o := portableObservation{End: portablePoint{Character: len(tc.body)}}
			attributeForm(&o, tc.lang, tc.body)
			if tc.known {
				if o.Excerpt != tc.body || o.Status != "OBSERVED_LEXICAL_FORM" {
					t.Fatal(o)
				}
			} else if o.Status != "UNKNOWN" || o.Excerpt != "" || o.SoleCallSpelling != "" {
				t.Fatal(o)
			}
		})
	}
}
func TestAttributedDisplayLabels(t *testing.T) {
	policy, e := scopejob.FreezeSelection([]string{"typescript"}, nil)
	if e != nil {
		t.Fatal(e)
	}
	receipt := []byte(`{"Judgment":{"target_role":"role","provided_behavior":{"value":"caller"},"consumer_need":{"status":"UNRESOLVED"},"boundary_contribution":"local","limitations":[]}}`)
	for _, label := range []string{"C:/pkg/a.ts", "CON.ts", "pkg/NUL.ts", "C:relative.ts"} {
		raw, _ := json.Marshal(map[string]any{"Unit": map[string]string{"URI": "file:///frozen/" + label, "Workspace": "/frozen", "PositionEncoding": "utf-16"}})
		item, e := projectPortableItem("/frozen", raw, receipt, policy)
		if e != nil || item.File != label {
			t.Fatal(label, item, e)
		}
	}
}
func TestLocalInventorySerializedLimit(t *testing.T) {
	v := &LocalInventory{Explanation: &portableExplanation{ReviewReason: "<&"}}
	b, _ := json.Marshal(v)
	v.Explanation.ReviewReason += strings.Repeat("a", localInventoryBytes-len(b))
	b, e := encodeLocalInventory(v)
	if e != nil || len(b) != localInventoryBytes {
		t.Fatal(len(b), e)
	}
	v.Explanation.ReviewReason += "a"
	if b, e = encodeLocalInventory(v); e == nil || b != nil {
		t.Fatal("accepted limit+1")
	}
}
