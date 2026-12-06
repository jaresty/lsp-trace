//go:build darwin && lsp_trace_controlled_describe_fixture

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	ai "lsp-trace/internal/applicationinventory"
	is "lsp-trace/internal/inventorysuccessor"
	product "lsp-trace/internal/privatehostproductv3"
	"lsp-trace/sessionruntime"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
	"time"
)

func TestCompletionProvenanceProcess(t *testing.T) {
	mode := os.Getenv("CENSUS_PROVENANCE_PROCESS")
	if mode == "" {
		t.Skip("subprocess")
	}
	i := slices.Index(os.Args, "--")
	if i < 0 {
		t.Fatal("missing args")
	}
	args := os.Args[i+1:]
	if mode == "reader" {
		os.Exit(run(args))
	}
	if mode == "swap" || mode == "digest" {
		exerciseProvenanceRefusal(t, args[0], mode)
		os.Exit(0)
	}
	wire := newFolderInventoryWire(t, args[0])
	deps := productionCensusRunnerDependencies()
	deps.runOwnedInventory = nil
	deps.lookPath = func(string) (string, error) { return "/never-executed/provider", nil }
	starts := 0
	deps.newStarter = func() (sessionruntime.Starter, error) { starts++; return terminalStarter{child: wire}, nil }
	code := runCensusWithDependencies(args, os.Stdout, os.Stderr, deps)
	wire.Close()
	if starts != 1 {
		t.Fatal("unexpected discovery starts", starts)
	}
	os.Exit(code)
}

func provenanceProcess(t *testing.T, role string, args ...string) []byte {
	t.Helper()
	exe, e := os.Executable()
	if e != nil {
		t.Fatal(e)
	}
	if role == "legacy-producer" {
		exe = os.Getenv("CENSUS_PINNED_PROVENANCE_TEST_BINARY")
		role = "producer"
	}
	exe, e = filepath.EvalSymlinks(exe)
	if e != nil {
		t.Fatal(e)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	p := fmt.Sprintf("(version 1)(allow default)(deny network*)(deny process-exec (require-not (literal %q)))", exe)
	cmd := exec.CommandContext(ctx, "/usr/bin/sandbox-exec", append([]string{"-p", p, exe, "-test.run=^TestCompletionProvenanceProcess$", "--"}, args...)...)
	cmd.Env = append(os.Environ(), "CENSUS_PROVENANCE_PROCESS="+role)
	var diag bytes.Buffer
	cmd.Stderr = &diag
	raw, e := cmd.Output()
	if e != nil {
		t.Fatalf("%s failed: %v %s %s", role, e, diag.String(), raw)
	}
	return raw
}
func provenanceEnv(t *testing.T) {
	t.Setenv("HOME", censusF11ProtectedHome(t))
	t.Setenv("PATH", t.TempDir())
	for _, k := range []string{censusDurableCallerEnv, censusDurableStoreEnv, censusCallerFDEnv} {
		t.Setenv(k, "")
	}
}
func provenanceSource(t *testing.T) string {
	w := folderInventoryTemp(t)
	for n, b := range map[string]string{"go.mod": "module example.test/checkout\n\ngo 1.26\n", "checkout.go": "package checkout\nfunc Checkout() int { return price() }\n", "price.go": "package checkout\nfunc price() int { return 7 }\n"} {
		if e := os.WriteFile(filepath.Join(w, n), []byte(b), 0600); e != nil {
			t.Fatal(e)
		}
	}
	return w
}
func TestCompletionProvenanceFirstAcceptance(t *testing.T) {
	provenanceEnv(t)
	w, store := provenanceSource(t), folderInventoryTemp(t)
	var task ai.DurableTask
	if e := json.Unmarshal(provenanceProcess(t, "producer", w, "--publication-root", store), &task); e != nil {
		t.Fatal(e)
	}
	if task.Phase != "Describe" || task.Status != "PENDING" {
		t.Fatal("setup", task.Phase, task.Status)
	}
	id := observedDiscovery(t, store)
	name := filepath.Join(store, "durable", "inventory-run-"+task.RunID+".json")
	b, e := os.ReadFile(name)
	if e != nil {
		t.Fatal(e)
	}
	var env struct {
		Content struct {
			DiscoveryCompletion string
			PreviousTaskID      string
			Sequence            int
		}
	}
	if e = json.Unmarshal(b, &env); e != nil {
		t.Fatal(e)
	}
	if env.Content.DiscoveryCompletion != id {
		t.Fatalf("producer.first_acceptance.covers_A: got %q want observed %q", env.Content.DiscoveryCompletion, id)
	}
	if env.Content.PreviousTaskID != "" || env.Content.Sequence != 1 {
		t.Fatal("producer.first_head.predecessor_absent")
	}
	checkProvenanceFreshRead(t, task)
	// Re-read after the paid input read. Change only the provenance value, fix
	// the outer checksum, and retain the existing acceptance candidate/receipt.
	b, e = os.ReadFile(name)
	if e != nil {
		t.Fatal(e)
	}
	var wrapper struct {
		Digest  string
		Content json.RawMessage
	}
	if json.Unmarshal(b, &wrapper) != nil || bytes.Count(wrapper.Content, []byte(id)) != 1 {
		t.Fatal("tamper fixture")
	}
	otherStore := folderInventoryTemp(t)
	var other ai.DurableTask
	if err := json.Unmarshal(provenanceProcess(t, "producer", w, "--publication-root", otherStore), &other); err != nil {
		t.Fatal(err)
	}
	otherID := observedDiscovery(t, otherStore)
	if otherID == id {
		t.Fatal("tamper requires distinct genuine completions")
	}
	wrapper.Content = bytes.Replace(wrapper.Content, []byte(id), []byte(otherID), 1)
	wrapper.Digest = censusInventoryDigest(wrapper.Content)
	b, e = json.Marshal(wrapper)
	if e != nil {
		t.Fatal(e)
	}
	if e = os.WriteFile(name, b, 0600); e != nil {
		t.Fatal(e)
	}
	var got ai.DurableTask
	if e = json.Unmarshal(provenanceProcess(t, "reader", task.Contract.Operations["current_task"][1:]...), &got); e != nil || got.TaskID != task.TaskID || got.Status != "UNCERTAIN_SPENT" {
		t.Fatalf("producer.tamper.acceptance_refuses: status=%q err=%v", got.Status, e)
	}
}
func observedDiscovery(t *testing.T, store string) string {
	t.Helper()
	heads, e := filepath.Glob(filepath.Join(store, "run-*", "folder-acquisition", "inventory-successor", "heads", "private", "v2", "*.json"))
	if e != nil {
		t.Fatal(e)
	}
	id := ""
	for _, p := range heads {
		b, e := os.ReadFile(p)
		var h struct{ Identity, Disposition string }
		if e != nil || json.Unmarshal(b, &h) != nil {
			t.Fatal("invalid discovery head")
		}
		if h.Disposition == "OBSERVED" {
			if id != "" {
				t.Fatal("multiple originals")
			}
			id = h.Identity
		}
	}
	if !validApplicationDigest(id) {
		t.Fatal("no verified fixture discovery", heads)
	}
	return id
}
func TestCompletionProvenanceIsEvidenceOnly(t *testing.T) {
	for _, v := range []any{is.DiscoveryCompletion{}, &is.DiscoveryCompletion{}} {
		if reflect.TypeOf(v).NumMethod() != 0 {
			t.Fatal("proof exposes operations")
		}
	}
}

func TestCompletionProvenanceSubstitution(t *testing.T) {
	provenanceEnv(t)
	for _, m := range []string{"swap", "digest"} {
		t.Run(m, func(t *testing.T) { provenanceProcess(t, m, provenanceSource(t)) })
	}
}

func exerciseProvenanceRefusal(t *testing.T, w, mode string) {
	var foreign is.DiscoveryCompletion
	var firstID string

	for _, arm := range []string{"B", "A"} {
		store := folderInventoryTemp(t)
		wire := newFolderInventoryWire(t, w)
		deps := productionCensusRunnerDependencies()
		deps.runOwnedInventory = nil
		starts := 0
		deps.lookPath = func(string) (string, error) { return "/never-executed/provider", nil }
		deps.newStarter = func() (sessionruntime.Starter, error) { starts++; return terminalStarter{child: wire}, nil }
		var handoff error
		called := false
		deps.runNativeCatalog = func(o censusCLIOptions, cfg censusCoreConfig, out, diag io.Writer) int {
			return runCensusFolderAcquisitionTo(o, cfg, diag, func(ctx context.Context, o censusCLIOptions, inputs product.InventoryNativeInputsV3, targets []product.InventoryTargetV3, leads []ai.Lead, out io.Writer, g product.ApplicationGrant, exe string, anchor is.DiscoveryProducer, proof is.DiscoveryCompletion) error {
				called = true
				id := observedDiscovery(t, store)
				// B contributes only a genuine completed proof. A's inputs,
				// targets, leads and admitted expectation go directly to the
				// production controller unchanged. This is not an equality
				// test between independently produced discovery outputs.
				if arm == "B" {
					firstID = id
					foreign = proof
					return nil
				} else {
					if firstID == id {
						t.Fatal("expected distinct observed completions")
					}
					if mode == "swap" {
						proof = foreign
					} else {
						var public is.DiscoveryCompletion
						if err := json.Unmarshal([]byte(`{"Identity":"`+id+`"}`), &public); err != nil {
							t.Fatal(err)
						}
						proof = public
					}
				}
				handoff = runCensusFolderController(ctx, o, inputs, targets, leads, out, g, exe, anchor, proof)
				if !errors.Is(handoff, is.ErrDiscoveryMismatch) {
					t.Fatalf("first presented proof must mismatch, got %v", handoff)
				}
				if _, err := anchor.TakeCompletion(proof); !errors.Is(err, is.ErrDiscoverySpent) {
					t.Fatalf("replay after mismatch: %v", err)
				}
				return handoff
			}, out)
		}
		var out, diag bytes.Buffer
		code := runCensusWithDependencies([]string{w, "--publication-root", store}, &out, &diag, deps)
		wire.Close()
		if starts != 1 || !called {
			t.Fatalf("fixture failed before handoff: starts=%d %s", starts, &diag)
		}
		if arm == "B" {
			if code != 0 || handoff != nil {
				t.Fatal("positive B", handoff, diag.String())
			}
			continue
		}
		named, e := filepath.Glob(filepath.Join(store, "durable", "inventory-run-*.json"))
		if e != nil || code == 0 || !errors.Is(handoff, is.ErrDiscoveryProvenance) || len(named) != 0 || out.Len() != 0 {
			t.Fatalf("producer.%s.refused_before_head: code=%d handoff=%v heads=%v out=%d", mode, code, handoff, named, out.Len())
		}
	}
}

func TestCompletionProvenanceLegacyRead(t *testing.T) {
	if os.Getenv("CENSUS_PINNED_PROVENANCE_TEST_BINARY") == "" {
		t.Skip("requires test binary built from pinned production sources with subprocess fixture")
	}
	provenanceEnv(t)
	store := folderInventoryTemp(t)
	var task ai.DurableTask
	if err := json.Unmarshal(provenanceProcess(t, "legacy-producer", provenanceSource(t), "--publication-root", store), &task); err != nil {
		t.Fatal(err)
	}
	head, e := os.ReadFile(filepath.Join(store, "durable", "inventory-run-"+task.RunID+".json"))
	if e != nil || bytes.Contains(head, []byte("DiscoveryCompletion")) || !bytes.Contains(head, []byte("lsp-trace.durable-inventory-head.v2")) {
		t.Fatal("not an original v2 head", e)
	}
	checkProvenanceFreshRead(t, task)
}

func checkProvenanceFreshRead(t *testing.T, task ai.DurableTask) {
	t.Helper()
	var cur ai.DurableTask
	if e := json.Unmarshal(provenanceProcess(t, "reader", task.Contract.Operations["current_task"][1:]...), &cur); e != nil || cur.TaskID != task.TaskID || cur.RunID != task.RunID || cur.Status != "PENDING" {
		t.Fatalf("fresh task: %v %+v", e, cur)
	}
	var page struct {
		RunID, TaskID string
		Total         int
		Data          []byte
	}
	if e := json.Unmarshal(provenanceProcess(t, "reader", task.Contract.Operations["read"][1:]...), &page); e != nil || page.RunID != task.RunID || page.TaskID != task.TaskID || page.Total != len(page.Data) || !bytes.Contains(page.Data, []byte("func Checkout() int { return price() }")) {
		t.Fatalf("fresh evidence: %v %d", e, page.Total)
	}
}
