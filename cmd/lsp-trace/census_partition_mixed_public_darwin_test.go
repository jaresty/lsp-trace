//go:build darwin && lsp_trace_controlled_describe_fixture

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	ai "lsp-trace/internal/applicationinventory"
	"lsp-trace/internal/lsp"
	"lsp-trace/internal/lspwire"
	"lsp-trace/internal/managedprocess"
	pa "lsp-trace/internal/partitionaccounting"
	cat "lsp-trace/internal/provisionalfeaturecatalog"
	"lsp-trace/sessionruntime"
	"maps"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// A second pair has the same token widths as the historical pair. Each
// response is dispatched from the incoming URI, not from an expected sequence.
func mixedRangeWire(t *testing.T, ws string, issued *[]folderInventoryReply, variant string) *folderInventoryWire {
	uri := func(n string) string { return (&url.URL{Scheme: "file", Path: filepath.Join(ws, n)}).String() }
	a, b := io.Pipe()
	c, d := io.Pipe()
	f := &folderInventoryWire{inventoryPipePrivate: &inventoryPipePrivate{in: a, input: b, out: c, output: d, done: make(chan struct{})}, checkout: uri("checkout.go"), price: uri("price.go")}
	go func() {
		defer close(f.done)
		r := lspwire.NewReader(a, lspwire.DefaultLimits())
		w := lspwire.NewWriter(d, lspwire.DefaultLimits())
		for n := 0; n < 128; n++ {
			m, e := r.Read()
			if e != nil || m.Method == "exit" {
				return
			}
			if len(m.ID) == 0 {
				continue
			}
			*issued = append(*issued, folderInventoryReply{method: m.Method, params: m.Params, id: string(m.ID)})
			x, y := f.checkout, f.price
			local := bytes.Contains(m.Params, []byte(uri("member00.go"))) || bytes.Contains(m.Params, []byte(uri("member01.go")))
			if local {
				x, y = uri("member00.go"), uri("member01.go")
			}
			caller, callee := "Checkout", "price"
			if local {
				caller, callee = "LocalRun", "local"
			}
			v, ok := namedFolderInventoryResponse(m, x, y, caller, callee)
			if !ok {
				return
			}
			if strings.HasPrefix(variant, "scoped") && m.Method == "textDocument/documentSymbol" && (bytes.Contains(m.Params, []byte(f.checkout)) || bytes.Contains(m.Params, []byte(uri("member01.go")))) {
				v = []any{}
			}
			if strings.HasPrefix(variant, "scoped") && m.Method == "textDocument/definition" && bytes.Contains(m.Params, []byte(x)) {
				r := folderInventoryItem(y, "price").SelectionRange
				v = []lsp.Location{{URI: y, Range: &r}, {URI: y, Range: &r}}
			}
			if local && !strings.HasPrefix(variant, "scoped") && variant != "" && strings.HasPrefix(m.Method, "callHierarchy/") {
				// Change only provider replies. Source, selections, D/R and requests are untouched.
				var p struct{ Item lsp.CallHierarchyItem }
				if json.Unmarshal(m.Params, &p) != nil {
					return
				}
				v = []any{}
				if m.Method == "callHierarchy/outgoingCalls" {
					switch {
					case variant == "wrong-target" && p.Item.URI == x:
						v = []lsp.CallHierarchyOutgoingCall{{To: p.Item, FromRanges: []lsp.Range{folderInventoryCallsite()}}}
					case variant == "reverse" && p.Item.URI == y:
						target := folderInventoryItem(x, "Checkout")
						target.Name = caller
						v = []lsp.CallHierarchyOutgoingCall{{To: target, FromRanges: []lsp.Range{p.Item.SelectionRange}}}
					}
				}
			}
			raw, e := json.Marshal(v)
			if e != nil {
				return
			}
			if w.Write(lspwire.Message{JSONRPC: lspwire.Version, ID: m.ID, Result: raw}) != nil {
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

func TestBarePublicStartMixedPartitions(t *testing.T) {
	runMixedRelationshipFixture(t, "")
}
func TestBareScopedPartitionMixed(t *testing.T) { runMixedRelationshipFixture(t, "scoped") }
func TestExplicitScopedPartitionMixed(t *testing.T) {
	runMixedRelationshipFixture(t, "scoped-explicit")
}
func TestMixedRelationshipResponses(t *testing.T) {
	for _, v := range []string{"wrong-target", "reverse", "withheld"} {
		t.Run(v, func(t *testing.T) { runMixedRelationshipFixture(t, v) })
	}
}
func runMixedRelationshipFixture(t *testing.T, variant string) {
	home := censusF11ProtectedHome(t)
	t.Setenv("HOME", home)
	bin := t.TempDir()
	t.Setenv("PATH", bin)
	for _, k := range []string{censusCallerFDEnv, censusDurableCallerEnv, censusDurableStoreEnv} {
		t.Setenv(k, "")
	}
	if e := os.WriteFile(filepath.Join(bin, "gopls"), []byte("not executable image"), 0700); e != nil {
		t.Fatal(e)
	}
	ws := folderInventoryTemp(t)
	files := map[string]string{"checkout.go": "package checkout\nfunc Checkout() int { return price() }\n", "price.go": "package checkout\nfunc price() int { return 7 }\n", "go.mod": "module controlled.example/checkout\n\ngo 1.26\n"}
	for i := 0; i < 14; i++ {
		files[fmt.Sprintf("member%02d.go", i)] = "package checkout\n"
	}
	files["member00.go"] = "package checkout\nfunc LocalRun() int { return local() }\n"
	files["member01.go"] = "package checkout\nfunc local() int { return 9}\n"
	for k, v := range files {
		if e := os.WriteFile(filepath.Join(ws, k), []byte(v), 0600); e != nil {
			t.Fatal(e)
		}
	}
	var wires []*folderInventoryWire
	var issued [2][]folderInventoryReply
	starter := func() (sessionruntime.Starter, error) {
		if len(wires) >= 2 {
			t.Fatal("third provider")
		}
		w := mixedRangeWire(t, ws, &issued[len(wires)], variant)
		wires = append(wires, w)
		return terminalStarter{child: w}, nil
	}
	deps := productionCensusRunnerDependencies()
	deps.lookPath = func(string) (string, error) { return "/never-executed/provider", nil }
	deps.newStarter = starter
	var sizes []int
	deps.runOwnedInventory = func(o censusCLIOptions, out, diag io.Writer) int {
		return o.startWithConstruction(out, diag, func(b ai.InventoryNativeBatchV1, end time.Time, _ *managedprocess.OrdinaryLinuxPreparationV1) (sessionruntime.PrivateDiscoveryConstruction, error) {
			c, e := censusProductionInventoryConstruction(b, end, nil)
			sizes = append(sizes, len(c.Members))
			if variant == "scoped" {
				c.FolderDepths = sessionruntime.FolderMixedDepths{Enabled: true, Down: o.DownDepth, Up: o.UpDepth}
			}
			c.NewStarter = starter
			return c, e
		})
	}
	var out, diag bytes.Buffer
	args := []string{ws}
	if variant == "scoped-explicit" {
		args = []string{"--down-depth", "2", ws}
	}
	code := runCensusWithDependencies(args, &out, &diag, deps)
	for _, w := range wires {
		<-w.done
	}
	if code != 0 || !slices.Equal(sizes, []int{16, 1}) || len(wires) != 2 {
		t.Fatal(code, sizes, diag.String())
	}
	if strings.HasPrefix(variant, "scoped") {
		verifyScopedRanges(t, ws, home, files, wires, issued, out.Bytes())
		return
	}
	x := strings.Replace(wires[0].checkout, "checkout.go", "member00.go", 1)
	y := strings.Replace(x, "member00.go", "member01.go", 1)
	for _, direction := range []string{"callHierarchy/incomingCalls", "callHierarchy/outgoingCalls"} {
		var rs []folderInventoryReply
		for _, q := range wires[0].snapshot() {
			if !strings.HasPrefix(q.method, "callHierarchy/") || q.method == direction {
				rs = append(rs, q)
			}
		}
		if variant != "" {
			continue
		}
		if e := namedFolderInventoryEvidence(rs, x, y, "LocalRun", "local"); e != nil {
			t.Fatal(direction, e)
		}
	}
	// These successful exchanges cannot be promoted into a complete transfer:
	// each was acquired without the other member in its range.
	for i, w := range wires {
		method, from, to, pos, want := "textDocument/definition", w.checkout, w.price, folderInventoryCallsite().Start, folderInventoryItem(w.price, "price").SelectionRange
		if i == 1 {
			method, from, to, pos, want = "textDocument/references", w.price, w.checkout, folderInventoryItem(w.price, "price").SelectionRange.Start, folderInventoryCallsite()
		}
		matched := 0
		for _, reply := range w.snapshot() {
			if reply.method != method {
				continue
			}
			var p struct {
				TextDocument struct{ URI string }
				Position     lsp.Position
			}
			var locs []lsp.Location
			if json.Unmarshal(reply.params, &p) != nil || json.Unmarshal(reply.result, &locs) != nil {
				t.Fatal("malformed exchange", reply.id)
			}
			if p.TextDocument.URI == from && p.Position == pos && len(locs) == 1 && locs[0].URI == to && locs[0].Range != nil && *locs[0].Range == want {
				matched++
			}
		}
		if matched != 1 {
			t.Fatal("missing correlated partial observation", i, method, matched)
		}
	}
	var task ai.DurableTask
	if e := json.Unmarshal(out.Bytes(), &task); e != nil || task.Phase != "Describe" {
		t.Fatal("mixed Describe", e, task.Phase)
	}
	// The missing lookup belongs to the price partition. Range zero really DID
	// issue the same URI/position request; global absence is the wrong oracle.
	for _, q := range issued[1] {
		var p struct {
			TextDocument struct{ URI string }
			Position     lsp.Position
		}
		if q.method == "textDocument/definition" && json.Unmarshal(q.params, &p) == nil && p.TextDocument.URI == wires[0].checkout && p.Position == folderInventoryCallsite().Start {
			t.Fatal("cross-range lookup issued in price partition")
		}
	}
	exe, e := os.Executable()
	if e != nil {
		t.Fatal(e)
	}
	call := func(op string, body []byte) []byte {
		t.Helper()
		argv := task.Contract.Operations[op]
		if len(argv) < 4 || argv[0] != "lsp-trace" {
			t.Fatal("unadvertised", op)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, exe, append([]string{"-test.run=^TestFirstDescribeProcess$", "--"}, argv[1:]...)...)
		cmd.Env = append(os.Environ(), "CENSUS_FIRST_DESCRIBE_CHILD=consumer")
		cmd.Stdin = bytes.NewReader(body)
		var diag bytes.Buffer
		cmd.Stderr = &diag
		raw, e := cmd.Output()
		if e != nil {
			t.Fatal(op, e, diag.String())
		}
		return raw
	}
	seen := map[string]bool{}
	ids := map[string]string{}
	for _, phase := range []string{"Describe", "Describe", "GroupDecision", "Reviewer"} {
		if task.Phase != phase {
			t.Fatal("phase", task.Phase, phase)
		}
		var page struct {
			Data   []byte
			Total  int
			TaskID string
		}
		if e := json.Unmarshal(call("read", nil), &page); e != nil || page.Total != len(page.Data) || page.TaskID != task.TaskID {
			t.Fatal("page", e)
		}
		answer := []byte(task.Contract.Example)
		if phase == "Describe" {
			var d struct {
				Unit       struct{ URI, Body, ID string }
				Accounting struct{ Event, Disposition string }
			}
			if e := json.Unmarshal(page.Data, &d); e != nil {
				t.Fatal(e)
			}
			file := filepath.Base(d.Unit.URI)
			if (file != "member00.go" && file != "member01.go") || d.Unit.Body != strings.TrimSpace(strings.TrimPrefix(files[file], "package checkout\n")) || seen[file] || d.Accounting.Event != "OBSERVE" || d.Accounting.Disposition != "OBSERVED" || d.Unit.ID == "" {
				t.Fatal("Describe unit", d)
			}
			seen[file] = true
			ids[file] = d.Unit.ID
		} else {
			var c cat.NativeCatalogWireV3
			if e := cat.DecodeNativeV3(page.Data, &c); e != nil || len(c.Evidence) != 2 {
				t.Fatal("catalog", e)
			}
			for _, ev := range c.Evidence {
				f := filepath.Base(ev.Unit.URI)
				if ev.Unit.ID != ids[f] || !seen[f] {
					t.Fatal("catalog lost Describe identity", f)
				}
				if phase == "Reviewer" {
					ids[f] = ev.ID
				}
			}
			answer, _ = json.Marshal(cat.NativeDecisionV3{Predecessor: c.Revision, Actor: task.Actor, Reason: "bounded review", Groups: []cat.NativeGroupV3{}, Affected: []string{}})
		}
		raw := call("submit", answer)
		task = ai.DurableTask{}
		if e := json.Unmarshal(raw, &task); e != nil {
			t.Fatal(e)
		}
	}
	if task.Phase != "Published" {
		t.Fatal(task.Phase)
	}
	var result struct{ InventoryPath string }
	if e := json.Unmarshal(call("result", nil), &result); e != nil {
		t.Fatal(e)
	}
	raw, e := os.ReadFile(result.InventoryPath)
	if e != nil {
		t.Fatal(e)
	}
	copyPath := filepath.Join(t.TempDir(), "inventory.json")
	if e = os.WriteFile(copyPath, raw, 0600); e != nil {
		t.Fatal(e)
	}
	raw = nil
	for _, p := range []string{ws, home} {
		if e = os.RemoveAll(p); e != nil {
			t.Fatal(e)
		}
	}
	if _, e = os.Stat(result.InventoryPath); !os.IsNotExist(e) {
		t.Fatal("original still available", e)
	}
	// No producer memory, workspace, store or expected evidence is passed to the reader.
	cmd := exec.Command(exe, "-test.run=^TestMixedStandaloneCopyReader$")
	cmd.Dir = filepath.Dir(copyPath)
	cmd.Env = []string{"MIXED_COPY_READER=1", "PATH=", "MIXED_CASE=" + variant}
	raw, e = cmd.Output()
	if e != nil {
		t.Fatal("isolated reader", e, string(raw))
	}
	var readIDs map[string]string
	if e = json.Unmarshal(raw, &readIDs); e != nil || !maps.Equal(ids, readIDs) {
		t.Fatal("Describe/catalog identities differ from isolated reader", readIDs, e)
	}
}
func TestMixedStandaloneCopyReader(t *testing.T) {
	if os.Getenv("MIXED_COPY_READER") != "1" {
		t.Skip("isolated reader")
	}
	raw, e := os.ReadFile("inventory.json")
	if e != nil {
		t.Fatal(e)
	}
	var inv struct {
		Accepted     bool
		Authority    int
		Completeness string
		EvidenceIDs  map[string]string
		Explanation  struct {
			Items map[string]struct {
				File        string
				Observation struct{ Status, Excerpt string }
			}
		}
		PartitionAccounting pa.Coverage
	}
	if e = json.Unmarshal(raw, &inv); e != nil {
		t.Fatal(e)
	}
	if inv.Accepted || inv.Authority != 0 || inv.Completeness != "UNKNOWN" || len(inv.Explanation.Items) != 2 || len(inv.PartitionAccounting.Ranges) != 2 {
		t.Fatal("inventory authority or coverage")
	}
	readIDs := map[string]string{}
	for anchor, item := range inv.Explanation.Items {
		want := map[string]string{"member00.go": "LocalRun", "member01.go": "local"}[item.File]
		if want == "" || item.Observation.Excerpt != want || item.Observation.Status != "OBSERVED_SELECTION_SPELLING" || inv.EvidenceIDs[anchor] == "" {
			t.Fatal("portable Describe identity", anchor, item)
		}
		readIDs[item.File] = inv.EvidenceIDs[anchor]
	}
	if len(readIDs) != 2 {
		t.Fatal("missing portable item", readIDs)
	}
	// Decode the public relation independently of its producer's Go types.
	var portable struct {
		PartitionAccounting struct {
			Ranges []struct {
				Ordinal int
				Calls   []struct {
					Method, CallerFile, CalleeFile             string
					Operation                                  uint64
					CallerSelection, CalleeSelection, Callsite lsp.Range
				}
			}
		}
	}
	if err := json.Unmarshal(raw, &portable); err != nil {
		t.Fatal(err)
	}
	span := func(a, b uint32) lsp.Range {
		return lsp.Range{Start: lsp.Position{Line: 1, Character: a}, End: lsp.Position{Line: 1, Character: b}}
	}
	found := false
	for _, r := range portable.PartitionAccounting.Ranges {
		for _, c := range r.Calls {
			if r.Ordinal == 0 && c.Operation != 0 && (c.Method == "callHierarchy/incomingCalls" || c.Method == "callHierarchy/outgoingCalls") && c.CallerFile == "member00.go" && c.CallerSelection == span(5, 13) && c.CalleeFile == "member01.go" && c.CalleeSelection == span(5, 10) && c.Callsite == span(29, 34) {
				found = true
			}
		}
	}
	variant := os.Getenv("MIXED_CASE")
	if variant != "" {
		if found {
			t.Fatal("unobserved baseline call survived", variant)
		}
		calls := portable.PartitionAccounting.Ranges[0].Calls
		if variant == "withheld" {
			if len(calls) != 0 {
				t.Fatal("withheld calls became observations", calls)
			}
		} else {
			if len(calls) != 1 {
				t.Fatal("changed response not preserved", variant, calls)
			}
			c := calls[0]
			wantCaller := "member00.go"
			site := span(29, 34)
			if variant == "reverse" {
				wantCaller = "member01.go"
				site = span(5, 10)
			}
			if c.CallerFile != wantCaller || c.CalleeFile != "member00.go" || c.CalleeSelection != span(5, 13) || c.Callsite != site || c.Operation == 0 || c.Method != "callHierarchy/outgoingCalls" {
				t.Fatal("wrong changed call", variant, c)
			}
		}
	} else if !found {
		t.Fatal("copied inventory missing attributable LocalRun -> local at member00.go:1:29-34 targeting member01.go:1:5-10")
	}
	if len(portable.PartitionAccounting.Ranges[1].Calls) != 0 {
		t.Fatal("cross-range call was promoted")
	}
	if variant == "" {
		calls := portable.PartitionAccounting.Ranges[0].Calls
		if len(calls) != 1 || calls[0].Operation != 9 || calls[0].Method != "callHierarchy/outgoingCalls" {
			t.Fatal("call not bound to fixture outgoing exchange #9", calls)
		}
	}
	last := inv.PartitionAccounting.Ranges[1]
	if !slices.Equal(last.Unavailable, []pa.Gap{{Method: "textDocument/definition", File: "checkout.go", Line: 1, Character: 29}}) {
		t.Fatal("unissued cross-range gap", last.Unavailable)
	}
	for i, r := range inv.PartitionAccounting.Ranges {
		file, method, char := "checkout.go", "textDocument/definition", uint32(29)
		if i == 1 {
			file, method, char = "price.go", "textDocument/references", 5
		}
		if r.Ordinal != i || !strings.HasPrefix(r.Completion, "sha256:") {
			t.Fatal("missing range provenance", i)
		}
		ok := false
		for _, q := range r.ObservedQueries {
			if i == 1 && q.File == "checkout.go" && q.Method == "textDocument/definition" && q.Line == 1 && q.Character == 29 {
				t.Fatal("unissued lookup also labeled observed", q)
			}
			if q.File == file && q.Method == method && q.Line == 1 && q.Character == char && q.Disposition == "OBSERVED_NONEMPTY" {
				ok = true
			}
		}
		if !ok {
			t.Errorf("range %d lost structural observation: %s %s 1:%d", i, file, method, char)
		}
	}
	if !t.Failed() {
		if e := json.NewEncoder(os.Stdout).Encode(readIDs); e != nil {
			t.Fatal(e)
		}
		os.Exit(0)
	}
}
