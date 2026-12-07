//go:build darwin && lsp_trace_controlled_describe_fixture

package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	ai "lsp-trace/internal/applicationinventory"
	"lsp-trace/internal/lsp"
	"lsp-trace/internal/lspwire"
	"lsp-trace/internal/managedprocess"
	cat "lsp-trace/internal/provisionalfeaturecatalog"
	"lsp-trace/sessionruntime"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func threeOrder() []string {
	v := []string{"go.mod"}
	for i := 0; i < 31; i++ {
		v = append(v, fmt.Sprintf("member%02d.go", i))
	}
	return append(v, "zzthird.go")
}
func thirdSpan() lsp.Range {
	return lsp.Range{Start: lsp.Position{Line: 1, Character: 5}, End: lsp.Position{Line: 1, Character: 14}}
}
func threeWire(t *testing.T, ws string, empty bool) *folderInventoryWire {
	a, b := io.Pipe()
	c, d := io.Pipe()
	w := &folderInventoryWire{inventoryPipePrivate: &inventoryPipePrivate{in: a, input: b, out: c, output: d, done: make(chan struct{})}}
	uri := (&url.URL{Scheme: "file", Path: filepath.Join(ws, "zzthird.go")}).String()
	go func() {
		defer close(w.done)
		r := lspwire.NewReader(a, lspwire.DefaultLimits())
		out := lspwire.NewWriter(d, lspwire.DefaultLimits())
		for {
			m, e := r.Read()
			if e != nil || m.Method == "exit" {
				return
			}
			if len(m.ID) == 0 {
				continue
			}
			v, ok := namedFolderInventoryResponse(m, "absent-a", "absent-b", "none", "none")
			if !ok {
				return
			}
			var p struct{ TextDocument struct{ URI string } }
			if !empty && m.Method == "textDocument/documentSymbol" && json.Unmarshal(m.Params, &p) == nil && p.TextDocument.URI == uri {
				v = []lsp.DocumentSymbol{{Name: "ThirdOnly", Kind: 12, Range: lsp.Range{Start: lsp.Position{Line: 1}, End: lsp.Position{Line: 1, Character: 19}}, SelectionRange: thirdSpan()}}
			}
			if !empty && m.Method == "textDocument/prepareCallHierarchy" && json.Unmarshal(m.Params, &p) == nil && p.TextDocument.URI == uri {
				v = []lsp.CallHierarchyItem{{Name: "ThirdOnly", Kind: 12, URI: uri, Range: lsp.Range{Start: lsp.Position{Line: 1}, End: lsp.Position{Line: 1, Character: 19}}, SelectionRange: thirdSpan()}}
			}
			raw, e := json.Marshal(v)
			if e != nil || out.Write(lspwire.Message{JSONRPC: lspwire.Version, ID: m.ID, Result: raw}) != nil {
				return
			}
			w.mu.Lock()
			w.replies = append(w.replies, folderInventoryReply{m.Method, m.Params, raw, string(m.ID)})
			w.mu.Unlock()
		}
	}()
	t.Cleanup(func() { w.Close(); <-w.done })
	return w
}

type thirdSelection struct {
	File, Name string
	Operation  uint64
	Span       lsp.Range
}
type thirdRange struct {
	Ordinal    int
	Completion string
	Members    []struct{ File string }
	Selections []thirdSelection
}
type thirdInventory struct {
	Accepted            bool
	Authority           int
	Completeness        string
	PartitionAccounting struct {
		PlanMembers int
		Ranges      []thirdRange
	}
}

func thirdInspect(inv thirdInventory) (string, error) {
	rs := inv.PartitionAccounting.Ranges
	if inv.Accepted || inv.Authority != 0 || inv.Completeness != "UNKNOWN" || len(rs) != 3 || inv.PartitionAccounting.PlanMembers != 33 {
		return "", fmt.Errorf("coverage or authority")
	}
	var order []string
	result := ""
	for i, r := range rs {
		if r.Ordinal != i || len(r.Members) != []int{16, 16, 1}[i] || r.Completion == "" {
			return "", fmt.Errorf("range %d", i)
		}
		for _, m := range r.Members {
			order = append(order, m.File)
		}
		for _, s := range r.Selections {
			if s.File == "zzthird.go" {
				if i != 2 || s.Name != "ThirdOnly" || s.Span != thirdSpan() || result != "" {
					return "", fmt.Errorf("misattributed third selection")
				}
				if s.Operation == 0 {
					return "", fmt.Errorf("missing response identity")
				}
				result = fmt.Sprintf("%s/%d", r.Completion, s.Operation)
			}
		}
	}
	if !slices.Equal(order, threeOrder()) {
		return "", fmt.Errorf("ordered membership")
	}
	return result, nil
}
func TestThreeCopyReader(t *testing.T) {
	if os.Getenv("THREE_COPY") != "1" {
		t.Skip()
	}
	raw, e := os.ReadFile("inventory.json")
	if e != nil {
		t.Fatal(e)
	}
	var inv thirdInventory
	if e = json.Unmarshal(raw, &inv); e != nil {
		t.Fatal(e)
	}
	id, e := thirdInspect(inv)
	if e != nil {
		t.Fatal(e)
	}
	if id != "" {
		rs := inv.PartitionAccounting.Ranges
		rs[1].Selections = append(rs[1].Selections, rs[2].Selections...)
		rs[2].Selections = nil
		if _, e = thirdInspect(inv); e == nil || e.Error() != "misattributed third selection" {
			t.Fatal("wrong-range control passed")
		}
	}
	json.NewEncoder(os.Stdout).Encode(id)
	os.Exit(0)
}
func TestThreeBatchOrdinary(t *testing.T) {
	for _, empty := range []bool{false, true} {
		t.Run(fmt.Sprintf("empty=%t", empty), func(t *testing.T) { threePublic(t, empty) })
	}
}
func threePublic(t *testing.T, empty bool) {
	home := censusF11ProtectedHome(t)
	bin := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("PATH", bin)
	for _, k := range []string{censusCallerFDEnv, censusDurableCallerEnv, censusDurableStoreEnv} {
		t.Setenv(k, "")
	}
	if e := os.WriteFile(filepath.Join(bin, "gopls"), []byte("not executable image"), 0700); e != nil {
		t.Fatal(e)
	}
	ws := folderInventoryTemp(t)
	want := threeOrder()
	for _, f := range want {
		src := "package checkout\n"
		if f == "go.mod" {
			src = "module controlled.example/checkout\n\ngo 1.26\n"
		}
		if f == "zzthird.go" {
			src += "func ThirdOnly() {}\n"
		}
		if e := os.WriteFile(filepath.Join(ws, f), []byte(src), 0600); e != nil {
			t.Fatal(e)
		}
	}
	var wires []*folderInventoryWire
	var batches [][]string
	starter := func() (sessionruntime.Starter, error) {
		w := threeWire(t, ws, empty)
		wires = append(wires, w)
		return terminalStarter{child: w}, nil
	}
	deps := productionCensusRunnerDependencies()
	deps.newStarter = starter
	deps.runOwnedInventory = func(o censusCLIOptions, out, diag io.Writer) int {
		return o.startWithConstruction(out, diag, func(b ai.InventoryNativeBatchV1, end time.Time, _ *managedprocess.OrdinaryLinuxPreparationV1) (sessionruntime.PrivateDiscoveryConstruction, error) {
			c, e := censusProductionInventoryConstruction(b, end, nil)
			var names []string
			for _, m := range c.Members {
				names = append(names, m.Path)
			}
			batches = append(batches, names)
			c.NewStarter = starter
			return c, e
		})
	}
	var out, diag bytes.Buffer
	code := runCensusWithDependencies([]string{ws}, &out, &diag, deps)
	if len(wires) != 3 || len(batches) != 3 {
		t.Fatalf("ordinary start did not service three batches: sessions=%d constructions=%d code=%d diag=%s", len(wires), len(batches), code, diag.String())
	}
	var thirdRequest string
	for i, w := range wires {
		<-w.done
		expected := want[16*i : min(16*(i+1), 33)]
		if !slices.Equal(batches[i], expected) {
			t.Fatal("construction membership", i, batches[i])
		}
		var docs []string
		initialized, shutdown := false, false
		for _, q := range w.snapshot() {
			switch q.method {
			case "initialize":
				initialized = true
			case "shutdown":
				shutdown = true
			case "textDocument/documentSymbol":
				var p struct{ TextDocument struct{ URI string } }
				if json.Unmarshal(q.params, &p) != nil {
					t.Fatal("request")
				}
				f := filepath.Base(p.TextDocument.URI)
				docs = append(docs, f)
				if i == 2 {
					thirdRequest = q.id
					var symbols []lsp.DocumentSymbol
					if json.Unmarshal(q.result, &symbols) != nil || (empty && len(symbols) != 0) || (!empty && (len(symbols) != 1 || symbols[0].Name != "ThirdOnly" || symbols[0].SelectionRange != thirdSpan())) {
						t.Fatal("third response mismatch")
					}
				}
			}
		}
		if !initialized || !shutdown || !slices.Equal(docs, expected) {
			t.Fatal("actual serviced documents", i, docs, initialized, shutdown)
		}
	}
	if code != 0 {
		t.Fatal("ordinary review entry", code, diag.String())
	}
	var owner struct{ RunID, Store string }
	if e := json.NewDecoder(&diag).Decode(&owner); e != nil {
		t.Fatal(e)
	}
	var proofs []string
	for i := range wires {
		raw, e := os.ReadFile(filepath.Join(owner.Store, fmt.Sprintf("partition-%s-%06d", owner.RunID, i), "observation.json"))
		if e != nil {
			t.Fatal(e)
		}
		var r struct {
			Run, Completion string
			Ordinal         int
			Members         []struct{ Path string }
		}
		if json.Unmarshal(raw, &r) != nil || r.Run != owner.RunID || r.Ordinal != i || len(r.Completion) != 71 || slices.Contains(proofs, r.Completion) {
			t.Fatal("range receipt", i)
		}
		var paths []string
		for _, m := range r.Members {
			paths = append(paths, m.Path)
		}
		if !slices.Equal(paths, batches[i]) {
			t.Fatal("receipt membership", i)
		}
		proofs = append(proofs, r.Completion)
	}
	var task ai.DurableTask
	if json.Unmarshal(out.Bytes(), &task) != nil {
		t.Fatal("task")
	}
	call := func(op string, data []byte) []byte {
		argv := task.Contract.Operations[op]
		var o, d bytes.Buffer
		if len(argv) < 4 || runCensusDurable(argv[3:], bytes.NewReader(data), &o, &d) != 0 {
			t.Fatal(op, d.String())
		}
		return o.Bytes()
	}
	if !empty {
		if task.Phase != "Describe" {
			t.Fatal("missing third-range task", task.Phase)
		}
		var page struct{ Data []byte }
		var in struct {
			LeadID string
			Trace  struct{ DocumentSymbolWireID int64 }
			Unit   struct{ URI string }
		}
		if json.Unmarshal(call("read", nil), &page) != nil || json.Unmarshal(page.Data, &in) != nil || in.LeadID != "range-000002-root" || filepath.Base(in.Unit.URI) != "zzthird.go" || fmt.Sprint(in.Trace.DocumentSymbolWireID) != thirdRequest {
			t.Fatal("wrong third-range input", in)
		}
		next := call("submit", []byte(task.Contract.Example))
		task = ai.DurableTask{}
		if json.Unmarshal(next, &task) != nil {
			t.Fatal("missing proposal")
		}
	}
	for _, phase := range []string{"GroupDecision", "Reviewer"} {
		if task.Phase != phase {
			t.Fatal("phase", task.Phase)
		}
		var page struct{ Data []byte }
		var catalog cat.NativeCatalogWireV3
		if json.Unmarshal(call("read", nil), &page) != nil || cat.DecodeNativeV3(page.Data, &catalog) != nil {
			t.Fatal("review page")
		}
		answer, _ := json.Marshal(cat.NativeDecisionV3{Predecessor: catalog.Revision, Actor: task.Actor, Reason: "bounded review", Groups: []cat.NativeGroupV3{}, Affected: []string{}})
		next := call("submit", answer)
		task = ai.DurableTask{}
		if json.Unmarshal(next, &task) != nil {
			t.Fatal("review advance")
		}
	}
	if task.Phase != "Published" {
		t.Fatal(task.Phase)
	}
	var res struct{ InventoryPath string }
	if json.Unmarshal(call("result", nil), &res) != nil {
		t.Fatal("result")
	}
	raw, e := os.ReadFile(res.InventoryPath)
	if e != nil {
		t.Fatal(e)
	}
	dir := t.TempDir()
	if e = os.WriteFile(filepath.Join(dir, "inventory.json"), raw, 0600); e != nil {
		t.Fatal(e)
	}
	for _, p := range []string{ws, home} {
		if e = os.RemoveAll(p); e != nil {
			t.Fatal(e)
		}
	}
	if _, e = os.Stat(owner.Store); !os.IsNotExist(e) {
		t.Fatal("original store survived")
	}
	exe, e := os.Executable()
	if e != nil {
		t.Fatal(e)
	}
	cmd := exec.Command(exe, "-test.run=^TestThreeCopyReader$")
	cmd.Dir = dir
	cmd.Env = []string{"THREE_COPY=1", "PATH="}
	raw, e = cmd.CombinedOutput()
	if e != nil {
		t.Fatal("reader", string(raw), e)
	}
	var got string
	if e = json.Unmarshal(raw, &got); e != nil {
		t.Fatal(e)
	}
	t.Logf("three serviced and completed sessions [16,16,1]; GroupDecision -> Reviewer -> Published; copied response binding=%q empty=%t", got, empty)
	if empty && got != "" || !empty && got != proofs[2]+"/"+thirdRequest {
		t.Fatalf("copied selection not bound to third completion: observed=%q empty=%t", got, empty)
	}
}
