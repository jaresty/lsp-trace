//go:build darwin || linux

package applicationinventory

import (
	"encoding/json"
	"testing"
)

func TestPortableMemberBoundaries(t *testing.T) {
	receipt := []byte(`{"Judgment":{"target_role":"function","provided_behavior":{"value":"caller interpretation"},"boundary_contribution":"source only","consumer_need":{"status":"UNRESOLVED"},"limitations":["unverified"]}}`)
	for _, tc := range []struct {
		name, uri, body, call string
		valid                 bool
	}{
		{"nested", "file:///frozen/pkg/nested.ts", "function Outer() { Inner(); }", "Inner", true},
		{"quoted-call-not-evidence", "file:///frozen/pkg/nested.ts", `function Outer() { "Inner()"; }`, "", true},
		{"outside", "file:///frozen-other/pkg/nested.ts", "", "", false},
		{"encoded-traversal", "file:///frozen/%2e%2e/file.ts", "", "", false},
		{"remote", "file://remote/frozen/pkg/nested.ts", "", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw, _ := json.Marshal(map[string]any{"Unit": map[string]string{"URI": tc.uri, "Workspace": "/frozen", "Body": tc.body, "PositionEncoding": "utf-16"}})
			got, e := makePortableItem("/frozen", raw, receipt)
			if (e == nil) != tc.valid || tc.valid && (got.File != "pkg/nested.ts" || got.Observation.SoleCallSpelling != tc.call) {
				t.Fatalf("projection %+v error %v", got, e)
			}
		})
	}
	for _, text := range []string{"see /Users/me", "file:///private/tmp/a", `C:\\home\\a`, "first\nsecond"} {
		if portableText(text) {
			t.Fatalf("accepted path/control-bearing prose %q", text)
		}
	}
}
