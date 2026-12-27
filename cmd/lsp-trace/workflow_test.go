package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"lsp-trace/internal/jsonrpc"
	"lsp-trace/internal/server"
	inv "lsp-trace/inventory"
)

// Explicit opt-in: real installed gopls, never the repository as its workspace.
// The test owns every fixture/config/store path and performs no installation.
func TestLiveCensusRetainedWorkflow(t *testing.T) {
	gopls := os.Getenv("MINIMAL_LIVE_GOPLS")
	if gopls == "" {
		t.Skip("set MINIMAL_LIVE_GOPLS to the already installed executable")
	}
	if !filepath.IsAbs(gopls) {
		t.Fatal("absolute installed gopls required")
	}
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
	config := filepath.Join(configRoot, "lsp-trace", "config.toml")
	storeOnly := "artifact_store = " + strconv.Quote(store) + "\n"
	if err := os.WriteFile(config, []byte(storeOnly+"default_profile = \"go\"\n[profiles.go]\ncommand = "+strconv.Quote(gopls)+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	destination := filepath.Join(base, "inventory")
	statePath := filepath.Join(destination, "inventory.json")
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
		var e struct{ State struct{ Status string } }
		if err = json.Unmarshal(raw, &e); err != nil {
			return err
		}
		if e.State.Status != "acquiring" {
			return errors.New("terminal state published before owned cleanup boundary")
		}
		closed++
		t.Logf("owned provider pid=%d successfully waited; transport joined; snapshot still acquiring", p.Cmd.Process.Pid)
		return nil
	}
	defer func() { testHookOwnedTransportClosed = nil }()
	var output, diagnostic bytes.Buffer
	code := runContext(context.Background(), []string{"census", fixture, destination}, &output, &diagnostic)
	if code != 0 {
		t.Fatalf("REAL CENSUS FAILED code=%d stderr=%s stdout=%s", code, diagnostic.String(), output.String())
	}
	var acquired censusInventoryView
	if err := json.Unmarshal(output.Bytes(), &acquired); err != nil {
		t.Fatal(err)
	}
	if acquired.Status != "ready" || closed != 1 || acquired.Coverage.EvidenceRecords < 2 {
		t.Fatalf("not ready with two functions after cleanup: %+v closed=%d", acquired, closed)
	}
	if _, err := os.Stat(statePath + ".inventory-writer"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("guard not released: %v", err)
	}
	t.Logf("real census ready: run=%s evidence=%d", acquired.Run, acquired.Coverage.EvidenceRecords)
	// Exercise a cleanup failure through the SAME actual acquisition/owner path.
	failedDir := filepath.Join(base, "cleanup-failure")
	cleanupSentinel := errors.New("controlled owned cleanup failure")
	testHookOwnedTransportClosed = func(p *server.Process, conn *jsonrpc.Conn) error {
		if p.Cmd.ProcessState == nil {
			return errors.New("missing Wait")
		}
		select {
		case <-conn.Done():
		default:
			return errors.New("missing reader join")
		}
		return cleanupSentinel
	}
	output.Reset()
	diagnostic.Reset()
	if code = runContext(context.Background(), []string{"census", fixture, failedDir}, &output, &diagnostic); code == 0 {
		t.Fatal("cleanup failure returned success")
	}
	raw, err := os.ReadFile(filepath.Join(failedDir, "inventory.json"))
	if err != nil {
		t.Fatal(err)
	}
	var failed struct{ State struct{ Status string } }
	if err = json.Unmarshal(raw, &failed); err != nil || failed.State.Status != "failed" {
		t.Fatalf("cleanup failure state: %s %v", raw, err)
	}
	t.Log("actual acquisition with injected cleanup failure persisted failed, never ready")
	testHookOwnedTransportClosed = nil
	// Provider configuration is removed, source URI becomes unavailable. No fallback.
	if err = os.WriteFile(config, []byte(storeOnly), 0600); err != nil {
		t.Fatal(err)
	}
	if err = os.Rename(fixture, fixture+"-unavailable"); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", "")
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
	if code != 0 || view.References == nil || !strings.Contains(view.ReferenceValidation, "GLOBAL_SEMANTIC_CORRESPONDENCE_VALIDATED") || len(view.ReferenceGlobalDependencies) == 0 {
		t.Fatalf("offline replay: %+v %d %s", view, code, diag)
	}
	t.Log("provider-free metadata AND global retained replay passed with source unavailable and empty PATH")
	acquisition := filepath.Join(store, "inventory-provider-"+view.References.Acquisition.ID+".json")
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
	if _, code, diag = read(""); code != 0 {
		t.Fatalf("metadata incorrectly claimed global object dependency: %s", diag)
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
	for _, dir := range []string{store, destination, failedDir} {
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
