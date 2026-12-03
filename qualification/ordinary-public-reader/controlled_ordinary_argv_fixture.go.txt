//go:build darwin && lsp_trace_controlled_describe_fixture

package sessionruntime

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"lsp-trace/internal/lsp"
	"lsp-trace/internal/lspwire"
	"net/url"
	"os"
	"path/filepath"
)

// Fixed recursive declaration. No candidate, admission, or store access.
func OrdinaryQualificationStarter(root, uri string) func() (Starter, error) {
	used := false
	return func() (Starter, error) {
		if used || uri != (&url.URL{Scheme: "file", Path: filepath.Join(root, "a.go")}).String() {
			return nil, ErrPrivateDiscovery
		}
		used = true
		ir, iw := io.Pipe()
		or, ow := io.Pipe()
		c := &controlledDescribeChild{input: iw, serverInput: ir, output: or, serverOutput: ow, done: make(chan struct{}), closing: make(chan struct{})}
		fmt.Fprintln(os.Stderr, "ORDINARY_IO_PIPE")
		go c.serveOrdinaryQualification(uri)
		return &controlledDescribeStarter{child: c, root: root}, nil
	}
}
func (c *controlledDescribeChild) serveOrdinaryQualification(uri string) {
	defer close(c.done)
	defer c.serverOutput.Close()
	defer c.serverInput.Close()
	r := lspwire.NewReader(c.serverInput, lspwire.DefaultLimits())
	w := lspwire.NewWriter(c.serverOutput, lspwire.DefaultLimits())
	opened := false
	rng := func(a, b uint32) lsp.Range {
		return lsp.Range{Start: lsp.Position{Line: 1, Character: a}, End: lsp.Position{Line: 1, Character: b}}
	}
	site := rng(11, 12)
	a := lsp.CallHierarchyItem{Name: "A", Kind: 12, URI: uri, Range: rng(0, 16), SelectionRange: rng(5, 6)}
	for i := 0; i < 64; i++ {
		m, e := r.Read()
		if e != nil || m.Method == "exit" {
			return
		}
		var value any
		switch m.Method {
		case "initialize":
			value = map[string]any{"serverInfo": map[string]string{"name": "controlled-ordinary-pipe", "version": "fixture-1"}, "capabilities": map[string]any{"positionEncoding": "utf-16", "documentSymbolProvider": true, "referencesProvider": true, "definitionProvider": true, "callHierarchyProvider": true}}
		case "initialized", "$/cancelRequest":
			continue
		case "textDocument/didOpen":
			var p struct{ TextDocument struct{ URI, Text string } }
			if json.Unmarshal(m.Params, &p) != nil || p.TextDocument.URI != uri || p.TextDocument.Text != "package fixture\nfunc A() { A() }\n" {
				c.serveErr = errors.New("wrong supplied literal")
				return
			}
			opened = true
			continue
		case "shutdown":
			value = nil
		default:
			if !opened {
				c.serveErr = errors.New("query before open")
				return
			}
			switch m.Method {
			case "textDocument/documentSymbol":
				value = []lsp.DocumentSymbol{{Name: "A", Kind: 12, Range: a.Range, SelectionRange: a.SelectionRange}}
			case "textDocument/definition":
				value = []lsp.Location{}
			case "textDocument/references":
				value = []lsp.Location{{URI: uri, Range: &site}}
			case "textDocument/prepareCallHierarchy":
				value = []lsp.CallHierarchyItem{a}
			case "callHierarchy/incomingCalls":
				value = []lsp.CallHierarchyIncomingCall{{From: a, FromRanges: []lsp.Range{site}}}
			case "callHierarchy/outgoingCalls":
				value = []lsp.CallHierarchyOutgoingCall{{To: a, FromRanges: []lsp.Range{site}}}
			default:
				c.serveErr = errors.New("unexpected fixture method")
				return
			}
		}
		b, e := json.Marshal(value)
		if e != nil {
			return
		}
		if e = w.Write(lspwire.Message{JSONRPC: lspwire.Version, ID: m.ID, Result: b}); e != nil {
			return
		}
	}
	c.serveErr = errors.New("fixture frame bound")
}
