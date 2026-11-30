//go:build darwin || linux

package inventorysuccessor

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"lsp-trace/internal/lsp"
	"lsp-trace/internal/lspwire"
	"testing"
)

type retainedV3RawResult string

// Separate controlled fixture: frame the raw value without json.Marshal compaction.
func newRetainedV3RawPipe(t *testing.T, a, b, symbolName string, reply func(string, json.RawMessage, any) any, allFamilies ...bool) *retainedNativePipe {
	t.Helper()
	input, stdin := io.Pipe()
	stdout, output := io.Pipe()
	p := &retainedNativePipe{discoveryKernelChildV2: &discoveryKernelChildV2{input: input, stdin: stdin, stdout: stdout, output: output}, done: make(chan struct{})}
	if len(allFamilies) > 0 {
		p.allFamilies = allFamilies[0]
	}
	if len(allFamilies) > 1 {
		p.twoSymbols = allFamilies[1]
	}
	t.Cleanup(func() { p.Close() })
	go func() {
		defer close(p.done)
		reader := lspwire.NewReader(input, lspwire.DefaultLimits())
		for {
			m, err := reader.Read()
			if err != nil || m.Method == "exit" {
				return
			}
			if len(m.ID) == 0 {
				if m.Method == "textDocument/didOpen" {
					p.mu.Lock()
					p.supplies = append(p.supplies, bytes.Clone(m.Params))
					p.mu.Unlock()
				}
				continue
			}
			var value any
			ai, bi := retainedNativeItem(a, "A", 16), retainedNativeItem(b, "B", 11)
			if p.twoSymbols {
				var params struct {
					Position lsp.Position           `json:"position"`
					Item     *lsp.CallHierarchyItem `json:"item"`
				}
				_ = json.Unmarshal(m.Params, &params)
				if params.Item != nil {
					params.Position = params.Item.SelectionRange.Start
				}
				// Each retained operation supplies one file: keep both endpoints
				// inside that actual source, rather than widening original custody.
				ai.Name = symbolName
				secondName := "C"
				if symbolName == "B" {
					secondName = "D"
				}
				bi = retainedNativeItem(a, secondName, 16)
				bi.Range.Start.Line = 2
				bi.Range.End.Line = 2
				bi.SelectionRange.Start.Line = 2
				bi.SelectionRange.End.Line = 2
				if params.Position.Line == 2 {
					bi = retainedNativeItem(a, symbolName, 16)
					ai.Name = secondName
					ai.Range.Start.Line = 2
					ai.Range.End.Line = 2
					ai.SelectionRange.Start.Line = 2
					ai.SelectionRange.End.Line = 2
				}
			}
			switch m.Method {
			case "initialize":
				value = map[string]any{"serverInfo": map[string]any{"name": "retained-native-pipe", "version": "1"}, "capabilities": map[string]any{"positionEncoding": "utf-16", "documentSymbolProvider": true, "definitionProvider": true, "callHierarchyProvider": true}}
				if p.allFamilies {
					value.(map[string]any)["capabilities"].(map[string]any)["referencesProvider"] = true
				}
			case "shutdown":
				value = nil
			case "textDocument/documentSymbol":
				value = []lsp.DocumentSymbol{{Name: symbolName, Kind: ai.Kind, Range: ai.Range, SelectionRange: ai.SelectionRange}}
				if p.twoSymbols {
					second := value.([]lsp.DocumentSymbol)[0]
					second.Name = "C"
					if symbolName == "B" {
						second.Name = "D"
					}
					second.Range.Start.Line = 2
					second.Range.End.Line = 2
					second.SelectionRange.Start.Line = 2
					second.SelectionRange.End.Line = 2
					value = append(value.([]lsp.DocumentSymbol), second)
				}
			case "textDocument/definition":
				r := bi.SelectionRange
				value = []lsp.Location{{URI: b, Range: &r}}
			case "textDocument/references":
				if !p.allFamilies {
					return
				}
				r := bi.SelectionRange
				value = []lsp.Location{{URI: b, Range: &r}, {URI: b, Range: &r}}
			case "textDocument/prepareCallHierarchy":
				value = []lsp.CallHierarchyItem{ai}
			case "callHierarchy/incomingCalls":
				value = []lsp.CallHierarchyIncomingCall{{From: bi, FromRanges: []lsp.Range{bi.SelectionRange, bi.SelectionRange}}}
			case "callHierarchy/outgoingCalls":
				r := retainedNativeRange(11, 12)
				r.Start.Line = ai.Range.Start.Line
				r.End.Line = ai.Range.Start.Line
				value = []lsp.CallHierarchyOutgoingCall{{To: bi, FromRanges: []lsp.Range{r, r}}}
			default:
				return // Unexpected traffic cannot be mistaken for an empty success.
			}
			if reply != nil {
				value = reply(m.Method, m.Params, value)
			}
			result, err := json.Marshal(value)
			if raw, ok := value.(retainedV3RawResult); ok {
				result = []byte(raw)
				err = nil
			}
			if err != nil {
				return
			}
			var id uint64
			if json.Unmarshal(m.ID, &id) != nil {
				return
			}
			p.mu.Lock()
			p.requests = append(p.requests, retainedNativeWire{id, m.Method, bytes.Clone(m.Params), bytes.Clone(result)})
			p.mu.Unlock()
			body := fmt.Sprintf("{\"jsonrpc\":\"2.0\",\"id\":%s,\"result\":%s}", m.ID, result)
			if _, err := fmt.Fprintf(output, "Content-Length: %d\r\n\r\n%s", len(body), body); err != nil {
				return
			}
		}
	}()
	return p
}
