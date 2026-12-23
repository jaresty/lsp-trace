// Command fake-lsp is a non-production deterministic LSP fixture.
package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"

	"lsp-trace/internal/lspwire"
)

const (
	maxStderrBytes        = 4096
	fixtureCrashCode      = 86
	fixtureInputErrorCode = 2
	methodNotFoundCode    = -32601
)

var fixtureLimits = lspwire.Limits{MaxBodyBytes: (32 << 20) + 1, MaxHeaderBytes: 8 << 10}

type cappedWriter struct {
	w         io.Writer
	remaining int
}

func (w *cappedWriter) Write(p []byte) (int, error) {
	original := len(p)
	if len(p) > w.remaining {
		p = p[:w.remaining]
	}
	if len(p) > 0 {
		if _, err := w.w.Write(p); err != nil {
			return 0, err
		}
		w.remaining -= len(p)
	}
	return original, nil
}

type resultParams struct {
	Result json.RawMessage `json:"result"`
}
type barrierParams struct {
	Label string `json:"label"`
}
type lateReplyParams struct {
	ID     json.RawMessage `json:"id"`
	Result json.RawMessage `json:"result"`
}
type stderrParams struct {
	Text string `json:"text"`
}

func response(id, result json.RawMessage) lspwire.Message {
	if result == nil {
		result = json.RawMessage(`null`)
	}
	return lspwire.Message{JSONRPC: lspwire.Version, ID: id, Result: result}
}

func framedMessageLength(m lspwire.Message) (int, error) {
	body, err := json.Marshal(m)
	if err != nil {
		return 0, err
	}
	return len(body) + len(fmt.Sprintf("Content-Length: %d\r\n\r\n", len(body))), nil
}

func paddedResultFrame(id json.RawMessage, prefix, suffix string, target int) (json.RawMessage, error) {
	padding := target - len(prefix) - len(suffix)
	for attempts := 0; attempts < 4 && padding >= 0; attempts++ {
		result := json.RawMessage(prefix + strings.Repeat("x", padding) + suffix)
		got, err := framedMessageLength(response(id, result))
		if err != nil {
			return nil, err
		}
		if got == target {
			return result, nil
		}
		padding += target - got
	}
	return nil, errors.New("exact padded response frame unavailable")
}

func paddedIncomingItem(item string, target int) (string, error) {
	const prefix = `,"padding":"`
	for padding, attempts := target-len(item)-len(prefix)-2, 0; attempts < 4 && padding >= 0; attempts++ {
		candidate := strings.TrimSuffix(item, "}}") + prefix + strings.Repeat("x", padding) + `"}}`
		params := json.RawMessage(`{"item":` + candidate + `}`)
		got, err := framedMessageLength(lspwire.Message{JSONRPC: lspwire.Version, ID: json.RawMessage(`4`), Method: "callHierarchy/incomingCalls", Params: params})
		if err != nil {
			return "", err
		}
		if got == target {
			return candidate, nil
		}
		padding += target - got
	}
	return "", errors.New("exact padded incoming request unavailable")
}

func claimDirectionalHangOnce(direction string) bool {
	if os.Getenv("LSP_TRACE_FAKE_LSP_DIRECTIONAL_HANG_ONCE") != direction {
		return false
	}
	marker, err := os.OpenFile(os.Getenv("LSP_TRACE_FAKE_LSP_DIRECTIONAL_ONCE"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return false
	}
	_ = marker.Close()
	return true
}

// Readers treat an existing malformed marker as corruption. Keep the public
// name untouched until the complete marker has been written and closed.
func publishSchedulingMarker(path string) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".fake-lsp-scheduled-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err := f.WriteString("scheduled\n"); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

func run(stdin io.Reader, stdout, stderr io.Writer) int {
	errout := &cappedWriter{w: stderr, remaining: maxStderrBytes}
	if socket := os.Getenv("LSP_TRACE_FAKE_LSP_SCHEDULE_BARRIER"); socket != "" {
		conn, err := net.Dial("unix", socket)
		if err != nil {
			fmt.Fprintf(errout, "fake-lsp scheduling barrier: %v\n", err)
			return fixtureInputErrorCode
		}
		if _, err := conn.Write([]byte("scheduled\n")); err != nil {
			_ = conn.Close()
			fmt.Fprintf(errout, "fake-lsp scheduling barrier: %v\n", err)
			return fixtureInputErrorCode
		}
		var release [1]byte
		if _, err := io.ReadFull(conn, release[:]); err != nil || release[0] != 1 {
			_ = conn.Close()
			fmt.Fprintf(errout, "fake-lsp scheduling barrier release: %v\n", err)
			return fixtureInputErrorCode
		}
		_ = conn.Close()
	}
	trace := func(event string) {
		if path := os.Getenv("LSP_TRACE_FAKE_LSP_TRACE"); path != "" {
			if f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600); err == nil {
				_, _ = fmt.Fprintln(f, event)
				_ = f.Close()
			}
		}
	}
	trace("spawn")
	if marker := os.Getenv("LSP_TRACE_FAKE_LSP_SCHEDULED"); marker != "" {
		if err := publishSchedulingMarker(marker); err != nil {
			fmt.Fprintf(errout, "fake-lsp scheduling marker: %v\n", err)
			return fixtureInputErrorCode
		}
	}
	r := lspwire.NewReader(stdin, fixtureLimits)
	w := lspwire.NewWriter(stdout, fixtureLimits)
	hanging := map[string]json.RawMessage{}
	directionalPlusOneUsed := false
	directionalPlusOneOwner := false
	documentURI := "file:///fixture/main.go"
	for {
		m, err := r.Read()
		if errors.Is(err, io.EOF) {
			return 0
		}
		if err != nil {
			fmt.Fprintf(errout, "fake-lsp fixture input error: %v\n", err)
			return fixtureInputErrorCode
		}
		if m.Method != "" {
			trace(m.Method)
		}
		switch m.Method {
		case "initialize":
			result := json.RawMessage(`{"capabilities":{"positionEncoding":"utf-16","callHierarchyProvider":true,"documentSymbolProvider":true},"serverInfo":{"name":"fake-lsp-fixture","version":"1"}}`)
			if os.Getenv("LSP_TRACE_FAKE_LSP_EMPTY_LOCATIONS") == "1" {
				result = json.RawMessage(`{"capabilities":{"positionEncoding":"utf-16","callHierarchyProvider":true,"documentSymbolProvider":true,"definitionProvider":true,"referencesProvider":true},"serverInfo":{"name":"fake-lsp-fixture","version":"1"}}`)
			}
			if err := w.Write(response(m.ID, result)); err != nil {
				fmt.Fprintln(errout, err)
				return fixtureInputErrorCode
			}
		case "shutdown":
			if err := w.Write(response(m.ID, nil)); err != nil {
				fmt.Fprintln(errout, err)
				return fixtureInputErrorCode
			}
		case "exit":
			return 0
		case "textDocument/didOpen":
			var p struct {
				TextDocument struct {
					URI string `json:"uri"`
				} `json:"textDocument"`
			}
			if json.Unmarshal(m.Params, &p) == nil && p.TextDocument.URI != "" {
				documentURI = p.TextDocument.URI
			}
		case "textDocument/documentSymbol":
			var p struct {
				TextDocument struct {
					URI string `json:"uri"`
				} `json:"textDocument"`
			}
			_ = json.Unmarshal(m.Params, &p)
			if p.TextDocument.URI != "" {
				documentURI = p.TextDocument.URI
			}
			mode := os.Getenv("LSP_TRACE_FAKE_LSP_DOCUMENT_SYMBOL")
			if mode == "hang" {
				hanging[string(m.ID)] = append(json.RawMessage(nil), m.ID...)
				continue
			}
			rng := `{"start":{"line":0,"character":0},"end":{"line":0,"character":4}}`
			selectionRange := rng
			name := "leaf"
			if mode == "process-target" {
				rng = `{"start":{"line":2,"character":0},"end":{"line":4,"character":1}}`
				selectionRange = `{"start":{"line":2,"character":5},"end":{"line":2,"character":11}}`
				name = "Target"
				if len(documentURI) >= len("peer.go") && documentURI[len(documentURI)-len("peer.go"):] == "peer.go" {
					name = "Peer"
					rng = `{"start":{"line":2,"character":0},"end":{"line":2,"character":14}}`
					selectionRange = `{"start":{"line":2,"character":5},"end":{"line":2,"character":9}}`
				}
			}
			if mode == "mismatch" {
				name = "other"
			}
			result := json.RawMessage(fmt.Sprintf(`[{"name":%q,"kind":12,"range":%s,"selectionRange":%s}]`, name, rng, selectionRange))
			if mode == "hierarchical" {
				result = json.RawMessage(`[{"name":"document","kind":2,"range":{"start":{"line":0,"character":0},"end":{"line":20,"character":0}},"selectionRange":{"start":{"line":0,"character":0},"end":{"line":0,"character":0}},"children":[{"name":"leaf","kind":12,"range":{"start":{"line":0,"character":0},"end":{"line":0,"character":4}},"selectionRange":{"start":{"line":0,"character":0},"end":{"line":0,"character":4}}},{"name":"peer","kind":12,"range":{"start":{"line":2,"character":0},"end":{"line":2,"character":4}},"selectionRange":{"start":{"line":2,"character":0},"end":{"line":2,"character":4}}},{"name":"Nested","kind":5,"range":{"start":{"line":4,"character":0},"end":{"line":10,"character":0}},"selectionRange":{"start":{"line":4,"character":0},"end":{"line":4,"character":6}},"children":[{"name":"hidden","kind":6,"range":{"start":{"line":5,"character":0},"end":{"line":5,"character":6}},"selectionRange":{"start":{"line":5,"character":0},"end":{"line":5,"character":6}}}]}]}]`)
			}
			if mode == "invalid" {
				result = json.RawMessage(`[{"name":null}]`)
			}
			if err := w.Write(response(m.ID, result)); err != nil {
				fmt.Fprintln(errout, err)
				return fixtureInputErrorCode
			}
		case "textDocument/prepareCallHierarchy":
			var p struct {
				TextDocument struct {
					URI string `json:"uri"`
				} `json:"textDocument"`
				Position struct {
					Line      int `json:"line"`
					Character int `json:"character"`
				} `json:"position"`
			}
			_ = json.Unmarshal(m.Params, &p)
			if p.TextDocument.URI != "" {
				documentURI = p.TextDocument.URI
			}
			if os.Getenv("LSP_TRACE_FAKE_LSP_HANG_PREPARE") == "1" {
				hanging[string(m.ID)] = append(json.RawMessage(nil), m.ID...)
				continue
			}
			uri, _ := json.Marshal(documentURI)
			name, line, endLine, endCharacter, selectionStart, selectionEnd := "leaf", 0, 0, 4, 0, 4
			mode := os.Getenv("LSP_TRACE_FAKE_LSP_DOCUMENT_SYMBOL")
			if mode == "hierarchical" && p.Position.Line == 2 {
				name, line, endLine = "peer", 2, 2
			}
			if mode == "process-target" {
				name, line, endLine, endCharacter, selectionStart, selectionEnd = "Target", p.Position.Line, 4, 1, 5, 11
				if len(documentURI) >= len("peer.go") && documentURI[len(documentURI)-len("peer.go"):] == "peer.go" {
					name, endLine, endCharacter, selectionEnd = "Peer", p.Position.Line, 14, 9
				}
			}
			item := fmt.Sprintf(`{"name":%q,"kind":12,"uri":%s,"range":{"start":{"line":%d,"character":0},"end":{"line":%d,"character":%d}},"selectionRange":{"start":{"line":%d,"character":%d},"end":{"line":%d,"character":%d}},"data":{"fixture":%q}}`, name, uri, line, endLine, endCharacter, line, selectionStart, line, selectionEnd, name)
			directionalLimitMode := os.Getenv("LSP_TRACE_FAKE_LSP_DIRECTIONAL_LIMIT")
			if (directionalLimitMode == "incoming-retained-plus-one" || os.Getenv("LSP_TRACE_FAKE_LSP_DIRECTIONAL_MALFORMED") == "incoming-object") && !directionalPlusOneOwner {
				marker, err := os.OpenFile(os.Getenv("LSP_TRACE_FAKE_LSP_DIRECTIONAL_ONCE"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
				if err == nil {
					directionalPlusOneOwner = true
					_ = marker.Close()
				}
			}
			if directionalLimitMode == "incoming-retained-exact" || directionalPlusOneOwner {
				// Keep each frame below the 16 MiB wire ceiling while making the retained
				// request and response pair total exactly 32 MiB, or exactly one byte more.
				var err error
				item, err = paddedIncomingItem(item, 16<<20)
				if err != nil {
					fmt.Fprintln(errout, err)
					return fixtureInputErrorCode
				}
			}
			result := json.RawMessage("[" + item + "]")
			if err := w.Write(response(m.ID, result)); err != nil {
				fmt.Fprintln(errout, err)
				return fixtureInputErrorCode
			}
		case "textDocument/definition", "textDocument/references":
			if os.Getenv("LSP_TRACE_FAKE_LSP_EMPTY_LOCATIONS") == "1" {
				if err := w.Write(response(m.ID, json.RawMessage(`[]`))); err != nil {
					return fixtureInputErrorCode
				}
			} else {
				_ = w.Write(lspwire.Message{JSONRPC: lspwire.Version, ID: m.ID, Error: &lspwire.RPCError{Code: methodNotFoundCode, Message: "fixture method not found"}})
			}
		case "callHierarchy/outgoingCalls":
			if os.Getenv("LSP_TRACE_FAKE_LSP_UNAVAILABLE_CALLS") == "outgoing" {
				_ = w.Write(lspwire.Message{JSONRPC: lspwire.Version, ID: m.ID, Error: &lspwire.RPCError{Code: methodNotFoundCode, Message: "fixture outgoing unavailable HARMLESS_PROVIDER_DETAIL_4634"}})
				continue
			}
			if os.Getenv("LSP_TRACE_FAKE_LSP_ACQUISITION") == "hang-outgoing" || claimDirectionalHangOnce("outgoing") {
				hanging[string(m.ID)] = append(json.RawMessage(nil), m.ID...)
				continue
			}
			var p struct {
				Item struct {
					Name string `json:"name"`
					URI  string `json:"uri"`
				} `json:"item"`
			}
			_ = json.Unmarshal(m.Params, &p)
			result := json.RawMessage(`[]`)
			// Closed, bounded completion fixtures; no arbitrary fanout input.
			if mode := os.Getenv("LSP_TRACE_FAKE_LSP_COMPLETION"); p.Item.Name == "Peer" && (mode == "boundary" || mode == "cap") {
				count := 1
				if mode == "cap" {
					count = 31
				}
				rows := make([]json.RawMessage, 0, count)
				for i := 0; i < count; i++ {
					rows = append(rows, json.RawMessage(fmt.Sprintf(`{"to":{"name":"Callee%02d","kind":12,"uri":%q,"range":{"start":{"line":%d,"character":0},"end":{"line":%d,"character":18}},"selectionRange":{"start":{"line":%d,"character":5},"end":{"line":%d,"character":13}}},"fromRanges":[{"start":{"line":2,"character":0},"end":{"line":2,"character":4}}]}`, i, p.Item.URI, i+4, i+4, i+4, i+4)))
				}
				result, _ = json.Marshal(rows)
			}
			if os.Getenv("LSP_TRACE_FAKE_LSP_DOCUMENT_SYMBOL") == "process-target" && p.Item.Name == "Target" {
				peerURI := p.Item.URI
				if slash := strings.LastIndex(peerURI, "/"); slash >= 0 {
					peerURI = peerURI[:slash+1] + "peer.go"
				}
				result = json.RawMessage(fmt.Sprintf(`[{"to":{"name":"Peer","kind":12,"uri":%q,"range":{"start":{"line":2,"character":0},"end":{"line":2,"character":14}},"selectionRange":{"start":{"line":2,"character":5},"end":{"line":2,"character":9}},"data":{"fixture":"Peer"}},"fromRanges":[{"start":{"line":3,"character":1},"end":{"line":3,"character":5}}]}]`, peerURI))
			}
			if err := w.Write(response(m.ID, result)); err != nil {
				fmt.Fprintln(errout, err)
				return fixtureInputErrorCode
			}
		case "callHierarchy/incomingCalls":
			if os.Getenv("LSP_TRACE_FAKE_LSP_UNAVAILABLE_CALLS") == "incoming" {
				_ = w.Write(lspwire.Message{JSONRPC: lspwire.Version, ID: m.ID, Error: &lspwire.RPCError{Code: methodNotFoundCode, Message: "fixture incoming unavailable HARMLESS_PROVIDER_DETAIL_4634"}})
				continue
			}
			if claimDirectionalHangOnce("incoming") {
				hanging[string(m.ID)] = append(json.RawMessage(nil), m.ID...)
				continue
			}
			var p struct {
				Item struct {
					Name string `json:"name"`
				} `json:"item"`
			}
			_ = json.Unmarshal(m.Params, &p)
			result := json.RawMessage(`[]`)
			if os.Getenv("LSP_TRACE_FAKE_LSP_DIRECTIONAL_MALFORMED") == "incoming-object" && directionalPlusOneOwner {
				result = json.RawMessage(`{}`)
			} else if p.Item.Name == "leaf" {
				uri, _ := json.Marshal(documentURI)
				result = json.RawMessage(fmt.Sprintf(`[{"from":{"name":"caller","kind":12,"uri":%s,"range":{"start":{"line":2,"character":0},"end":{"line":2,"character":6}},"selectionRange":{"start":{"line":2,"character":0},"end":{"line":2,"character":6}},"data":{"fixture":"caller"}},"fromRanges":[{"start":{"line":2,"character":1},"end":{"line":2,"character":2}}]}]`, uri))
			}
			directionalLimitMode := os.Getenv("LSP_TRACE_FAKE_LSP_DIRECTIONAL_LIMIT")
			if directionalLimitMode == "incoming-retained-exact" || (directionalLimitMode == "incoming-retained-plus-one" && directionalPlusOneOwner && !directionalPlusOneUsed) {
				directionalPlusOneUsed = true
				requestLength, err := framedMessageLength(m)
				if err != nil {
					fmt.Fprintln(errout, err)
					return fixtureInputErrorCode
				}
				combinedTarget := 32 << 20
				if directionalLimitMode == "incoming-retained-plus-one" {
					combinedTarget++
				}
				responseTarget := combinedTarget - requestLength
				result, err = paddedResultFrame(m.ID, `[{"from":{"name":"caller","kind":12,"uri":"file:///fixture.go","range":{"start":{"line":0,"character":0},"end":{"line":0,"character":1}},"selectionRange":{"start":{"line":0,"character":0},"end":{"line":0,"character":1}},"data":{"padding":"`, `"}},"fromRanges":[]}]`, responseTarget)
				if err != nil {
					fmt.Fprintln(errout, err)
					return fixtureInputErrorCode
				}
			}
			if err := w.Write(response(m.ID, result)); err != nil {
				fmt.Fprintln(errout, err)
				return fixtureInputErrorCode
			}
		case "fixture/reply":
			var p resultParams
			if json.Unmarshal(m.Params, &p) != nil {
				p.Result = json.RawMessage(`null`)
			}
			if err := w.Write(response(m.ID, p.Result)); err != nil {
				fmt.Fprintln(errout, err)
				return fixtureInputErrorCode
			}
		case "fixture/barrier":
			var p barrierParams
			_ = json.Unmarshal(m.Params, &p)
			result, _ := json.Marshal(struct {
				Barrier string `json:"barrier"`
			}{p.Label})
			if err := w.Write(response(m.ID, result)); err != nil {
				fmt.Fprintln(errout, err)
				return fixtureInputErrorCode
			}
		case "fixture/hang":
			hanging[string(m.ID)] = append(json.RawMessage(nil), m.ID...)
		case "$/cancelRequest":
			var p struct {
				ID json.RawMessage `json:"id"`
			}
			if json.Unmarshal(m.Params, &p) == nil {
				params, _ := json.Marshal(struct {
					ID json.RawMessage `json:"id"`
				}{p.ID})
				_ = w.Write(lspwire.Message{JSONRPC: lspwire.Version, Method: "fixture/cancelObserved", Params: params})
			}
		case "fixture/lateReply":
			var p lateReplyParams
			if json.Unmarshal(m.Params, &p) == nil {
				if id, ok := hanging[string(p.ID)]; ok {
					_ = w.Write(response(id, p.Result))
					delete(hanging, string(p.ID))
				}
			}
		case "fixture/malformed":
			_, _ = io.WriteString(stdout, "Content-Length: nope\r\n\r\n{}")
		case "fixture/stderr":
			var p stderrParams
			_ = json.Unmarshal(m.Params, &p)
			_, _ = io.WriteString(errout, p.Text)
		case "fixture/crash":
			return fixtureCrashCode
		default:
			if len(m.ID) > 0 {
				_ = w.Write(lspwire.Message{JSONRPC: lspwire.Version, ID: m.ID, Error: &lspwire.RPCError{Code: methodNotFoundCode, Message: "fixture method not found"}})
			}
		}
	}
}

func main() { os.Exit(run(os.Stdin, os.Stdout, os.Stderr)) }
