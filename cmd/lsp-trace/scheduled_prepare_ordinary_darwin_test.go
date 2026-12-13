//go:build darwin && lsp_trace_controlled_describe_fixture

package main

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"lsp-trace/internal/graph"
	"lsp-trace/internal/lsp"
	"lsp-trace/internal/programc"
	"lsp-trace/internal/publication"
	rg "lsp-trace/internal/referencegrouping"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const boundOrdinaryFixture = "CENSUS_TEST_BOUND_DEFINITION_FOLLOW"

func TestOrdinaryBoundDefinitionPrepare(t *testing.T) {
	t.Setenv(boundOrdinaryFixture, "1")
	ordinaryDocumentReceipt(t, false)
}
func boundOrdinaryItem(uri string) lsp.CallHierarchyItem {
	line := uint32(candidateFixtureCount() + 1)
	item := folderInventoryItem(uri, "price")
	item.Name = "Follow"
	item.Range = lsp.Range{Start: lsp.Position{Line: line}, End: lsp.Position{Line: line, Character: 16}}
	item.SelectionRange = lsp.Range{Start: lsp.Position{Line: line, Character: 5}, End: lsp.Position{Line: line, Character: 11}}
	return item
}
func checkBoundOrdinary(t *testing.T, store, run, log, ws string, child error, diag string) {
	t.Helper()
	buf, e := os.ReadFile(log + ".wire")
	if e != nil {
		t.Fatal(e)
	}
	var marks []string
	for _, x := range strings.Fields(string(buf)) {
		if strings.HasPrefix(x, "definition:") || strings.HasPrefix(x, "prepare:") {
			marks = append(marks, x)
		}
	}
	t.Logf("bound peer transactions: %v", marks)
	if len(marks) != 2 || !strings.HasPrefix(marks[0], "definition:") || !strings.HasPrefix(marks[1], "prepare:") {
		t.Fatalf("definition-follow attribution missing: %v child=%v diagnostics=%s", marks, child, diag)
	}
	if child != nil {
		t.Fatalf("peer followed but receipt unavailable: %v %s", child, diag)
	}
	read := func(path string, d any) []byte {
		t.Helper()
		b, e := os.ReadFile(path)
		if e != nil {
			t.Fatal(e)
		}
		if e = json.Unmarshal(b, d); e != nil {
			t.Fatal(e)
		}
		return b
	}
	obj := func(prefix string, ref publication.StoredObject, d any) {
		t.Helper()
		if !ref.Valid() {
			t.Fatal("invalid receipt reference")
		}
		b := read(filepath.Join(store, "durable", prefix+ref.ID+".json"), d)
		if len(b) != ref.Bytes || fmt.Sprintf("%x", sha256.Sum256(b)) != ref.ID {
			t.Fatal("receipt digest mismatch")
		}
	}
	var row struct {
		Status  string
		Receipt publication.StoredObject
	}
	read(filepath.Join(store, "durable", "folder-range-"+run+"-000000"), &row)
	if row.Status != "CAPTURED" {
		t.Fatal(row.Status)
	}
	var manifest struct {
		Slots []struct{ Source publication.StoredObject }
	}
	obj("folder-range-receipt-", row.Receipt, &manifest)
	if len(manifest.Slots) == 0 {
		t.Fatal("no prepared slots")
	}
	var src struct {
		Trace json.RawMessage
		Unit  struct{ ID, Body, URI string }
	}
	obj("inventory-preparation-source-", manifest.Slots[0].Source, &src)
	if src.Unit.ID != fmt.Sprintf("sha256:%x", sha256.Sum256(src.Trace)) || !strings.Contains(src.Unit.Body, "func LocalRun()") {
		t.Fatal("root source not bound")
	}
	var tr struct {
		Node          string
		Contributions []rg.PairContribution
		Predecessors  []programc.FolderOccurrencePredecessor
	}
	if json.Unmarshal(src.Trace, &tr) != nil || len(tr.Contributions) != len(tr.Predecessors) {
		t.Fatal("invalid root trace")
	}
	var cursor struct {
		Phase       string
		Next, Spent int
	}
	read(filepath.Join(store, "inventory-folder-cursor-v2-"+run+".json"), &cursor)
	if cursor.Phase != "READY" || cursor.Next != 1 || cursor.Spent != 1 {
		t.Fatal("p0 progress", cursor)
	}
	if _, e := os.Stat(filepath.Join(store, "partition-"+run+"-000001")); !os.IsNotExist(e) {
		t.Fatalf("p1 not absent: %v", e)
	}
	item := boundOrdinaryItem(src.Unit.URI)
	toRange := func(r lsp.Range) graph.Range {
		return graph.Range{Start: graph.Position(r.Start), End: graph.Position(r.End)}
	}
	dest := graph.NewNode(graph.Item{URI: item.URI, Name: item.Name, Kind: item.Kind, Range: toRange(item.Range), SelectionRange: toRange(item.SelectionRange), Detail: item.Detail, Data: item.Data}).ID
	for i, c := range tr.Contributions {
		p := tr.Predecessors[i]
		if c.Kind == "RESOLVES_TO_DEFINITION" && c.From == tr.Node && c.To == dest && c.To != c.From && p.Range == toRange(item.SelectionRange) && len(p.BindingRequests) == 2 && p.BindingRequests[0] != p.BindingRequests[1] && len(p.RequestIDs) == 1 {
			t.Logf("directed %s -> %s kind=%s origin=%v binding=%v", c.From, c.To, c.Kind, p.RequestIDs, p.BindingRequests)
			return
		}
	}
	t.Fatalf("receipt lacks directed bound Follow: %s", src.Trace)
}
