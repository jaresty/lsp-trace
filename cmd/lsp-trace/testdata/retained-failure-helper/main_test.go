package main

import (
	"bytes"
	"fmt"
	"strings"
	"testing"
)

func frame(s string) string { return fmt.Sprintf("Content-Length: %d\r\n\r\n%s", len(s), s) }
func TestControlledProtocolBuffers(t *testing.T) {
	init := frame(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`)
	ready := frame(`{"jsonrpc":"2.0","method":"initialized","params":{}}`)
	open := frame(`{"jsonrpc":"2.0","method":"textDocument/didOpen","params":{"textDocument":{"uri":"file:///b.go"}}}`)
	symbols := frame(`{"jsonrpc":"2.0","id":2,"method":"textDocument/documentSymbol","params":{"textDocument":{"uri":"file:///b.go"}}}`)
	good := init + ready + open + symbols
	for name, input := range map[string]string{"valid": good, "wrong-uri": strings.ReplaceAll(good, "file:///b.go", "file:///wrong.go"), "missing-initialize": ready + open + symbols, "missing-initialized": init + open + symbols, "missing-didOpen": init + ready + symbols, "duplicate-initialize": init + init + ready + open + symbols, "malformed": "Content-Length: 99999999\r\n\r\n", "entry-only": init + ready} {
		t.Run(name, func(t *testing.T) {
			var output bytes.Buffer
			calls := 0
			err := protocol(strings.NewReader(input), &output, "file:///b.go", func(id string) error {
				calls++
				if id != "2" {
					t.Fatal("wrong request ID")
				}
				return nil
			})
			if name == "valid" {
				if err != nil || calls != 1 || !strings.Contains(output.String(), `"documentSymbolProvider":true`) {
					t.Fatal("valid bounded handshake", err, calls)
				}
				t.Log("protocol A-pass: exact member documentSymbol")
			} else {
				if err == nil || calls != 0 {
					t.Fatal("protocol accepted violating sequence", err, calls)
				}
				t.Log("protocol A-fail:", name)
			}
		})
	}
}
