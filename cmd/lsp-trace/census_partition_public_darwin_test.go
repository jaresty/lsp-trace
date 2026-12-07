//go:build darwin && lsp_trace_controlled_describe_fixture

package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"testing"
	"time"

	ai "lsp-trace/internal/applicationinventory"
	is "lsp-trace/internal/inventorysuccessor"
	"lsp-trace/internal/managedprocess"
	pa "lsp-trace/internal/partitionaccounting"
	cat "lsp-trace/internal/provisionalfeaturecatalog"

	"lsp-trace/sessionruntime"
)

func TestBarePublicStartObservedPartitions(t *testing.T) {
	t.Setenv("HOME", censusF11ProtectedHome(t))
	bin := t.TempDir()
	t.Setenv("PATH", bin)
	if e := os.WriteFile(filepath.Join(bin, "gopls"), []byte("not an executable image"), 0700); e != nil {
		t.Fatal(e)
	}
	var constructed []int
	t.Setenv(censusCallerFDEnv, "")
	t.Setenv(censusDurableCallerEnv, "")
	t.Setenv(censusDurableStoreEnv, "")
	ws := folderInventoryTemp(t)
	files := map[string]string{"checkout.go": "package checkout\nfunc Checkout() int { return price() }\n", "price.go": "package checkout\nfunc price() int { return 7 }\n", "go.mod": "module controlled.example/checkout\n\ngo 1.26\n"}
	for i := 0; i < 14; i++ {
		files[fmt.Sprintf("member%02d.go", i)] = "package checkout\n"
	}
	for k, v := range files {
		if err := os.WriteFile(filepath.Join(ws, k), []byte(v), 0600); err != nil {
			t.Fatal(err)
		}
	}
	var wires []*folderInventoryWire
	starter := func() (sessionruntime.Starter, error) {
		w := newFolderInventoryWire(t, ws)
		wires = append(wires, w)
		return terminalStarter{child: w}, nil
	}
	deps := productionCensusRunnerDependencies()
	deps.lookPath = func(string) (string, error) { return "/never-executed/provider", nil }
	deps.newStarter = starter
	deps.runOwnedInventory = func(o censusCLIOptions, out, diag io.Writer) int {
		return o.startWithConstruction(out, diag, func(b ai.InventoryNativeBatchV1, end time.Time, _ *managedprocess.OrdinaryLinuxPreparationV1) (sessionruntime.PrivateDiscoveryConstruction, error) {
			c, err := censusProductionInventoryConstruction(b, end, nil)
			if err != nil {
				return sessionruntime.PrivateDiscoveryConstruction{}, err
			}
			if len(constructed) >= 2 || c.Limits.SourceBytes != 16*(1<<20+1) {
				t.Fatal("unexpected production construction quote", c.Limits.SourceBytes)
			}
			constructed = append(constructed, len(c.Members))
			c.NewStarter = starter
			return c, nil
		})
	}
	var out, diag bytes.Buffer
	quotes := sessionruntime.ObservePartitionQuotes(ws)
	code := runCensusWithDependencies([]string{ws}, &out, &diag, deps)
	sourceReads := quotes()
	reads := map[string]int{}
	directional := map[string]int{}
	for _, q := range sourceReads {
		if q.Cap != uint64(16*(1<<20+1)) || q.Limit != len(files[q.Member]) {
			t.Fatal("source charge and enforced read bound", q)
		}
		reads[q.Member]++
		if strings.Contains(q.Caller, "ExecuteCallHierarchyDirectionsPrivate") {
			directional[q.Member]++
		}
	}
	if len(reads) != 17 || len(sourceReads) != 17 || reads["go.mod"] != 1 || len(directional) != 0 {
		t.Fatal("missed initial supply or directional re-read", reads, directional)
	}
	observed := 0
	for i, w := range wires {
		methods := map[string]int{}
		for _, reply := range w.snapshot() {
			methods[reply.method]++
		}
		t.Logf("provider partition %d successful replies: %v", i, methods)
		for _, reply := range w.snapshot() {
			if reply.method == "textDocument/documentSymbol" {
				observed++
				break
			}
		}
	}
	if !slices.Equal(constructed, []int{16, 1}) || observed != 2 {
		t.Fatalf("bare start: expected two actual provider acquisition partitions; got %d (exit %d, stdout %s, stderr %s)", observed, code, out.String(), diag.String())
	}
	var owner struct{ RunID, Store string }
	if e := json.NewDecoder(bytes.NewReader(diag.Bytes())).Decode(&owner); e != nil {
		t.Fatal(e)
	}
	var order []string
	var proofs []string
	var missing int
	for i := 0; i < 2; i++ {
		name := filepath.Join(owner.Store, fmt.Sprintf("partition-%s-%06d", owner.RunID, i), "observation.json")
		raw, e := os.ReadFile(name)
		if e != nil {
			t.Fatal("missing committed range", i, e)
		}
		var rec struct {
			Run, Completion        string
			Ordinal                int
			Members                []struct{ Path string }
			UnavailableDefinitions []is.PartitionDefinitionGap
		}
		if e = json.Unmarshal(raw, &rec); e != nil || rec.Run != owner.RunID || rec.Ordinal != i || !strings.HasPrefix(rec.Completion, "sha256:") || len(rec.Members) > 16 {
			t.Fatal("invalid committed range", i, e)
		}
		for _, m := range rec.Members {
			order = append(order, m.Path)
		}
		proofs = append(proofs, rec.Completion)
		missing += len(rec.UnavailableDefinitions)
	}
	var want []string
	for k := range files {
		want = append(want, k)
	}
	sort.Strings(want)
	if !slices.Equal(order, want) || proofs[0] == proofs[1] || missing != 0 {
		t.Fatal("range identity or missing definition accounting", order, proofs, missing)
	}
	t.Logf("two committed ranges reconciled: %d plan members; %d unavailable cross-range definition", len(order), missing)
	if code != 0 {
		t.Fatal(code, diag.String())
	}
	var task ai.DurableTask
	if e := json.Unmarshal(out.Bytes(), &task); e != nil {
		t.Fatal(e)
	}
	call := func(key string, data []byte) []byte {
		t.Helper()
		argv := task.Contract.Operations[key]
		if len(argv) < 4 || argv[1] != "census" || argv[2] != "durable" {
			t.Fatal("missing operation", key, argv)
		}
		var o, d bytes.Buffer
		if n := runCensusDurable(argv[3:], bytes.NewReader(data), &o, &d); n != 0 {
			t.Fatal(key, n, d.String())
		}
		return o.Bytes()
	}
	for i, file := range []string{"checkout.go", "price.go"} {
		if task.Phase != "Describe" {
			t.Fatal(task.Phase)
		}
		var page struct{ Data []byte }
		var in struct {
			LeadID string
			Unit   struct{ URI string }
		}
		if json.Unmarshal(call("read", nil), &page) != nil || json.Unmarshal(page.Data, &in) != nil || filepath.Base(in.Unit.URI) != file || in.LeadID != fmt.Sprintf("range-%06d-root", i) {
			t.Fatal("wrong range", in)
		}
		next := call("submit", []byte(task.Contract.Example))
		task = ai.DurableTask{}
		if json.Unmarshal(next, &task) != nil {
			t.Fatal("missing next task")
		}
	}
	for _, phase := range []string{"GroupDecision", "Reviewer"} {
		if task.Phase != phase {
			t.Fatal("unexpected task", task.Phase)
		}
		var page struct {
			Data  []byte
			Total int
		}
		if e := json.Unmarshal(call("read", nil), &page); e != nil || len(page.Data) != page.Total {
			t.Fatal("read", e)
		}
		var catalog cat.NativeCatalogWireV3
		if e := cat.DecodeNativeV3(page.Data, &catalog); e != nil || len(catalog.Evidence) != 2 {
			t.Fatal("unexpected semantic evidence", e)
		}
		answer, _ := json.Marshal(cat.NativeDecisionV3{Predecessor: catalog.Revision, Actor: task.Actor, Reason: "bounded caller " + phase + ": no grouping proposed", Groups: []cat.NativeGroupV3{}, Affected: []string{}})
		next := call("submit", answer)
		task = ai.DurableTask{}
		if e := json.Unmarshal(next, &task); e != nil {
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
	var inv struct {
		Completeness        string
		PartitionAccounting *pa.Coverage
		MixedTraces         map[string]struct {
			ReferenceGaps []struct {
				Reason          string
				BindingRequests []string
			}
		}
		Dispositions []ai.Disposition
		Groups       []json.RawMessage
	}
	if e = json.Unmarshal(raw, &inv); e != nil {
		t.Fatal(e)
	}
	coverage := inv.PartitionAccounting
	if coverage == nil || coverage.Run != owner.RunID || coverage.PlanMembers != 17 || coverage.EligibleSources != 16 || len(coverage.Ranges) != 2 || len(inv.Groups) != 0 || inv.Completeness != "UNKNOWN" {
		t.Fatalf("portable coverage: %s", raw)
	}
	order = nil
	for i, r := range coverage.Ranges {
		if r.Completion != proofs[i] || r.Ordinal != i {
			t.Fatal("wrong range proof", i)
		}
		for _, m := range r.Members {
			order = append(order, m.File)
			wantSymbols := "OBSERVED_EMPTY"
			if m.File == "checkout.go" || m.File == "price.go" {
				wantSymbols = "OBSERVED_NONEMPTY"
			}
			if m.EligibleSource != (m.File != "go.mod") || m.DocumentSymbols != wantSymbols {
				t.Fatal("wrong member accounting", m)
			}
		}
	}
	if !slices.Equal(order, want) || len(inv.MixedTraces["item-2"].ReferenceGaps) != 1 || inv.MixedTraces["item-2"].ReferenceGaps[0].Reason != "TARGET_URI_NOT_ADMITTED" || len(inv.MixedTraces["item-2"].ReferenceGaps[0].BindingRequests) != 0 || len(inv.Dispositions) != 2 {
		t.Fatal("missing range or unavailable disposition", coverage, inv.Dispositions)
	}
	for _, d := range inv.Dispositions {
		if d.Status != "DESCRIBED_UNMATCHED" {
			t.Fatal("false semantic evidence", d)
		}
	}
}
