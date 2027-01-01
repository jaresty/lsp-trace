package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"lsp-trace/census"
	"lsp-trace/internal/acquisition/provider"
	"lsp-trace/internal/fileuri"
	"lsp-trace/internal/jsonrpc"
	"lsp-trace/internal/lsp"
	"lsp-trace/internal/server"
	inv "lsp-trace/inventory"
)

// Explicit opt-in: real installed gopls, never the repository as its workspace.
// The test owns every fixture/config/store path and performs no installation.
func TestLiveCensusRetainedWorkflow(t *testing.T) {
	gopls := os.Getenv("MINIMAL_LIVE_GOPLS")
	if gopls == "" {
		t.Fatal("required prerequisite: MINIMAL_LIVE_GOPLS; run python scripts/check_native_contracts.py with installed pinned gopls")
	}
	if !filepath.IsAbs(gopls) {
		t.Fatal("absolute installed gopls required")
	}
	runCaptureRetainedWorkflow(t, gopls, "")
}

// Both the opt-in provider and controlled subprocess exercise this exact path.
func runCaptureRetainedWorkflow(t *testing.T, providerCommand, providerArgs string) {
	base := t.TempDir()
	t.Chdir(base)
	fixture, store, configRoot := filepath.Join(base, "source"), filepath.Join(base, "store"), filepath.Join(base, "config")
	for _, dir := range []string{fixture, store, filepath.Join(configRoot, "lsp-trace")} {
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("XDG_CONFIG_HOME", configRoot)
	t.Setenv("GOPLSCACHE", filepath.Join(base, "gopls-cache"))
	t.Setenv("GOWORK", "off")
	t.Setenv("GOPROXY", "off")
	t.Setenv("GOSUMDB", "off")
	t.Setenv("GOTOOLCHAIN", "local")
	t.Setenv("GOTELEMETRY", "off")
	t.Setenv("GOPACKAGESDRIVER", "off")
	t.Setenv("GOFLAGS", "-mod=readonly")
	if err := os.WriteFile(filepath.Join(fixture, "go.mod"), []byte("module example.invalid/tiny\n\ngo 1.27.4\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(fixture, "tiny.go"), []byte("package tiny\nfunc Caller() int { return Callee() }\nfunc Callee() int { return 7 }\n"), 0600); err != nil {
		t.Fatal(err)
	}
	captureCommitFixture(t, fixture)
	gitExecutable, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	gitExecutable, err = filepath.Abs(gitExecutable)
	if err != nil {
		t.Fatal(err)
	}
	config := filepath.Join(configRoot, "lsp-trace", "config.toml")
	storeOnly := "artifact_store = " + strconv.Quote(store) + "\n"
	if err := os.WriteFile(config, []byte(storeOnly+"default_profile = \"go\"\n[profiles.go]\ncommand = "+strconv.Quote(providerCommand)+"\n"+providerArgs), 0600); err != nil {
		t.Fatal(err)
	}
	destination := filepath.Join(base, "inventory")
	censusDirectory := filepath.Join(base, "census")
	statePath := filepath.Join(censusDirectory, "capture.json")
	evidenceDir := liveFixtureEvidence(t)
	t.Cleanup(func() {
		finalDir := filepath.Join(evidenceDir, "final")
		if err := os.MkdirAll(finalDir, 0700); err != nil {
			t.Error(err)
			return
		}
		saveLiveStore(t, finalDir, statePath, store)
	})
	fixtureSource, err := os.ReadFile(filepath.Join(fixture, "tiny.go"))
	if err != nil {
		t.Fatal(err)
	}
	saveLiveEvidence(t, evidenceDir, "tiny.go", fixtureSource)
	plan := provider.CapturePlan{Version: provider.CapturePlanVersion, DownDepth: 1, UpDepth: 0}
	for _, line := range []uint32{1, 2} {
		plan.Queries = append(plan.Queries, provider.CaptureQuery{Path: "tiny.go", Digest: fmt.Sprintf("sha256:%x", sha256.Sum256(fixtureSource)), ByteLength: uint64(len(fixtureSource)), Encoding: "utf-16", Position: lsp.Position{Line: line, Character: 5}, Prepare: true, Outgoing: true})
	}
	planRaw, err := json.Marshal(plan)
	if err != nil {
		t.Fatal(err)
	}
	planPath := filepath.Join(base, "queries.json") // outside the clean Git workspace
	if err := os.WriteFile(planPath, planRaw, 0600); err != nil {
		t.Fatal(err)
	}
	saveLiveEvidence(t, evidenceDir, "queries.json", planRaw)
	closed := 0
	testHookOwnedTransportClosed = func(p *server.Process, conn *jsonrpc.Conn) error {
		if p.Cmd.ProcessState == nil || !p.Cmd.ProcessState.Success() {
			return errors.New("provider not successfully reaped")
		}
		select {
		case <-conn.Done():
		default:
			return errors.New("provider reader not joined")
		}
		raw, err := os.ReadFile(statePath)
		if err != nil {
			return err
		}
		var e census.CaptureManifest
		if err = json.Unmarshal(raw, &e); err != nil {
			return err
		}
		if e.Status != "acquiring" {
			return errors.New("terminal state published before owned cleanup boundary")
		}
		closed++
		t.Logf("owned provider pid=%d successfully waited; transport joined; snapshot still acquiring", p.Cmd.Process.Pid)
		return nil
	}
	defer func() { testHookOwnedTransportClosed = nil }()
	var output, diagnostic bytes.Buffer
	code := runContext(context.Background(), []string{"census", "capture", fixture, censusDirectory, "--queries", planPath}, &output, &diagnostic)
	saveLiveEvidence(t, evidenceDir, "census.stdout", output.Bytes())
	saveLiveEvidence(t, evidenceDir, "census.stderr", diagnostic.Bytes())
	saveLiveStore(t, evidenceDir, statePath, store)
	if code != 0 {
		t.Fatalf("CAPTURE FAILED code=%d stderr=%s stdout=%s", code, diagnostic.String(), output.String())
	}
	var captured census.CaptureManifest
	if err := json.Unmarshal(output.Bytes(), &captured); err != nil {
		t.Fatal(err)
	}
	if captured.Version != census.CaptureVersion || captured.Status != "completed" || captured.Evidence == nil {
		t.Fatal("capture not completed")
	}
	if _, err := os.Stat(filepath.Join(censusDirectory, "inventory.json")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("census wrote inventory state")
	}
	output.Reset()
	diagnostic.Reset()
	if code := runContext(context.Background(), []string{"inventory", "start", censusDirectory, destination}, &output, &diagnostic); code != 0 {
		t.Fatal("inventory start", diagnostic.String())
	}
	var acquired inv.View
	if err := json.Unmarshal(output.Bytes(), &acquired); err != nil {
		t.Fatal(err)
	}
	statePath = filepath.Join(destination, "inventory.json")
	// Capture native evidence, full pages and source bindings BEFORE semantic assertions.
	sequence := 0
	captureRead := func(selection inv.Selection) (inv.View, error) {
		sequence++
		raw, _ := json.Marshal(selection)
		var stdout, stderr bytes.Buffer
		status := runContext(context.Background(), []string{"inventory", "read", destination, string(raw)}, &stdout, &stderr)
		prefix := fmt.Sprintf("read-%03d", sequence)
		saveLiveEvidence(t, evidenceDir, prefix+".selection", raw)
		saveLiveEvidence(t, evidenceDir, prefix+".stdout", stdout.Bytes())
		saveLiveEvidence(t, evidenceDir, prefix+".stderr", stderr.Bytes())
		var v inv.View
		if status != 0 {
			return v, fmt.Errorf("read %s: code=%d %s", raw, status, stderr.String())
		}
		err := json.Unmarshal(stdout.Bytes(), &v)
		return v, err
	}
	structure, err := collectLiveStructure(captureRead)
	if err != nil {
		t.Fatal(err)
	}
	exported, err := captureRead(inv.Selection{Export: &inv.ReferenceExportRequest{}})
	if err != nil {
		t.Fatal(err)
	}
	rows, err := collectLivePages(captureRead, "Index")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = collectLivePages(captureRead, "Coverage"); err != nil {
		t.Fatal(err)
	}
	canonicalFixture, err := filepath.EvalSymlinks(fixture)
	if err != nil {
		t.Fatal(err)
	}
	for name, value := range map[string]any{"structure-collected.json": structure, "references.json": exported, "index-collected.json": rows} {
		raw, err := json.MarshalIndent(value, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		saveLiveEvidence(t, evidenceDir, name, raw)
	}
	if err = checkCaptureNativePartition(structure, exported.References, rows, fileuri.FromPath(filepath.Join(canonicalFixture, "tiny.go")), fixtureSource); err != nil {
		t.Fatal(err)
	}
	checkCaptureNativeOracleMutations(t, structure, exported.References, rows, fileuri.FromPath(filepath.Join(canonicalFixture, "tiny.go")), fixtureSource)
	if acquired.Status != "ready" || acquired.Run == "" || closed != 1 || acquired.Coverage != structure.Coverage {
		t.Fatalf("not ready with partition-corresponding coverage after cleanup: %+v closed=%d", acquired, closed)
	}
	if _, err := os.Stat(statePath + ".inventory-writer"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("guard not released: %v", err)
	}
	t.Logf("capture inventory ready: run=%s evidence=%d", acquired.Run, acquired.Coverage.EvidenceRecords)
	// Exercise a cleanup failure through the SAME actual acquisition/owner path.
	failedDir := filepath.Join(base, "cleanup-failure")
	cleanupSentinel := errors.New("controlled owned cleanup failure")
	testHookOwnedTransportClosed = func(p *server.Process, conn *jsonrpc.Conn) error {
		if p.Cmd.ProcessState == nil || !p.Cmd.ProcessState.Success() {
			return errors.New("missing successful Wait")
		}
		select {
		case <-conn.Done():
		default:
			return errors.New("missing reader join")
		}
		raw, err := os.ReadFile(filepath.Join(failedDir, "capture.json"))
		if err != nil {
			return err
		}
		var manifest census.CaptureManifest
		if err := json.Unmarshal(raw, &manifest); err != nil {
			return err
		}
		if manifest.Status != "acquiring" {
			return errors.New("failure terminal published before cleanup")
		}
		closed++
		return cleanupSentinel
	}
	output.Reset()
	diagnostic.Reset()
	code = runContext(context.Background(), []string{"census", "capture", fixture, failedDir, "--queries", planPath}, &output, &diagnostic)
	saveLiveEvidence(t, evidenceDir, "cleanup-failure.stdout", output.Bytes())
	saveLiveEvidence(t, evidenceDir, "cleanup-failure.stderr", diagnostic.Bytes())
	if code == 0 || !strings.Contains(diagnostic.String(), cleanupSentinel.Error()) {
		t.Fatal("cleanup failure did not return the injected failure", diagnostic.String())
	}
	raw, err := os.ReadFile(filepath.Join(failedDir, "capture.json"))
	if err != nil {
		t.Fatal(err)
	}
	saveLiveEvidence(t, evidenceDir, "cleanup-failure-snapshot.json", raw)
	var failed census.CaptureManifest
	if err = json.Unmarshal(raw, &failed); err != nil || failed.Status != "failed" || failed.Evidence == nil || closed != 2 {
		t.Fatalf("cleanup failure state: %s %v", raw, err)
	}
	t.Log("actual acquisition with injected cleanup failure persisted failed, never ready")
	testHookOwnedTransportClosed = nil
	if _, err := os.Stat(filepath.Join(failedDir, "inventory.json")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("failed capture wrote inventory state")
	}
	// Only committed Git remains after BOTH acquisitions. No provider or workspace fallback.
	if err = os.WriteFile(config, []byte(storeOnly), 0600); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"tiny.go", "go.mod"} {
		if err = os.Remove(filepath.Join(fixture, name)); err != nil {
			t.Fatal(err)
		}
	}
	gitOnly := nativeWorkflowGitOnly(t, gitExecutable)
	t.Setenv("PATH", gitOnly)
	if _, err := exec.LookPath("gopls"); err == nil {
		t.Fatal("real provider remains available")
	}
	if _, err := os.Stat(filepath.Join(fixture, ".git")); err != nil {
		t.Fatal(err)
	}
	read := func(selection string) (inv.View, int, string) {
		output.Reset()
		diagnostic.Reset()
		args := []string{"inventory", "read", destination}
		if selection != "" {
			args = append(args, selection)
		}
		code := runContext(context.Background(), args, &output, &diagnostic)
		var view inv.View
		if code == 0 {
			if err := json.Unmarshal(output.Bytes(), &view); err != nil {
				t.Fatal(err)
			}
		}
		return view, code, diagnostic.String()
	}
	view, code, diag := read("")
	if code != 0 || view.Run != acquired.Run || !strings.Contains(view.ReferenceValidation, "DEFERRED") {
		t.Fatalf("offline metadata: %+v %d %s", view, code, diag)
	}
	view, code, diag = read(`{"Export":{}}`)
	if code != 0 || view.References == nil || !strings.Contains(view.ReferenceValidation, "EXACT_CAPTURE_REPLAY_VALIDATED") || len(view.ReferenceGlobalDependencies) == 0 {
		t.Fatalf("offline replay: %+v %d %s", view, code, diag)
	}
	t.Log("provider-free metadata AND exact retained replay passed with working-tree source absent and Git-only PATH")
	nativeWorkflowOfflineControls(t, read, fixture, gitOnly, view.References)
	acquisition := filepath.Join(store, census.CaptureArtifactPrefix+view.References.Acquisition.ID+".json")
	original, err := os.ReadFile(acquisition)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Remove(acquisition); err != nil {
		t.Fatal(err)
	}
	if _, code, _ = read(""); code == 0 {
		t.Fatal("missing acquisition metadata accepted")
	}
	if err = os.WriteFile(acquisition, bytes.Repeat([]byte("x"), len(original)), 0600); err != nil {
		t.Fatal(err)
	}
	if _, code, _ = read(""); code == 0 {
		t.Fatal("corrupt acquisition metadata accepted")
	}
	if err = os.WriteFile(acquisition, original, 0600); err != nil {
		t.Fatal(err)
	}
	global := view.ReferenceGlobalDependencies[0]
	object := filepath.Join(store, strings.TrimPrefix(global.Digest, "sha256:"))
	original, err = os.ReadFile(object)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Remove(object); err != nil {
		t.Fatal(err)
	}
	if _, code, diag = read(""); code == 0 {
		t.Fatalf("fresh current-format reopen bypassed global admission: %s", diag)
	}
	if _, code, _ = read(`{"Export":{}}`); code == 0 {
		t.Fatal("missing global object accepted")
	}
	if err = os.WriteFile(object, bytes.Repeat([]byte("x"), len(original)), 0600); err != nil {
		t.Fatal(err)
	}
	if _, code, _ = read(`{"Export":{}}`); code == 0 {
		t.Fatal("corrupt global object accepted")
	}
	if err = os.WriteFile(object, original, 0600); err != nil {
		t.Fatal(err)
	}
	if _, code, diag = read(`{"Export":{}}`); code != 0 {
		t.Fatalf("restored replay: %s", diag)
	}
	t.Log("missing/corrupt acquisition metadata and explicit global-read dependencies failed closed; restored replay passed")
	for _, dir := range []string{store, destination, censusDirectory, failedDir} {
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range entries {
			if strings.HasPrefix(e.Name(), ".object-stage-") || strings.HasPrefix(e.Name(), ".inventory-") || strings.HasSuffix(e.Name(), ".inventory-writer") {
				t.Fatalf("cleanup residue: %s", filepath.Join(dir, e.Name()))
			}
		}
	}
}
