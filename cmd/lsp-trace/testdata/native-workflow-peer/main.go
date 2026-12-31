// A standalone stdlib-only protocol peer, not an acquisition implementation.
package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
)

func rangeAt(line, start, end int) map[string]any {
	return map[string]any{"start": map[string]int{"line": line, "character": start}, "end": map[string]int{"line": line, "character": end}}
}

// Document symbols retain full declarations. Call hierarchy independently
// reports identifier extents, with the same full selection range in both.
func documentSymbol(name string, line int) map[string]any {
	end := len("func Caller() int { return Callee() }")
	if line == 2 {
		end = len("func Callee() int { return 7 }")
	}
	return map[string]any{"name": name, "kind": 12, "range": rangeAt(line, 0, end), "selectionRange": rangeAt(line, 5, 11)}
}

func hierarchyItem(uri, name string, line int) map[string]any {
	return map[string]any{"name": name, "kind": 12, "uri": uri, "range": rangeAt(line, 5, 11), "selectionRange": rangeAt(line, 5, 11)}
}

func main() {
	reader := bufio.NewReader(os.Stdin)
	for {
		n := 0
		for {
			line, err := reader.ReadString('\n')
			if err != nil {
				return
			}
			if line == "\r\n" {
				break
			}
			if strings.HasPrefix(line, "Content-Length: ") {
				n, err = strconv.Atoi(strings.TrimSpace(strings.TrimPrefix(line, "Content-Length: ")))
				if err != nil || n < 0 {
					os.Exit(2)
				}
			}
		}
		raw := make([]byte, n)
		if _, err := io.ReadFull(reader, raw); err != nil {
			os.Exit(2)
		}
		var m struct {
			ID     json.RawMessage
			Method string
			Params struct {
				TextDocument struct{ URI string }
				Position     struct{ Line int }
				Item         struct{ URI, Name string }
			}
		}
		if json.Unmarshal(raw, &m) != nil {
			os.Exit(2)
		}
		if m.Method == "exit" {
			return
		}
		if len(m.ID) == 0 {
			continue
		}
		var result any
		switch m.Method {
		case "initialize":
			result = map[string]any{"capabilities": map[string]any{"positionEncoding": "utf-16", "documentSymbolProvider": true, "callHierarchyProvider": true}}
		case "textDocument/documentSymbol":
			result = []any{}
			if strings.HasSuffix(m.Params.TextDocument.URI, "/tiny.go") {
				result = []any{documentSymbol("Caller", 1), documentSymbol("Callee", 2)}
			}
		case "textDocument/prepareCallHierarchy":
			result = []any{}
			if strings.HasSuffix(m.Params.TextDocument.URI, "/tiny.go") && (m.Params.Position.Line == 1 || m.Params.Position.Line == 2) {
				name := "Caller"
				if m.Params.Position.Line == 2 {
					name = "Callee"
				}
				result = []any{hierarchyItem(m.Params.TextDocument.URI, name, m.Params.Position.Line)}
			}
		case "callHierarchy/outgoingCalls":
			result = []any{}
			if strings.HasSuffix(m.Params.Item.URI, "/tiny.go") && m.Params.Item.Name == "Caller" {
				result = []any{map[string]any{"to": hierarchyItem(m.Params.Item.URI, "Callee", 2), "fromRanges": []any{rangeAt(1, 27, 33)}}}
			}
		case "shutdown":
		default:
			body := fmt.Sprintf(`{"jsonrpc":"2.0","id":%s,"error":{"code":-32601,"message":"unexpected fixture method"}}`, m.ID)
			fmt.Fprintf(os.Stdout, "Content-Length: %d\r\n\r\n%s", len(body), body)
			continue
		}
		body, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": m.ID, "result": result})
		if err != nil {
			os.Exit(2)
		}
		fmt.Fprintf(os.Stdout, "Content-Length: %d\r\n\r\n%s", len(body), body)
	}
}
