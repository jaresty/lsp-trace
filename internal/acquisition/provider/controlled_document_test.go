package provider

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"strings"
	"unicode/utf16"

	"lsp-trace/internal/lsp"
)

// Test peer only: parse the actual didOpen text, not disk or preassembled graph
// data. The tiny direct-function model is not a claim about real LSP semantics.
type controlledDocument struct {
	symbols []lsp.CallHierarchyItem
	calls   map[string][]string
}

func parseControlledDocument(open lsp.TextDocumentItem) (*controlledDocument, error) {
	if open.URI == "" || open.LanguageID != "go" || open.Version != 1 {
		return nil, fmt.Errorf("invalid actual didOpen: %+v", open)
	}
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, open.URI, open.Text, 0)
	if err != nil {
		return nil, err
	}
	lines := strings.Split(open.Text, "\n")
	position := func(pos token.Pos) lsp.Position {
		p := fset.Position(pos)
		return lsp.Position{Line: uint32(p.Line - 1), Character: uint32(len(utf16.Encode([]rune(lines[p.Line-1][:p.Column-1]))))}
	}
	d := &controlledDocument{calls: map[string][]string{}}
	for _, decl := range f.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok {
			continue
		}
		d.symbols = append(d.symbols, lsp.CallHierarchyItem{URI: open.URI, Name: fn.Name.Name, Kind: 12, Range: lsp.Range{Start: position(fn.Pos()), End: position(fn.End())}, SelectionRange: lsp.Range{Start: position(fn.Name.Pos()), End: position(fn.Name.End())}})
		if fn.Body != nil {
			ast.Inspect(fn.Body, func(node ast.Node) bool {
				if call, ok := node.(*ast.CallExpr); ok {
					if name, ok := call.Fun.(*ast.Ident); ok {
						d.calls[fn.Name.Name] = append(d.calls[fn.Name.Name], name.Name)
					}
				}
				return true
			})
		}
	}
	return d, nil
}
func (d *controlledDocument) reply(method string, position lsp.Position, item lsp.CallHierarchyItem, outside bool) any {
	var selected *lsp.CallHierarchyItem
	for i := range d.symbols {
		s := &d.symbols[i]
		if method == "callHierarchy/incomingCalls" || method == "callHierarchy/outgoingCalls" {
			if item.URI == s.URI && item.Name == s.Name && item.SelectionRange == s.SelectionRange {
				selected = s
			}
		} else if position == s.SelectionRange.Start {
			selected = s
		}
	}
	if method == "textDocument/documentSymbol" {
		symbols := []lsp.DocumentSymbol{}
		for _, s := range d.symbols {
			symbols = append(symbols, lsp.DocumentSymbol{Name: s.Name, Kind: s.Kind, Range: s.Range, SelectionRange: s.SelectionRange})
		}
		return symbols
	}
	if selected == nil {
		return []any{}
	}
	if method == "textDocument/prepareCallHierarchy" {
		return []lsp.CallHierarchyItem{*selected}
	}
	byName := map[string]lsp.CallHierarchyItem{}
	for _, s := range d.symbols {
		byName[s.Name] = s
	}
	if method == "textDocument/definition" || method == "callHierarchy/outgoingCalls" {
		definitions := []any{}
		calls := []lsp.CallHierarchyOutgoingCall{}
		for _, name := range d.calls[selected.Name] {
			if to, ok := byName[name]; ok {
				definitions = append(definitions, map[string]any{"uri": to.URI, "range": to.SelectionRange})
				if outside {
					to.URI = strings.ReplaceAll(to.URI, "main.go", "excluded.go")
				}
				calls = append(calls, lsp.CallHierarchyOutgoingCall{To: to, FromRanges: []lsp.Range{selected.SelectionRange}})
			}
		}
		if method == "textDocument/definition" {
			return definitions
		}
		return calls
	}
	references := []any{}
	calls := []lsp.CallHierarchyIncomingCall{}
	for _, from := range d.symbols {
		for _, to := range d.calls[from.Name] {
			if to == selected.Name {
				references = append(references, map[string]any{"uri": from.URI, "range": from.SelectionRange})
				calls = append(calls, lsp.CallHierarchyIncomingCall{From: from, FromRanges: []lsp.Range{from.SelectionRange}})
			}
		}
	}
	if method == "textDocument/references" {
		return references
	}
	if method == "callHierarchy/incomingCalls" {
		return calls
	}
	return []any{}
}
