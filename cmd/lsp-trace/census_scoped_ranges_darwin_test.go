//go:build darwin && lsp_trace_controlled_describe_fixture

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"lsp-trace/internal/acquisition"
	ai "lsp-trace/internal/applicationinventory"
	"lsp-trace/internal/graphkernel"
	"lsp-trace/internal/lsp"
	pa "lsp-trace/internal/partitionaccounting"
	"lsp-trace/internal/programc"
	cat "lsp-trace/internal/provisionalfeaturecatalog"
	rg "lsp-trace/internal/referencegrouping"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func verifyScopedRanges(t *testing.T, ws, home string, files map[string]string, wires []*folderInventoryWire, issued [2][]folderInventoryReply, raw []byte) {
	t.Helper()
	for i, rows := range issued {
		seen := map[string]bool{}
		for _, q := range rows {
			switch q.method {
			case "textDocument/definition", "textDocument/references", "textDocument/prepareCallHierarchy", "callHierarchy/outgoingCalls", "callHierarchy/incomingCalls":
				key := q.method + string(q.params)
				if seen[key] {
					t.Fatal("duplicate peer query", i, key)
				}
				seen[key] = true
				var params struct {
					TextDocument struct{ URI string }
					Item         lsp.CallHierarchyItem
				}
				if json.Unmarshal(q.params, &params) != nil {
					t.Fatal("invalid params")
				}
				uri := params.TextDocument.URI
				if uri == "" {
					uri = params.Item.URI
				}
				foreign := uri == wires[i].price
				if _, ok := files[filepath.Base(uri)]; !ok {
					t.Fatal("unknown URI", uri)
				}
				if foreign != (i == 1) {
					t.Fatal("out-of-range peer query", i, key)
				}
			}
		}
	}
	exe, _ := os.Executable()
	var task ai.DurableTask
	if json.Unmarshal(raw, &task) != nil {
		t.Fatal("no first task")
	}
	call := func(op string, body []byte, offset int) []byte {
		t.Helper()
		argv := slices.Clone(task.Contract.Operations[op])
		if op == "read" {
			argv[7] = fmt.Sprint(offset)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, exe, append([]string{"-test.run=^TestFirstDescribeProcess$", "--"}, argv[1:]...)...)
		cmd.Env = append(os.Environ(), "CENSUS_FIRST_DESCRIBE_CHILD=consumer")
		cmd.Stdin = bytes.NewReader(body)
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		b, e := cmd.Output()
		if e != nil {
			t.Fatal(op, e, stderr.String())
		}
		return b
	}
	seen := map[string]bool{}
	for _, phase := range []string{"Describe", "Describe", "GroupDecision", "Reviewer"} {
		if task.Phase != phase {
			t.Fatal(task.Phase, phase)
		}
		var data []byte
		for {
			var p struct {
				TaskID        string
				Data          []byte
				Offset, Total int
			}
			if json.Unmarshal(call("read", nil, len(data)), &p) != nil || p.Offset != len(data) || p.TaskID != task.TaskID || len(p.Data) == 0 {
				t.Fatal("bad read")
			}
			data = append(data, p.Data...)
			if len(data) == p.Total {
				break
			}
		}
		answer := []byte(task.Contract.Example)
		if phase == "Describe" {
			var in struct {
				LeadID string
				Trace  struct {
					Target, LeadID       string
					DocumentSymbolWireID int64
				}
				Unit struct{ URI, Body, SourceDigest string }
			}
			if json.Unmarshal(data, &in) != nil {
				t.Fatal("bad input")
			}
			file := filepath.Base(in.Unit.URI)
			r := 0
			if file == "price.go" {
				r = 1
			}
			found := false
			for _, q := range wires[r].snapshot() {
				if q.method == "textDocument/documentSymbol" && q.id == fmt.Sprint(in.Trace.DocumentSymbolWireID) && bytes.Contains(q.params, []byte(in.Unit.URI)) {
					found = true
				}
			}
			if !found || in.Trace.LeadID != in.LeadID || seen[file] || !strings.HasPrefix(in.LeadID, fmt.Sprintf("range-%06d-", r)) || in.Trace.Target != strings.TrimPrefix(in.LeadID, fmt.Sprintf("range-%06d-", r)) || !strings.HasPrefix(strings.TrimPrefix(files[file], "package checkout\n"), in.Unit.Body) || in.Unit.Body == "" || cat.NativeDigestV3([]byte(files[file])) != in.Unit.SourceDigest {
				t.Fatal("wrong selected source", file, in)
			}
			seen[file] = true
		} else {
			var c cat.NativeCatalogWireV3
			if cat.DecodeNativeV3(data, &c) != nil || len(c.Evidence) != 2 {
				t.Fatal("wrong catalog")
			}
			decision := cat.NativeDecisionV3{Predecessor: c.Revision, Actor: task.Actor, Reason: "bounded proposal", Groups: []cat.NativeGroupV3{{ID: "local", Label: "proposed", Reason: "caller proposal", Members: []string{c.Evidence[0].ID}}}, Affected: []string{}}
			if phase == "Reviewer" {
				decision.Affected = []string{"local"}
				decision.Groups[0].Label = "reviewed"
				decision.Reason = "separate review"
			}
			answer, _ = json.Marshal(decision)
		}
		raw = call("submit", answer, 0)
		task = ai.DurableTask{}
		if json.Unmarshal(raw, &task) != nil {
			t.Fatal("bad successor")
		}
	}
	if task.Phase != "Published" {
		t.Fatal(task.Phase)
	}
	var result struct{ InventoryPath string }
	if json.Unmarshal(call("result", nil, 0), &result) != nil {
		t.Fatal("no result")
	}
	b, e := os.ReadFile(result.InventoryPath)
	if e != nil {
		t.Fatal(e)
	}
	path := filepath.Join(t.TempDir(), "inventory.json")
	if e = os.WriteFile(path, b, 0600); e != nil {
		t.Fatal(e)
	}
	for _, dir := range []string{ws, home} {
		if e = os.RemoveAll(dir); e != nil {
			t.Fatal(e)
		}
	}
	cmd := exec.Command(exe, "-test.run=^TestScopedMixedCopy$")
	cmd.Dir = filepath.Dir(path)
	cmd.Env = []string{"SCOPED_COPY=1", "PATH="}
	if b, e := cmd.CombinedOutput(); e != nil {
		t.Fatal(e, string(b))
	}
}
func TestScopedMixedCopy(t *testing.T) {
	if os.Getenv("SCOPED_COPY") == "" {
		t.Skip("copy-only reader")
	}
	b, e := os.ReadFile("inventory.json")
	if e != nil {
		t.Fatal(e)
	}
	var d struct {
		Status, ProposalRevision, ReviewedRevision string
		Groups                                     []struct{ Name string }
		Accepted                                   bool
		Authority                                  int
		PartitionAccounting                        pa.Coverage
		Explanation                                struct {
			Items          map[string]struct{ File string }
			ProposedGroups []struct{ Name string }
		}
		MixedTraces map[string]struct {
			Target, Node, LeadID string
			Outgoing, Incoming   []acquisition.Expansion
			Contributions        []rg.PairContribution
			Predecessors         []programc.FolderOccurrencePredecessor

			ReferenceGaps []struct {
				Reason, RequestID string
				Range             lsp.Range
				BindingRequests   []string
			}
			SharedPartitionArcs []graphkernel.Arc
		}
	}
	if json.Unmarshal(b, &d) != nil || d.Status != "PROVISIONAL" || d.Accepted || d.Authority != 0 || len(d.MixedTraces) != 2 || len(d.PartitionAccounting.Ranges) != 2 {
		t.Fatal("incomplete portable inventory")
	}
	if d.ProposalRevision == "" || d.ReviewedRevision == d.ProposalRevision || len(d.Groups) != 1 || d.Groups[0].Name != "reviewed" || len(d.Explanation.ProposedGroups) != 1 || d.Explanation.ProposedGroups[0].Name != "proposed" {
		t.Fatal("lost review lineage")
	}
	names := []string{"checkout.go", "go.mod"}
	for i := 0; i < 14; i++ {
		names = append(names, fmt.Sprintf("member%02d.go", i))
	}
	names = append(names, "price.go")
	for i, r := range d.PartitionAccounting.Ranges {
		for j, m := range r.Members {
			if m.File != names[16*i+j] {
				t.Fatal("unordered range", i, j, m)
			}
		}
		if r.Ordinal != i || len(r.Members) != []int{16, 1}[i] {
			t.Fatal("wrong membership")
		}
	}
	foundFiles := map[string]bool{}
	for a, tr := range d.MixedTraces {
		f := d.Explanation.Items[a].File
		if foundFiles[f] {
			t.Fatal("duplicate file", f)
		}
		foundFiles[f] = true
		switch f {
		case "price.go":
			if tr.LeadID != "range-000001-root" || len(tr.Contributions) != 0 || len(tr.ReferenceGaps) != 1 || tr.ReferenceGaps[0].Reason != "TARGET_URI_NOT_ADMITTED" || len(tr.ReferenceGaps[0].BindingRequests) != 0 || len(tr.SharedPartitionArcs) != 0 || tr.ReferenceGaps[0].Range.Start.Character != 29 || tr.ReferenceGaps[0].Range.End.Character != 34 || tr.ReferenceGaps[0].RequestID == "" {
				t.Fatal("cross-range ref became a binding", tr)
			}
		case "member00.go":
			n := 0
			var id string
			for i, c := range tr.Contributions {
				if c.Kind == "RESOLVES_TO_DEFINITION" {
					p := tr.Predecessors[i]
					if len(p.RequestIDs) != 1 || len(p.BindingRequests) == 0 || n > 0 && id != p.RequestIDs[0] || c.From != tr.Node || !strings.HasSuffix(c.OccurrenceIdentity, fmt.Sprintf(":%d", n)) {
						t.Fatal("lost predecessor", c, p)
					}
					id = p.RequestIDs[0]
					n++
				}
			}
			if tr.LeadID != "range-000000-root" || len(tr.Outgoing) != 2 || tr.Outgoing[1].Depth != 1 || tr.Outgoing[1].Status != acquisition.SuccessEmpty || n != 2 || len(tr.SharedPartitionArcs) != 1 || tr.SharedPartitionArcs[0].Weight != 3 {
				t.Fatal("local graph", tr)
			}

		default:
			t.Fatal(f)
		}
	}
}
