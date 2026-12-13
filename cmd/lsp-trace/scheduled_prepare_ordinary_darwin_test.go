//go:build darwin && lsp_trace_controlled_describe_fixture

package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"lsp-trace/internal/graph"
	"lsp-trace/internal/lsp"
	"lsp-trace/internal/programc"
	"lsp-trace/internal/publication"
	rg "lsp-trace/internal/referencegrouping"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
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
	nodeID := func(item lsp.CallHierarchyItem) string {
		return graph.NewNode(graph.Item{URI: item.URI, Name: item.Name, Kind: item.Kind, Range: toRange(item.Range), SelectionRange: toRange(item.SelectionRange), Detail: item.Detail, Data: item.Data}).ID
	}
	root := folderInventoryItem(ordinaryMemberURI(ws), "Checkout")
	root.Name = "LocalRun"
	if src.Unit.URI != root.URI || tr.Node != nodeID(root) || !slices.Equal(marks, []string{"definition:52:1:5->36:5", "prepare:53:36:5:Follow"}) {
		t.Fatalf("wrong root or funded wire pair: %s %v", tr.Node, marks)
	}
	dest := nodeID(item)
	for i, c := range tr.Contributions {
		p := tr.Predecessors[i]
		if c.Kind == "RESOLVES_TO_DEFINITION" && c.From == tr.Node && c.To == dest && c.To != c.From && p.Range == toRange(item.SelectionRange) && slices.Equal(p.BindingRequests, []string{"request-000003", "request-000006"}) && slices.Equal(p.RequestIDs, []string{"request-000005"}) {
			t.Logf("directed %s -> %s kind=%s origin=%v binding=%v", c.From, c.To, c.Kind, p.RequestIDs, p.BindingRequests)
			return
		}
	}
	t.Fatalf("receipt lacks directed bound Follow: %s", src.Trace)
}

func checkBoundOrdinaryStatus(t *testing.T, store, run string, cmd *exec.Cmd) {
	t.Helper()
	path := filepath.Join(store, "inventory-folder-cursor-v2-"+run+".json")
	before, err := os.ReadFile(path)
	var cursor struct{ Next int }
	if err != nil || json.Unmarshal(before, &cursor) != nil || cursor.Next != 1 {
		t.Fatal("expected next=1 before status", err)
	}
	out, err := cmd.Output()
	var view struct {
		RunID, Status, Head string
		Operations          map[string][]string
		AcquisitionFunding  struct{ CumulativeAcquisitionBytes, OperationLimitBytes int64 }
	}
	head := fmt.Sprintf("sha256:%x", sha256.Sum256(before))
	if err != nil || json.Unmarshal(out, &view) != nil || view.RunID != run || view.Status != "READY_NEXT_RANGE" || len(view.Head) != 71 || !slices.Equal(view.Operations["next-range"], []string{"lsp-trace", "census", "durable", "next-range", run, view.Head, "--store", store}) || view.AcquisitionFunding.CumulativeAcquisitionBytes <= 0 || view.AcquisitionFunding.CumulativeAcquisitionBytes > view.AcquisitionFunding.OperationLimitBytes {
		t.Fatalf("status: %v %s", err, out)
	}
	after, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("status changed cursor", err)
	}
	for _, p := range []string{"partition-" + run + "-000001", filepath.Join("durable", "folder-range-"+run+"-000001")} {
		if _, err := os.Lstat(filepath.Join(store, p)); !os.IsNotExist(err) {
			t.Fatalf("p1 not absent: %s %v", p, err)
		}
	}
	t.Logf("fresh status=%s Next=%d identical cursor bytes=%d cursor digest=%s acquisition bytes=%d; p1 absent", view.Status, cursor.Next, len(after), head, view.AcquisitionFunding.CumulativeAcquisitionBytes)
}
