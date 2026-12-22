package sessionruntime

import (
	"encoding/json"
	"reflect"
	"testing"
)

// These ordinary readiness cases were previously mixed with the retired
// discovery diagnostic tests. They qualify provider JSON semantics, not that owner.
func TestInitializationJSONSemantics(t *testing.T) {
	for _, tc := range []struct {
		name, raw, value string
		reject           bool
	}{
		{"missing", `{}`, "", false},
		{"root-null", `null`, "", false},
		{"capabilities-null", `{"capabilities":null}`, "", false},
		{"encoding-null", `{"capabilities":{"positionEncoding":null}}`, "", false},
		{"utf8", `{"capabilities":{"positionEncoding":"utf-8"}}`, "utf-8", false},
		{"utf16", `{"capabilities":{"positionEncoding":"utf-16"}}`, "utf-16", false},
		{"utf32", `{"capabilities":{"positionEncoding":"utf-32"}}`, "utf-32", false},
		{"unknown", `{"capabilities":{"positionEncoding":"other"}}`, "other", false},
		{"empty-string", `{"capabilities":{"positionEncoding":""}}`, "", false},
		{"number", `{"capabilities":{"positionEncoding":4}}`, "", true},
		{"boolean", `{"capabilities":{"positionEncoding":true}}`, "", true},
		{"object", `{"capabilities":{"positionEncoding":{}}}`, "", true},
		{"array", `{"capabilities":{"positionEncoding":[]}}`, "", true},
		{"unrelated-after", `{"capabilities":{"positionEncoding":"utf-8"},"serverInfo":{"version":4}}`, "", true},
		{"unrelated-before", `{"serverInfo":{"name":false},"capabilities":{"positionEncoding":"utf-32"}}`, "", true},
		{"missing-with-error", `{"serverInfo":{"version":4}}`, "", true},
		{"bad-capabilities", `{"capabilities":true}`, "", true},
		{"bad-root", `[]`, "", true},
		{"syntax-after", `{"capabilities":{"positionEncoding":"utf-8"},`, "", true},
		{"syntax-field", `{"capabilities":{"positionEncoding":{bad}}}`, "", true},
		{"empty", ``, "", true},
		{"duplicate-invalid", `{"capabilities":{"positionEncoding":"utf-8","positionEncoding":4}}`, "", true},
		{"duplicate-valid-last", `{"capabilities":{"positionEncoding":4,"positionEncoding":"utf-8"}}`, "", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := decodeInitialization([]byte(tc.raw))
			// Exact original anonymous schema and field type preserve error signatures.
			var original struct {
				ServerInfo struct {
					Name    string `json:"name"`
					Version string `json:"version"`
				} `json:"serverInfo"`
				Capabilities struct {
					PositionEncoding        privateInitializationEncoding `json:"positionEncoding"`
					CallHierarchyProvider   json.RawMessage               `json:"callHierarchyProvider"`
					DocumentSymbolProvider  json.RawMessage               `json:"documentSymbolProvider"`
					WorkspaceSymbolProvider json.RawMessage               `json:"workspaceSymbolProvider"`
					DefinitionProvider      json.RawMessage               `json:"definitionProvider"`
					ReferencesProvider      json.RawMessage               `json:"referencesProvider"`
				} `json:"capabilities"`
			}
			originalErr := json.Unmarshal([]byte(tc.raw), &original)
			if (err != nil) != tc.reject || !reflect.DeepEqual(err, originalErr) || !reflect.DeepEqual(got, original) {
				t.Fatalf("INITIALIZATION_JSON: got=%+v err=%v original=%+v err=%v", got, err, original, originalErr)
			}
			if !tc.reject && got.Capabilities.PositionEncoding.Value != tc.value {
				t.Fatalf("INITIALIZATION_VALUE: %q", got.Capabilities.PositionEncoding.Value)
			}
		})
	}
}
