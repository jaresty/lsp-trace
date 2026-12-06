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
	"strconv"
	"strings"
	"testing"
	"time"
)

type multiOrigin struct {
	Completion string
	thirdSelection
}

type multiCopy struct {
	Rows    []multiOrigin
	Partial []bool
}

func TestMultiSelectionCopyReader(t *testing.T) {
	if os.Getenv("MULTI_COPY") != "1" {
		t.Skip("copy reader subprocess")
	}
	raw, e := os.ReadFile("inventory.json")
	if e != nil {
		t.Fatal(e)
	}
	var inv thirdInventory
	if e = json.Unmarshal(raw, &inv); e != nil {
		t.Fatal(e)
	}
	if inv.Accepted || inv.Authority != 0 || inv.Completeness != "UNKNOWN" || inv.PartitionAccounting.PlanMembers != 17 || len(inv.PartitionAccounting.Ranges) != 2 {
		t.Fatal("coverage/authority")
	}
	var rows []multiOrigin
	for i, r := range inv.PartitionAccounting.Ranges {
		if r.Ordinal != i || len(r.Members) != []int{16, 1}[i] || r.Completion == "" {
			t.Fatal("range")
		}
		for _, s := range r.Selections {
			rows = append(rows, multiOrigin{r.Completion, s})
		}
	}
	var status struct {
		PartitionAccounting struct {
			Ranges []struct{ SelectionPartial bool }
		}
	}
	if e = json.Unmarshal(raw, &status); e != nil {
		t.Fatal(e)
	}
	view := multiCopy{Rows: rows}
	for _, r := range status.PartitionAccounting.Ranges {
		view.Partial = append(view.Partial, r.SelectionPartial)
	}
	if e = json.NewEncoder(os.Stdout).Encode(view); e != nil {
		t.Fatal(e)
	}
	os.Exit(0)
}
func multiWire(t *testing.T, ws string, omit bool, mode string) *folderInventoryWire {
	uri := func(f string) string { return (&url.URL{Scheme: "file", Path: filepath.Join(ws, f)}).String() }
	a, b := io.Pipe()
	c, d := io.Pipe()
	f := &folderInventoryWire{inventoryPipePrivate: &inventoryPipePrivate{in: a, input: b, out: c, output: d, done: make(chan struct{})}}
	go func() {
		defer close(f.done)
		r := lspwire.NewReader(a, lspwire.DefaultLimits())
		w := lspwire.NewWriter(d, lspwire.DefaultLimits())
		for {
			m, e := r.Read()
			if e != nil || m.Method == "exit" {
				return
			}
			if len(m.ID) == 0 {
				continue
			}
			v, ok := namedFolderInventoryResponse(m, uri("member00.go"), uri("member01.go"), "LocalRun", "local")
			if !ok {
				return
			}
			if m.Method == "textDocument/documentSymbol" || m.Method == "textDocument/prepareCallHierarchy" {
				var p struct {
					TextDocument struct{ URI string }
					Position     lsp.Position
				}
				if json.Unmarshal(m.Params, &p) != nil {
					return
				}
				file := filepath.Base(p.TextDocument.URI)
				if file == "member02.go" || file == "member03.go" {
					var syms []lsp.DocumentSymbol
					add := func(name string, line, col, end uint32) {
						syms = append(syms, lsp.DocumentSymbol{Name: name, Kind: 6, Range: lsp.Range{Start: lsp.Position{Line: line}, End: lsp.Position{Line: line, Character: end}}, SelectionRange: lsp.Range{Start: lsp.Position{Line: line, Character: col}, End: lsp.Position{Line: line, Character: col + uint32(len(name))}}})
					}
					if file == "member02.go" {
						add("Keep", 2, 9, 18)
						if !omit || m.Method != "textDocument/documentSymbol" {
							add("Deja", 3, 9, 18)
						}
					} else {
						add("Deja", 2, 9, 18)
					}
					if mode == "oversized" && file == "member02.go" && m.Method == "textDocument/documentSymbol" {
						syms[0].Detail = strings.Repeat("x", 4096)
					}
					v = syms
					if m.Method == "textDocument/prepareCallHierarchy" {
						v = []lsp.CallHierarchyItem{}
						for _, s := range syms {
							if s.SelectionRange.Start == p.Position && !(mode == "empty-prepare" && file == "member02.go" && s.Name == "Keep") {
								v = []lsp.CallHierarchyItem{{URI: p.TextDocument.URI, Name: s.Name, Kind: s.Kind, Range: s.Range, SelectionRange: s.SelectionRange}}
								break
							}
						}
					}
				}
			}
			raw, e := json.Marshal(v)
			if e != nil || w.Write(lspwire.Message{JSONRPC: lspwire.Version, ID: m.ID, Result: raw}) != nil {
				return
			}
			f.mu.Lock()
			f.replies = append(f.replies, folderInventoryReply{m.Method, m.Params, raw, string(m.ID)})
			f.mu.Unlock()
		}
	}()
	t.Cleanup(func() { f.Close(); <-f.done })
	return f
}
func TestMultiSelectionOrdinary(t *testing.T) {
	for _, omit := range []bool{false, true} {
		t.Run(fmt.Sprintf("omit_%t", omit), func(t *testing.T) { multiPublic(t, omit, "") })
	}
	t.Run("oversized_display_reply", func(t *testing.T) { multiPublic(t, false, "oversized") })
	t.Run("refused_empty_prepare", func(t *testing.T) { multiPublic(t, false, "empty-prepare") })
}
func multiPublic(t *testing.T, omit bool, mode string) {
	oversized := mode == "oversized"
	home := censusF11ProtectedHome(t)
	t.Setenv("HOME", home)
	bin := t.TempDir()
	t.Setenv("PATH", bin)
	if e := os.WriteFile(filepath.Join(bin, "gopls"), []byte("not executable image"), 0700); e != nil {
		t.Fatal(e)
	}
	for _, k := range []string{censusCallerFDEnv, censusDurableCallerEnv, censusDurableStoreEnv} {
		t.Setenv(k, "")
	}
	ws := folderInventoryTemp(t)
	files := map[string]string{"go.mod": "module controlled.example/checkout\n\ngo 1.26\n"}
	for i := 0; i < 16; i++ {
		files[fmt.Sprintf("member%02d.go", i)] = "package checkout\n"
	}
	files["member00.go"] += "func LocalRun() int { return local() }\n"
	files["member01.go"] += "func local() int { return 9}\n"
	files["member02.go"] += "type A int\nfunc (A) Keep() {}\nfunc (A) Deja() {}\n"
	files["member03.go"] += "type B int\nfunc (B) Deja() {}\n"
	for n, v := range files {
		if e := os.WriteFile(filepath.Join(ws, n), []byte(v), 0600); e != nil {
			t.Fatal(e)
		}
	}
	var wires []*folderInventoryWire
	starter := func() (sessionruntime.Starter, error) {
		w := multiWire(t, ws, omit, mode)
		wires = append(wires, w)
		return terminalStarter{child: w}, nil
	}
	deps := productionCensusRunnerDependencies()
	deps.lookPath = func(string) (string, error) { return "/never-executed/provider", nil }
	deps.newStarter = starter
	deps.runOwnedInventory = func(o censusCLIOptions, out, diag io.Writer) int {
		return o.startWithConstruction(out, diag, func(b ai.InventoryNativeBatchV1, end time.Time, _ *managedprocess.OrdinaryLinuxPreparationV1) (sessionruntime.PrivateDiscoveryConstruction, error) {
			c, e := censusProductionInventoryConstruction(b, end, nil)
			c.NewStarter = starter
			return c, e
		})
	}
	var out, diag bytes.Buffer
	code := runCensusWithDependencies([]string{ws}, &out, &diag, deps)
	if mode == "empty-prepare" {
		var status struct {
			Status                                 string
			CompletedPartitions, PlannedPartitions int
			Refusal                                struct{ Stage string }
		}
		dec := json.NewDecoder(&diag)
		var owner struct{ RunID string }
		if dec.Decode(&owner) != nil || owner.RunID == "" || dec.Decode(&status) != nil || code == 0 || len(wires) != 1 || status.Status != "PARTIAL" || status.CompletedPartitions != 0 || status.PlannedPartitions != 2 || status.Refusal.Stage != "consume" || out.Len() != 0 {
			t.Fatal("expected refusal, not completed empty", code, status, out.Len())
		}
		<-wires[0].done
		for _, q := range wires[0].snapshot() {
			var p struct {
				TextDocument struct{ URI string }
				Position     lsp.Position
			}
			if q.method == "textDocument/prepareCallHierarchy" && json.Unmarshal(q.params, &p) == nil && filepath.Base(p.TextDocument.URI) == "member02.go" && p.Position == (lsp.Position{Line: 2, Character: 9}) && string(q.result) == "[]" {
				t.Log("successful empty prepare, refused range; request", q.id)
				return
			}
		}
		t.Fatal("refusal lacks empty prepare witness")
	}
	if code != 0 || len(wires) != 2 {
		for ordinal, w := range wires {
			<-w.done
			for _, q := range w.snapshot() {
				if q.method != "textDocument/documentSymbol" {
					continue
				}
				var p struct{ TextDocument struct{ URI string } }
				var items []lsp.DocumentSymbol
				if json.Unmarshal(q.params, &p) != nil || json.Unmarshal(q.result, &items) != nil {
					t.Fatal("wire decode")
				}
				for _, s := range items {
					t.Logf("wire ordinal=%d request=%s file=%s name=%s span=%+v", ordinal, q.id, filepath.Base(p.TextDocument.URI), s.Name, s.SelectionRange)
				}
			}
		}
		t.Fatalf("public.completion expected=2 completed ranges; actual code=%d sessions=%d diagnostic=%s", code, len(wires), diag.String())
	}
	var owner struct{ Store, RunID string }
	if e := json.NewDecoder(&diag).Decode(&owner); e != nil {
		t.Fatal(e)
	}
	var want []multiOrigin
	for i, w := range wires {
		<-w.done
		raw, e := os.ReadFile(filepath.Join(owner.Store, fmt.Sprintf("partition-%s-%06d", owner.RunID, i), "observation.json"))
		if e != nil {
			t.Fatal(e)
		}
		var receipt struct {
			Completion, Run string
			Ordinal         int
			Members         []struct{ Path string }
		}
		if json.Unmarshal(raw, &receipt) != nil || receipt.Run != owner.RunID || receipt.Ordinal != i || len(receipt.Members) != []int{16, 1}[i] || len(receipt.Completion) != 71 {
			t.Fatal("completion")
		}
		var docs []string
		for _, q := range w.snapshot() {
			if q.method != "textDocument/documentSymbol" {
				continue
			}
			var p struct{ TextDocument struct{ URI string } }
			var syms []lsp.DocumentSymbol
			if json.Unmarshal(q.params, &p) != nil || json.Unmarshal(q.result, &syms) != nil || syms == nil {
				t.Fatal("missing/refused/not array", q.id)
			}
			file := filepath.Base(p.TextDocument.URI)
			docs = append(docs, file)
			var names []string
			op, e := strconv.ParseUint(q.id, 10, 64)
			if e != nil {
				t.Fatal(e)
			}
			for _, s := range syms {
				names = append(names, s.Name)
				if oversized && file == "member02.go" {
					if len(q.result) <= 4096 {
						t.Fatal("expected oversized reply")
					}
					continue
				}
				want = append(want, multiOrigin{receipt.Completion, thirdSelection{File: file, Name: s.Name, Operation: op, Span: s.SelectionRange}})
			}
			expected := map[string][]string{"member00.go": {"LocalRun"}, "member01.go": {"local"}, "member02.go": {"Keep", "Deja"}, "member03.go": {"Deja"}}[file]
			if omit && file == "member02.go" {
				expected = expected[:1]
			}
			if !slices.Equal(names, expected) {
				t.Fatal("wire.multi_item_reply", file, names, expected)
			}
		}
		for j, m := range receipt.Members {
			if j >= len(docs) || docs[j] != m.Path {
				t.Fatal("unserviced member", m.Path)
			}
		}
		if len(docs) != len(receipt.Members) {
			t.Fatal("extra document requests")
		}
	}
	var task ai.DurableTask
	if json.Unmarshal(out.Bytes(), &task) != nil {
		t.Fatal("task")
	}
	call := func(op string, body []byte) []byte {
		argv := task.Contract.Operations[op]
		var o, d bytes.Buffer
		if len(argv) < 4 || argv[0] != "lsp-trace" || runCensusDurable(argv[3:], bytes.NewReader(body), &o, &d) != 0 {
			t.Fatal("advertised operation", op, d.String())
		}
		return o.Bytes()
	}
	for step := 0; task.Phase != "Published"; step++ {
		if step > 4 {
			t.Fatal("unexpected phase count")
		}
		var page struct {
			Data   []byte
			TaskID string
			Total  int
		}
		if json.Unmarshal(call("read", nil), &page) != nil || page.TaskID != task.TaskID || len(page.Data) != page.Total {
			t.Fatal("page")
		}
		if step == 0 && task.Phase != "Describe" {
			t.Fatal("describe.eligible_before_submission", task.Phase)
		}
		answer := []byte(task.Contract.Example)
		switch task.Phase {
		case "Describe":
			var d struct {
				Unit       struct{ URI, ID, Body string }
				Accounting struct{ Event, Disposition string }
			}
			if json.Unmarshal(page.Data, &d) != nil {
				t.Fatal("unit")
			}
			file := filepath.Base(d.Unit.URI)
			if task.Status != "PENDING" || task.Role != "interpreter" || (file != "member00.go" && file != "member01.go") || d.Unit.ID == "" || d.Unit.Body != strings.TrimSpace(strings.TrimPrefix(files[file], "package checkout\n")) || d.Accounting.Event != "OBSERVE" || d.Accounting.Disposition != "OBSERVED" {
				t.Fatal("describe.eligible_before_submission", file)
			}
			if step == 0 {
				uri := func(n string) string { return (&url.URL{Scheme: "file", Path: filepath.Join(ws, n)}).String() }
				if e := namedFolderInventoryEvidence(wires[0].snapshot(), uri("member00.go"), uri("member01.go"), "LocalRun", "local"); e != nil {
					t.Fatal(e)
				}
				t.Log("describe.eligible_before_submission PASS", file)
			}
		case "GroupDecision", "Reviewer":
			var c cat.NativeCatalogWireV3
			if e := cat.DecodeNativeV3(page.Data, &c); e != nil {
				t.Fatal(e)
			}
			answer, _ = json.Marshal(cat.NativeDecisionV3{Predecessor: c.Revision, Actor: task.Actor, Reason: "bounded review", Groups: []cat.NativeGroupV3{}, Affected: []string{}})
		default:
			t.Fatal(task.Phase)
		}
		next := call("submit", answer)
		task = ai.DurableTask{}
		if json.Unmarshal(next, &task) != nil {
			t.Fatal("next task")
		}
	}
	var result struct{ InventoryPath string }
	if json.Unmarshal(call("result", nil), &result) != nil {
		t.Fatal("result")
	}
	raw, e := os.ReadFile(result.InventoryPath)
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
	exe, e := os.Executable()
	if e != nil {
		t.Fatal(e)
	}
	cmd := exec.Command(exe, "-test.run=^TestMultiSelectionCopyReader$")
	cmd.Dir = dir
	cmd.Env = []string{"MULTI_COPY=1", "PATH="}
	raw, e = cmd.CombinedOutput()
	if e != nil {
		t.Fatal("copy reader", e, string(raw))
	}
	var view multiCopy
	if e = json.Unmarshal(raw, &view); e != nil {
		t.Fatal(e)
	}
	if !slices.Equal(view.Partial, []bool{oversized, false}) {
		t.Fatalf("selection partial per range: %v", view.Partial)
	}
	got := view.Rows
	for _, s := range want {
		idx := slices.Index(got, s)
		if idx < 0 {
			t.Errorf("inventory.selection_origin expected=%+v actual=missing", s)
		} else {
			got = slices.Delete(got, idx, idx+1)
		}
	}
	if len(got) > 0 {
		t.Errorf("inventory.selection_origin unexpected=%+v", got)
	}
}
