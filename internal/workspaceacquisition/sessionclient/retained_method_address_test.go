package sessionclient

import (
	"encoding/json"
	"testing"
)

func TestRetainedMethodAddressPortability(t *testing.T) {
	for _, uri := range []string{"file:///synthetic/a.go", "file:///C:/synthetic/a.go", "file:///C:/space%20%25%20%23%20caf%C3%A9.go"} {
		for _, method := range []string{"source/prepareDocument", "textDocument/documentSymbol", "textDocument/prepareCallHierarchy", "textDocument/definition", "textDocument/references", "callHierarchy/incomingCalls", "callHierarchy/outgoingCalls"} {
			params := map[string]any{"textDocument": map[string]string{"uri": uri}}
			if method == "source/prepareDocument" {
				params = map[string]any{"uri": uri}
			} else if method == "callHierarchy/incomingCalls" || method == "callHierarchy/outgoingCalls" {
				params = map[string]any{"item": map[string]string{"uri": uri}}
			}
			raw, err := json.Marshal(params)
			if err != nil {
				t.Fatal(err)
			}
			got, err := SourceMethodAddressRetained(method, raw)
			if err != nil || got != uri {
				t.Fatalf("%s %s: %q %v", method, uri, got, err)
			}
			// The local entry must retain exactly its pre-existing local validator.
			local, localErr := SourceMethodAddress(method, raw)
			want, wantErr := methodAddress(method, raw)
			if local != want || (localErr == nil) != (wantErr == nil) {
				t.Fatal("local admission drift")
			}
		}
	}
	for _, raw := range []string{
		`{"textDocument":{"uri":"file://host/a"}}`,
		`{"textDocument":{"uri":"file:///a/../b"}}`,
		`{"textDocument":{"uri":"file:///a/%62"}}`,
		`{"textDocument":{"uri":"file:///a?"}}`,
		`{"textDocument":{"uri":"file:///a#"}}`,
		`{"textDocument":{"uri":"file:///C:relative/a"}}`,
		`{"textDocument":{"uri":"file:///a","uri":"file:///b"}}`,
		`{"textDocument":{"uri":"file:///a"},"uri":"file:///a"}`,
		`{"item":{"uri":"file:///a"}}`,
	} {
		if _, err := SourceMethodAddressRetained("textDocument/definition", []byte(raw)); err == nil {
			t.Fatalf("malformed address admitted: %s", raw)
		}
	}
}
