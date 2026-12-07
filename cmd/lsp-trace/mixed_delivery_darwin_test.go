//go:build darwin && lsp_trace_controlled_describe_fixture

package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"lsp-trace/internal/acquisition"
	"lsp-trace/internal/programc"
	rg "lsp-trace/internal/referencegrouping"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func verifyMixedDelivery(t *testing.T, path, workspace, home string) {
	t.Helper()
	raw, e := os.ReadFile(path)
	if e != nil {
		t.Fatal(e)
	}
	copyPath := filepath.Join(t.TempDir(), "inventory.json")
	if e = os.WriteFile(copyPath, raw, 0600); e != nil {
		t.Fatal(e)
	}
	for _, dir := range []string{workspace, home} {
		if e = os.RemoveAll(dir); e != nil {
			t.Fatal(e)
		}
	}
	raw, e = os.ReadFile(copyPath)
	if e != nil {
		t.Fatal(e)
	}
	var d struct {
		Status      string
		Accepted    bool
		MixedTraces map[string]struct {
			Target, Node         string
			DocumentSymbolWireID int64
			Contributions        []rg.PairContribution
			Predecessors         []programc.FolderOccurrencePredecessor
			Outgoing, Incoming   []acquisition.Expansion
		}
	}
	if json.Unmarshal(raw, &d) != nil || d.Status != "PROVISIONAL" || d.Accepted || bytes.Contains(raw, []byte(workspace)) {
		t.Fatal("invalid portable result")
	}
	v := d.MixedTraces["item-1"]
	if len(v.Outgoing) != 2 || v.Outgoing[0].NodeID != v.Node || v.Outgoing[1].Depth != 1 {
		t.Fatal("wrong root or layer")
	}
	get := func(i int, method string, status acquisition.ExpansionStatus) string {
		for _, m := range v.Outgoing[i].Methods {
			if m.Method == method && m.Status == status && m.RequestID != "" {
				return m.RequestID
			}
		}
		t.Fatalf("missing %s %s", method, status)
		return ""
	}
	def := get(0, "textDocument/definition", acquisition.SuccessNonempty)
	next := get(1, "callHierarchy/outgoingCalls", acquisition.SuccessNonempty)
	get(1, "textDocument/definition", acquisition.SuccessEmpty)
	var binds []string
	defs, calls := 0, 0
	for i, c := range v.Contributions {
		p := v.Predecessors[i]
		if c.Kind == "RESOLVES_TO_DEFINITION" {
			if c.From != v.Node || c.To != v.Outgoing[1].NodeID || c.OccurrenceIdentity != fmt.Sprintf("%s:%s:%d", c.Kind, def, defs) || !slices.Equal(p.RequestIDs, []string{def}) || len(p.BindingRequests) != 2 || defs > 0 && !slices.Equal(p.BindingRequests, binds) || p.Range.Start.Line != 1 || p.Range.Start.Character != 5 || p.Range.End.Character != 10 {
				t.Fatal("definition predecessor", c, p)
			}
			binds = p.BindingRequests
			defs++
		}
		if c.Kind == "CALLS" && c.From == v.Outgoing[1].NodeID && c.To == v.Node && slices.Contains(p.RequestIDs, next) && p.Range.Start.Line == 1 && p.Range.Start.Character == 5 && p.Range.End.Character == 10 {
			calls++
		}
	}
	if defs != 2 || calls != 1 {
		t.Fatal("missing per-hop evidence", defs, calls)
	}
	if v.Target == "" || v.Node == "" || v.DocumentSymbolWireID == 0 || len(v.Contributions) < 3 || len(v.Predecessors) != len(v.Contributions) || len(v.Outgoing) == 0 {
		t.Fatal("incomplete portable trace", v)
	}
}
