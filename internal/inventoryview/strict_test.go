package inventoryview

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestInventoryUnicodeEscapes(t *testing.T) {
	for _, raw := range []string{`"\ud800"`, `"\udc00"`, `"\ud800\u1234"`, `"\ud800x"`} {
		if e := checkUnicodeEscapes([]byte(raw)); e == nil {
			t.Fatalf("accepted unpaired surrogate: %s", raw)
		}
	}
	for _, raw := range []string{`"\ud83d\ude42"`, `"\\ud800"`, `"\"quoted\""`, `"\u754c"`} {
		if e := checkUnicodeEscapes([]byte(raw)); e != nil {
			t.Fatalf("valid string refused: %s: %v", raw, e)
		}
	}
}
func TestInventoryScopeAndNoBackingAccess(t *testing.T) {
	v := fixture()
	v["Dispositions"] = []any{object{"LeadID": "a", "Status": "UNAVAILABLE", "Reason": "retained gap"}}
	v["PartitionAccounting"] = object{"Denominator": "retained only", "Ranges": []any{object{"Ordinal": 0, "Completion": "UNKNOWN", "Unavailable": []any{"not captured"}}}}
	u := v["MixedTraces"].(map[string]any)["a"].(map[string]any)["RootUnit"].(map[string]any)
	u["URI"] = "file:///intentionally-nonexistent-inventory-reader-source.go"
	p := file(t, v)
	overview := run(t, p, "overview")
	hash := overview["snapshot"].(string)
	var rows []any
	for offset := 0; offset < 3; offset++ {
		out := run(t, p, "scope", "--offset", string(rune('0'+offset)), "--limit", "1", "--snapshot", hash)
		rows = append(rows, out["data"].(map[string]any)["records"].([]any)...)
	}
	b, _ := json.Marshal(rows)
	for _, want := range []string{"unseen", "retained gap", "not captured"} {
		if !strings.Contains(string(b), want) {
			t.Fatalf("lost scope uncertainty %s: %s", want, b)
		}
	}
	out := run(t, p, "source", "a")
	if out["data"].(map[string]any)["body"] != "A🙂界\nB" {
		t.Fatal("did not use embedded body")
	}
}
