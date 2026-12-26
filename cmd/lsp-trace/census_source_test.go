package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"lsp-trace/internal/acquisition"
	"lsp-trace/internal/acquisition/provider"
	ca "lsp-trace/internal/censusacquisition"
	"lsp-trace/internal/publication"
	"lsp-trace/internal/sourceobject"
	inv "lsp-trace/inventory"
)

func configureSourceCensusPeer(t *testing.T, store string) {
	t.Helper()
	t.Setenv("INVENTORY_SOURCE_PEER", "1")
	configureGlobalFixture(t, store, "default_profile='controlled'\n[profiles.controlled]\ncommand="+strconv.Quote(os.Args[0])+"\nargs=['-test.run=^TestInventorySourcePeer$']\nlanguage_ids=['go']\n")
}

func TestCensusSourceCanonical(t *testing.T) {
	workspace, store := t.TempDir(), t.TempDir()
	source := []byte("package p\nfunc A() { B() }\nfunc B() {}\n")
	if err := os.WriteFile(filepath.Join(workspace, "main.go"), source, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(workspace, "excluded.go"), []byte("package p\nfunc Excluded() {}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(workspace, "pruned"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(workspace, "pruned", "hidden.go"), []byte("package p\nfunc Hidden() {}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	configureSourceCensusPeer(t, store)
	directory := filepath.Join(t.TempDir(), "inventory")
	var out, stderr bytes.Buffer
	if code := runCensusWithDependencies([]string{workspace, directory, "--exclude", "excluded.go", "--prune-dir", "pruned", "--down-depth", "1", "--up-depth", "1"}, &out, &stderr, censusRunnerDependencies{}); code != 0 {
		t.Fatalf("canonical census: %s", stderr.String())
	}
	var started censusInventoryView
	if err := json.Unmarshal(out.Bytes(), &started); err != nil {
		t.Fatal(err)
	}
	if started.Status != "ready" || started.Next == nil || len(started.Index) != 1 || started.Page == nil || started.Page.Next == "" || started.Coverage.Pending != 2 {
		t.Fatalf("handoff: %+v", started)
	}
	entries, err := os.ReadDir(directory)
	if err != nil || len(entries) != 1 || entries[0].Name() != "inventory.json" {
		t.Fatalf("directory layout: %v %v", entries, err)
	}
	call := func(body []byte, args ...string) []byte {
		t.Helper()
		var stdout, errors bytes.Buffer
		if code := runInventory(t.Context(), args, bytes.NewReader(body), &stdout, &errors); code != 0 {
			t.Fatalf("inventory %v: %s", args, errors.String())
		}
		return bytes.Clone(stdout.Bytes())
	}
	read := func(selection inv.Selection) inv.View {
		t.Helper()
		raw, _ := json.Marshal(selection)
		var view inv.View
		if err := json.Unmarshal(call(raw, "read", directory, string(started.Run), "-"), &view); err != nil {
			t.Fatal(err)
		}
		return view
	}
	indexed := read(inv.Selection{Index: &inv.PageRequest{Size: 10}})
	if len(indexed.Index) != 2 {
		t.Fatalf("selected denominator: %d", len(indexed.Index))
	}
	exported := read(inv.Selection{Export: &inv.ReferenceExportRequest{}})
	if exported.References == nil || len(exported.References.Sources) != 1 || exported.References.Version != inv.ReferenceVersion {
		t.Fatalf("wrong provider reference contract: %+v", exported.References)
	}
	root, err := openConfiguredArtifactStore("")
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	objects, err := sourceobject.NewUnbounded(root)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := publication.ReadObjectExactContext(t.Context(), root, "inventory-provider-", exported.References.Acquisition)
	if err != nil {
		t.Fatal(err)
	}
	var retained struct{ Provider provider.RetainedRecord }
	if err := json.Unmarshal(raw, &retained); err != nil {
		t.Fatal(err)
	}
	evidence, err := provider.ValidateRetained(retained.Provider, objects)
	if err != nil {
		t.Fatal(err)
	}
	request := evidence.Projection().Request
	if request.RootTraversalPolicy != acquisition.CensusFrontiersV1 || request.CompletionPolicy != acquisition.CensusEvidenceV1 || !reflect.DeepEqual(request.Limits, acquisition.Limits{}) {
		t.Fatalf("wrong scope/quota injection: %+v", request)
	}
	if evidence.Scope().DownDepth != 1 || evidence.Scope().UpDepth != 1 || !reflect.DeepEqual(evidence.Scope().PrunedDirectories, []string{"pruned"}) {
		t.Fatal("scope selection changed")
	}
	weights, err := evidence.GroupingInput(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if weights.WeightPolicy != ca.MixedWeightPolicyV2 || len(weights.Nodes) != 2 || weights.Occurrences.Mass.CallSites != 6 {
		t.Fatalf("occurrence parity: %+v", weights)
	}
	object, err := objects.Get(evidence.Sources()[0].Object)
	if err != nil || !bytes.Equal(object.Bytes, source) {
		t.Fatalf("exact source identity/content: %v", err)
	}
	before := sourceCensusObjects(t, store)
	// All following semantic work is offline, including exact source selection.
	if err := os.RemoveAll(workspace); err != nil {
		t.Fatal(err)
	}
	t.Setenv("INVENTORY_SOURCE_PEER", "")
	var approved []string
	describe := []byte(`{"verdict":"COMPLETE","target_role":"controlled source declaration","consumer_need":{"status":"UNRESOLVED","value":""},"provided_behavior":{"value":"declares a synthetic function","consumer_relative":false},"boundary_contribution":"source observation","limitations":["protocol fixture only"]}`)
	for i, entry := range indexed.Index {
		task := entry.Task
		assignment := call(nil, "assignment", directory, string(started.Run), string(task.ID), strconv.FormatUint(uint64(task.Revision), 10), string(task.Evidence), task.Kind)
		if !bytes.Contains(assignment, []byte("func ")) {
			t.Fatal("assignment lost source content")
		}
		call(describe, "respond", directory, string(started.Run), string(task.ID), strconv.FormatUint(uint64(task.Revision), 10), "controlled-author", "describe", "-")
		item := read(inv.Selection{Evidence: []inv.EvidenceRef{entry.Evidence}}).Items[0]
		if i == 0 {
			call([]byte("narrow the claim"), "respond", directory, string(started.Run), string(item.Task.ID), strconv.FormatUint(uint64(item.Task.Revision), 10), "controlled-reviewer", "revise", item.Candidate.ID, "-")
			item = read(inv.Selection{Evidence: []inv.EvidenceRef{entry.Evidence}}).Items[0]
			call(describe, "respond", directory, string(started.Run), string(item.Task.ID), strconv.FormatUint(uint64(item.Task.Revision), 10), "controlled-author", "describe", "-")
			item = read(inv.Selection{Evidence: []inv.EvidenceRef{entry.Evidence}}).Items[0]
		}
		call([]byte("controlled independent actor label; protocol only"), "respond", directory, string(started.Run), string(item.Task.ID), strconv.FormatUint(uint64(item.Task.Revision), 10), "controlled-reviewer", "approve", item.Candidate.ID, "-")
		approved = append(approved, item.Candidate.ID)
	}
	grouping := read(inv.Selection{Grouping: true}).Grouping
	proposal, _ := json.Marshal(inv.GroupProposal{Groups: []inv.Group{{ID: "source-group", Label: "Controlled declarations", Reason: "fixture", Members: approved}}, RejectionConditions: []string{"unsupported behavior"}, Uncertainty: "not semantic acceptance"})
	answer, _ := json.Marshal(inv.Answer{Grouping: proposal})
	call(answer, "submit", directory, string(started.Run), string(grouping.Task.ID), strconv.FormatUint(uint64(grouping.Task.Revision), 10), "controlled-author")
	grouping = read(inv.Selection{Grouping: true}).Grouping
	answer, _ = json.Marshal(inv.Answer{Review: &inv.Decision{Candidate: grouping.Candidate.ID, Approve: true, Reason: "controlled review label"}})
	call(answer, "submit", directory, string(started.Run), string(grouping.Task.ID), strconv.FormatUint(uint64(grouping.Task.Revision), 10), "controlled-reviewer")
	grouping = read(inv.Selection{Grouping: true}).Grouping
	if len(grouping.Groups) != 1 || len(grouping.Groups[0].Descriptions) != 2 {
		t.Fatal("offline semantic grouping lost")
	}
	if !reflect.DeepEqual(before, sourceCensusObjects(t, store)) {
		t.Fatal("semantic continuation mutated immutable artifacts")
	}
	_, release, err := inventoryAdmit(filepath.Join(directory, "inventory.json"))
	if err != nil {
		t.Fatal(err)
	}
	out.Reset()
	stderr.Reset()
	if runInventory(t.Context(), []string{"read", directory}, nil, &out, &stderr) == 0 || !strings.Contains(stderr.String(), "busy") {
		t.Fatalf("read bypassed guard: %s", stderr.String())
	}
	if err := release(); err != nil {
		t.Fatal(err)
	}
}

func sourceCensusObjects(t *testing.T, root string) map[string]string {
	t.Helper()
	entries, err := os.ReadDir(root)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, entry := range entries {
		if entry.IsDir() {
			t.Fatal("unexpected store subdirectory")
		}
		raw, err := os.ReadFile(filepath.Join(root, entry.Name()))
		if err != nil {
			t.Fatal(err)
		}
		out[entry.Name()] = inventoryDigest(raw)
	}
	return out
}

func TestCensusSourceCancellation(t *testing.T) {
	workspace, store := t.TempDir(), t.TempDir()
	configureSourceCensusPeer(t, store)
	if err := os.WriteFile(filepath.Join(workspace, "main.go"), []byte("package p\nfunc A(){ B() }\nfunc B(){}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(workspace, "blocked")
	t.Setenv("INVENTORY_SOURCE_BLOCK", marker)
	directory := filepath.Join(t.TempDir(), "inventory")
	options, err := parseCensusCLIOptions([]string{workspace, directory})
	if err != nil {
		t.Fatal(err)
	}
	options, err = resolveCensusDirectoryOptions(options)
	if err != nil {
		t.Fatal(err)
	}
	config, err := censusSourceConfig(options)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan int, 1)
	go func() {
		var out, stderr bytes.Buffer
		done <- runCensusDirectory(ctx, directory, config, &out, &stderr)
	}()
	watchdog := time.NewTimer(3 * time.Second)
	defer watchdog.Stop()
	tick := time.NewTicker(time.Millisecond)
	defer tick.Stop()
wait:
	for {
		select {
		case <-watchdog.C:
			t.Fatal("provider never blocked")
		case <-tick.C:
			if _, err := os.Stat(marker); err == nil {
				break wait
			}
		}
	}
	cancel()
	select {
	case code := <-done:
		if code == 0 {
			t.Fatal("canceled run succeeded")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("cleanup did not join")
	}
	var out, stderr bytes.Buffer
	if runInventory(t.Context(), []string{"read", directory}, nil, &out, &stderr) != 0 {
		t.Fatal(stderr.String())
	}
	var view inv.View
	if err := json.Unmarshal(out.Bytes(), &view); err != nil {
		t.Fatal(err)
	}
	if view.Status != "canceled" || view.Coverage.EvidenceRecords != 0 {
		t.Fatalf("canceled snapshot: %+v", view)
	}
	if _, err := os.Stat(filepath.Join(directory, "preparation.json")); !os.IsNotExist(err) {
		t.Fatal("spurious preparation file")
	}
}

func TestCensusSourceRejectsQuotaControls(t *testing.T) {
	for _, required := range []string{"census SCOPE DIRECTORY", "inventory read DIRECTORY", "inventory.json", "artifact_store"} {
		if !strings.Contains(usageText, required) {
			t.Fatalf("top-level help omits %q", required)
		}
	}
	if strings.Contains(usageText, "snapshot-native SOURCE") || strings.Contains(usageText, "positional folder inventory") {
		t.Fatal("top-level help still advertises the retired startup contract")
	}
	for _, flag := range []string{"--timeout", "--request-timeout", "--max-nodes", "--batch-targets", "--private-acquisition-diagnostic-path", "--private-control-flow-diagnostic-path"} {
		if _, err := parseCensusCLIOptions([]string{"scope", "directory", flag, "1"}); err == nil {
			t.Fatalf("ignored/retained control: %s", flag)
		}
	}
}
