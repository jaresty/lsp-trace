package sessionruntime

import (
	"fmt"
	"testing"
)

func TestPrivateDirectionalOriginalV3FrameParsingPure(t *testing.T) {
	frame := func(body string) []byte { return []byte(fmt.Sprintf("Content-Length: %d\r\n\r\n%s", len(body), body)) }
	for _, tc := range []struct {
		name, body string
		valid      bool
	}{
		{"request", `{"jsonrpc":"2.0","id":1,"method":"x","params":{}}`, true},
		{"response-null", `{"jsonrpc":"2.0","id":1,"result":null}`, true},
		{"notification", `{"jsonrpc":"2.0","method":"x"}`, true},
		{"missing-version", `{"id":1,"result":[]}`, false},
		{"duplicate-version", `{"jsonrpc":"2.0","jsonrpc":"2.0","id":1,"result":[]}`, false},
		{"duplicate-nested", `{"jsonrpc":"2.0","id":1,"result":{"x":1,"x":1}}`, false},
		{"missing-id", `{"jsonrpc":"2.0","result":[]}`, false},
		{"result-and-error", `{"jsonrpc":"2.0","id":1,"result":[],"error":null}`, false},
		{"request-result", `{"jsonrpc":"2.0","id":1,"method":"x","params":{},"result":[]}`, false},
		{"response-params", `{"jsonrpc":"2.0","id":1,"params":{},"result":[]}`, false},
		{"null-method", `{"jsonrpc":"2.0","id":1,"method":null,"result":[]}`, false},
		{"missing-result", `{"jsonrpc":"2.0","id":1}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, ok := directionalOriginalMessageV3(frame(tc.body))
			if ok != tc.valid {
				t.Fatal("strict presence/duplicate guard")
			}
		})
	}
	for _, raw := range [][]byte{append(frame(`{"jsonrpc":"2.0","id":1,"result":[]}`), 'x'), append([]byte("Content-Length: 2\r\n"), frame(`{"jsonrpc":"2.0","id":1,"result":[]}`)...)} {
		if _, ok := directionalOriginalMessageV3(raw); ok {
			t.Fatal("trailing/duplicate header")
		}
	}
}
