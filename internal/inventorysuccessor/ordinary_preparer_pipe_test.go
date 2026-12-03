//go:build darwin || linux

package inventorysuccessor

import (
	"encoding/json"
	"lsp-trace/internal/lsp"
	"lsp-trace/sessionruntime"
	"testing"
)

// A recursively called declaration has one nonempty R query and one actual
// native call slot. All three endpoints are inside the supplied source.
func OrdinaryPreparerPipeForTest(t *testing.T, uri, variant string) func() (sessionruntime.Starter, error) {
	a := retainedNativeItem(uri, "A", 16)
	site := lsp.Range{Start: lsp.Position{Line: 1, Character: 11}, End: lsp.Position{Line: 1, Character: 12}}
	p := newRetainedV3RawPipe(t, uri, uri, "A", func(method string, _ json.RawMessage, otherwise any) any {
		switch method {
		case "textDocument/definition":
			if variant == "ambiguous" || variant == "definition" {
				return []lsp.Location{{URI: uri, Range: &a.SelectionRange}}
			}
			return []lsp.Location{}
		case "textDocument/references":
			if variant == "definition" || variant == "empty" {
				return []lsp.Location{}
			}
			return []lsp.Location{{URI: uri, Range: &site}}
		case "callHierarchy/incomingCalls":
			return []lsp.CallHierarchyIncomingCall{{From: a, FromRanges: []lsp.Range{site}}}
		case "callHierarchy/outgoingCalls":
			return []lsp.CallHierarchyOutgoingCall{{To: a, FromRanges: []lsp.Range{site}}}
		}
		return otherwise
	}, true)
	return func() (sessionruntime.Starter, error) {
		p.mu.Lock()
		defer p.mu.Unlock()
		p.starts++
		if p.starts != 1 {
			t.Fatal("acquisition replay")
		}
		return discoveryKernelStarterV2{p}, nil
	}
}
