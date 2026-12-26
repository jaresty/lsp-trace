package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func TestGlobalTraceSavedOffline(t *testing.T) {
	root := filepath.Join(t.TempDir(), "global-objects")
	if err := os.Mkdir(root, 0755); err != nil {
		t.Fatal(err)
	}
	exerciseGlobalTraceSaved(t, root)
}

// Uses only this test executable's inspected, exact-anchored fake protocol peer.
func exerciseGlobalTraceSaved(t *testing.T, root string) {
	t.Helper()
	workspace := t.TempDir()
	source := filepath.Join(workspace, "main.go")
	if err := os.WriteFile(source, []byte("package fixture\nfunc start() {} // controlled\n"), 0600); err != nil {
		t.Fatal(err)
	}
	log := filepath.Join(t.TempDir(), "methods.log")
	t.Setenv("LSP_GLOBAL_FAKE_ENABLE", "1")
	t.Setenv("LSP_GLOBAL_FAKE_SCENARIO", "slice-symbol")
	t.Setenv("LSP_GLOBAL_FAKE_LOG", log)
	profiles := "default_profile='controlled'\n[profiles.controlled]\ncommand=" + strconv.Quote(os.Args[0]) + "\nargs=['-test.run=^TestFakeLanguageServerProcess$']\nlanguage_ids=['go']\nenv=['LSP_TRACE_FAKE_SERVER=${LSP_GLOBAL_FAKE_ENABLE}','LSP_TRACE_FAKE_SCENARIO=${LSP_GLOBAL_FAKE_SCENARIO}','LSP_TRACE_FAKE_METHOD_LOG=${LSP_GLOBAL_FAKE_LOG}']\n"
	config := configureGlobalFixture(t, root, profiles)
	selector := filepath.Join(t.TempDir(), "saved.json")
	var out, stderr bytes.Buffer
	if code := runTrace([]string{"--workspace", workspace, "--at", "main.go:2:1", "--down-depth", "0", "--up-depth", "0", "--output", selector, "--request-timeout", "1s", "--timeout", "5s"}, &out, &stderr); code != 0 {
		t.Fatalf("configured fake trace: %d %s", code, stderr.String())
	}
	input, err := resolveSavedInput(selector)
	if err != nil {
		t.Fatal(err)
	}
	raw := append([]byte{}, input.artifact...)
	if !bytes.Contains(raw, []byte("INDEPENDENT_ROOTS_V1")) || !bytes.Contains(raw, []byte("REQUEST_SCOPE_V1")) {
		t.Fatal("trace completion/traversal changed")
	}
	methods, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(source); err != nil {
		t.Fatal(err)
	}
	// Remove selected provider and leave an unresolved, unused provider secret.
	if err := os.WriteFile(config, []byte("artifact_store="+strconv.Quote(root)+"\n[profiles.unused]\ncommand='unavailable-provider'\nenv=['TOKEN=${UNSET_GLOBAL_TRACE_TOKEN}']\n"), 0600); err != nil {
		t.Fatal(err)
	}
	saved, err := loadSavedResult(t.Context(), selector, "", nil)
	if err != nil || !bytes.Equal(saved.input.artifact, raw) {
		t.Fatal("offline identity changed or required provider", err)
	}
	out.Reset()
	stderr.Reset()
	if code := runInspect([]string{selector, "--json"}, &out, &stderr); code != 0 || out.Len() == 0 {
		t.Fatal("offline inspect", code, stderr.String())
	}
	out.Reset()
	stderr.Reset()
	if code := runRender([]string{selector, "--format", "tree"}, &out, &stderr); code != 0 || !strings.Contains(out.String(), "REQUEST_SCOPE_V1") {
		t.Fatal("offline render", code, stderr.String())
	}
	for _, command := range []string{"inspect", "render"} {
		out.Reset()
		stderr.Reset()
		args := []string{selector, "--artifact-store", root}
		code := 1
		if command == "inspect" {
			code = runInspect(args, &out, &stderr)
		} else {
			code = runRender(args, &out, &stderr)
		}
		if code == 0 || out.Len() != 0 {
			t.Fatal("old store selector accepted", command)
		}
	}
	if _, err := parseTrace([]string{"--workspace", workspace, "--at", "main.go:2:1", "--artifact-store", root}); err == nil {
		t.Fatal("old trace store selector accepted")
	}
	configureGlobalFixture(t, t.TempDir(), "")
	out.Reset()
	stderr.Reset()
	if runInspect([]string{selector, "--json"}, &out, &stderr) == 0 || out.Len() != 0 {
		t.Fatal("missing global evidence silently fell back")
	}
	configureGlobalFixture(t, root, "")
	restored, err := loadSavedResult(t.Context(), selector, "", nil)
	if err != nil || !bytes.Equal(restored.input.artifact, raw) {
		t.Fatal("restored evidence changed exact identity", err)
	}
	after, err := os.ReadFile(log)
	if err != nil || !bytes.Equal(methods, after) {
		t.Fatal("offline saved access contacted provider", err)
	}
	t.Log("ASSERT_GLOBAL_TRACE_SAVED_ORDINARY_ROOT_EXACT_REPLAY_OFFLINE: PASS")
}
