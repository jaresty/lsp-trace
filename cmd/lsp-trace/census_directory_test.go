package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCensusDirectorySurface(t *testing.T) {
	for _, args := range [][]string{
		{"--workspace", "/scope", "--server", "never-run", "--publication-root", "/store"},
		{"--workspace", "/scope", "--server", "never-run", "--publication-root", "/store", "--prepare-output", "/ref"},
		{"--workspace", "/scope", "--server", "never-run", "--publication-root", "/store", "--catalog", "--catalog-config", "/config"},
	} {
		if _, err := parseCensusCLIOptions(args); err == nil {
			t.Fatalf("ASSERT_P1_DIRECTORY_ONLY: FAIL accepted %v", args)
		}
	}
	for _, command := range []string{"source-start", "retained-start"} {
		var out, errout bytes.Buffer
		if code := runInventory(t.Context(), []string{command, "must-not-be-opened", "must-not-be-read"}, strings.NewReader(""), &out, &errout); code == 0 || !strings.Contains(errout.String(), "unsupported inventory command") || out.Len() != 0 {
			t.Fatalf("ASSERT_P1_DIRECTORY_ONLY: FAIL %s: %s", command, errout.String())
		}
	}
	file := filepath.Join(t.TempDir(), "state.json")
	if err := os.WriteFile(file, []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	var out, errout bytes.Buffer
	if runInventory(t.Context(), []string{"read", file, "unused"}, strings.NewReader(""), &out, &errout) == 0 || !strings.Contains(errout.String(), "directory") {
		t.Fatalf("ASSERT_P1_DIRECTORY_ONLY: FAIL file route: %s", errout.String())
	}
	if _, err := parseCensusCLIOptions([]string{"scope", "destination"}); err != nil {
		t.Fatal(err)
	}
	if _, err := parseCensusCLIOptions([]string{"--workspace", "scope", "--enumeration-preflight", "--machine"}); err != nil {
		t.Fatal("provider-free enumeration lost", err)
	}
	t.Log("ASSERT_P1_DIRECTORY_ONLY: PASS")
}

func TestCensusDirectorySharedConfig(t *testing.T) {
	user := t.TempDir()
	workspace := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", user)
	if err := os.Mkdir(filepath.Join(user, "lsp-trace"), 0755); err != nil {
		t.Fatal(err)
	}
	write := func(path, body string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(user, "lsp-trace", "config.toml"), "default_profile='user'\n[profiles.user]\ncommand='user-command'\nargs=['user']\n[profiles.work]\ncommand='inherited-command'\n")
	o, err := parseCensusCLIOptions([]string{workspace, filepath.Join(t.TempDir(), "destination")})
	if err != nil {
		t.Fatal(err)
	}
	check := func(o censusCLIOptions, command, arg string) {
		t.Helper()
		got, err := resolveCensusDirectoryOptions(o)
		if err != nil || got.resolvedProfile == nil || got.resolvedProfile.Command != command {
			t.Fatalf("ASSERT_P2_SHARED_CONFIG: FAIL command=%s err=%v", command, err)
		}
		if arg != "" && (len(got.resolvedProfile.Args) != 1 || got.resolvedProfile.Args[0] != arg) {
			t.Fatal("ASSERT_P2_SHARED_CONFIG: FAIL field merge")
		}
	}
	check(o, "user-command", "user")
	write(filepath.Join(workspace, ".lsp-trace.toml"), "default_profile='work'\n[profiles.work]\nargs=['workspace']\n[profiles.user]\nargs=['override']\n")
	check(o, "inherited-command", "workspace")
	named := o
	named.Profile = "user"
	check(named, "user-command", "override")
	explicit := o
	explicit.Server = "explicit-command"
	check(explicit, "explicit-command", "")
	file := filepath.Join(t.TempDir(), "selected.toml")
	write(file, "default_profile='only'\n[profiles.only]\ncommand='selected-command'\n")
	selected := o
	selected.ConfigPath = file
	check(selected, "selected-command", "")
	t.Setenv("LSP_CENSUS_FIXTURE_TOKEN", "fixture-value")
	write(file, "default_profile='only'\n[profiles.only]\ncommand='selected-command'\nenv=['TOKEN=${LSP_CENSUS_FIXTURE_TOKEN}']\n")
	withEnv, err := resolveCensusDirectoryOptions(selected)
	if err != nil || len(withEnv.resolvedProfile.Environment) != 1 || withEnv.resolvedProfile.Environment[0] != "TOKEN=fixture-value" {
		t.Fatal("ASSERT_P2_SHARED_CONFIG: FAIL environment reference")
	}
	write(filepath.Join(user, "lsp-trace", "config.toml"), "unknown_key='ignored-by-explicit-config'")
	write(filepath.Join(workspace, ".lsp-trace.toml"), "unknown_key='ignored-by-explicit-config'")
	check(selected, "selected-command", "")
	for _, bad := range []string{"unknown_key='x'", "default_profile='absent'", "[profiles.only]\ncommand='no-default'", "default_profile='only'\n[profiles.only]\ncommand='fixed'\nenv=['TOKEN=literal-secret']"} {
		write(file, bad)
		var stdout, stderr bytes.Buffer
		if runCensusWithDependencies([]string{workspace, o.InventoryDirectory, "--config", file}, &stdout, &stderr, censusRunnerDependencies{}) == 0 || stdout.Len() != 0 {
			t.Fatal("ASSERT_P2_SHARED_CONFIG: FAIL invalid input succeeded")
		}
		if _, err := os.Lstat(o.InventoryDirectory); !os.IsNotExist(err) {
			t.Fatal("ASSERT_P2_SHARED_CONFIG: FAIL invalid config created destination")
		}
	}
	t.Log("ASSERT_P2_SHARED_CONFIG: PASS")
}

func TestCensusDirectoryFailureStates(t *testing.T) {
	configureGlobalFixture(t, t.TempDir(), "")
	for _, canceled := range []bool{false, true} {
		destination := filepath.Join(t.TempDir(), "inventory")
		ctx, cancel := context.WithCancel(t.Context())
		config := inventorySourceConfig{Workspace: t.TempDir(), Roots: []string{"."}, Command: filepath.Join(t.TempDir(), "missing-provider")}
		if canceled {
			cancel()
		}
		var out, stderr bytes.Buffer
		code := runCensusDirectory(ctx, destination, config, &out, &stderr)
		cancel()
		if code == 0 || out.Len() != 0 || strings.Contains(stderr.String(), "RECOVERABLE") {
			t.Fatal("ASSERT_P4_NO_RETRY: FAIL", stderr.String())
		}
		if canceled {
			if _, err := os.Stat(destination); !os.IsNotExist(err) {
				t.Fatal("canceled invocation created directory")
			}
			continue
		}
		if !strings.Contains(stderr.String(), "NOT_READY") {
			t.Fatal(stderr.String())
		}
		if _, err := os.Stat(filepath.Join(destination, "inventory.json")); err != nil {
			t.Fatal("common terminal state missing", err)
		}
		if _, err := os.Stat(destination); err != nil {
			t.Fatal("failed destination was removed")
		}
		for _, name := range []string{"preparation.json", "inventory.json.inventory-writer"} {
			if _, err := os.Lstat(filepath.Join(destination, name)); !os.IsNotExist(err) {
				t.Fatal("incomplete preparation created state or leaked guard", name)
			}
		}
	}
	t.Log("ASSERT_P4_NO_RETRY: PASS")
}

func TestCensusRecoveryRequiresAdmission(t *testing.T) {
	configureGlobalFixture(t, t.TempDir(), "")
	for _, reference := range []string{"not JSON", `{"ID":"` + strings.Repeat("1", 64) + `","Bytes":1}`} {
		destination := filepath.Join(t.TempDir(), "inventory")
		var out, stderr bytes.Buffer
		if err := os.Mkdir(destination, 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(destination, "preparation.json"), []byte(reference), 0600); err != nil {
			t.Fatal(err)
		}
		code := runInventory(t.Context(), []string{"preparation-start", destination}, nil, &out, &stderr)
		if code == 0 || out.Len() != 0 || !strings.Contains(stderr.String(), "unsupported inventory command") {
			t.Fatal("existence-only recovery label", stderr.String())
		}
		if raw, err := os.ReadFile(filepath.Join(destination, "preparation.json")); err != nil || string(raw) != reference {
			t.Fatal("failed preparation was changed", err)
		}
	}
	t.Log("ASSERT_RETIRED_NATIVE_START_REFUSED: PASS")
}

func TestCensusDirectoryExclusiveAdmission(t *testing.T) {
	root := t.TempDir()
	configureGlobalFixture(t, t.TempDir(), "")
	destination := filepath.Join(root, "inventory")
	if err := os.Mkdir(destination, 0755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"inventory.json", "preparation.json", "inventory.json.inventory-writer"} {
		if err := os.WriteFile(filepath.Join(destination, name), []byte("caller-owned"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	calls := 0
	var out, stderr bytes.Buffer
	config := inventorySourceConfig{Workspace: t.TempDir(), Roots: []string{"."}, Command: "never-executed"}
	if runCensusDirectory(t.Context(), destination, config, &out, &stderr) == 0 || calls != 0 || out.Len() != 0 {
		t.Fatal("ASSERT_P3_EXCLUSIVE_LAYOUT: FAIL existing destination reached preparation")
	}
	workspace := t.TempDir()
	if err := os.WriteFile(filepath.Join(workspace, ".lsp-trace.toml"), []byte("default_profile='fixed'\n[profiles.fixed]\ncommand='never-executed'\n"), 0600); err != nil {
		t.Fatal(err)
	}
	deps := censusRunnerDependencies{lookPath: func(string) (string, error) { calls++; return "", errors.New("unexpected lookup") }}
	if runCensusWithDependencies([]string{workspace, destination}, &out, &stderr, deps) == 0 || calls != 0 || out.Len() != 0 {
		t.Fatal("ASSERT_P3_EXCLUSIVE_LAYOUT: FAIL public collision reached preparation")
	}
	for _, name := range []string{"inventory.json", "preparation.json", "inventory.json.inventory-writer"} {
		raw, err := os.ReadFile(filepath.Join(destination, name))
		if err != nil || string(raw) != "caller-owned" {
			t.Fatal("ASSERT_P3_EXCLUSIVE_LAYOUT: FAIL caller state changed")
		}
	}
	canceled, cancel := context.WithCancel(t.Context())
	cancel()
	fresh := filepath.Join(root, "canceled")
	if runCensusDirectory(canceled, fresh, config, &out, &stderr) == 0 || calls != 0 {
		t.Fatal("ASSERT_P3_EXCLUSIVE_LAYOUT: FAIL canceled callback")
	}
	if _, err := os.Lstat(fresh); !os.IsNotExist(err) {
		t.Fatal("ASSERT_P3_EXCLUSIVE_LAYOUT: FAIL canceled creation")
	}
	// Existing non-directory destination is never used as storage.
	plain := filepath.Join(root, "plain")
	if err := os.WriteFile(plain, []byte("caller"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := createInventoryDirectory(plain); err == nil {
		t.Fatal("ASSERT_P3_EXCLUSIVE_LAYOUT: FAIL file admitted")
	}
	layout, err := createInventoryDirectory(filepath.Join(root, "fresh"))
	if err != nil {
		t.Fatal(err)
	}
	alias := filepath.Join(root, "alias")
	if err := os.Symlink(layout.Directory, alias); err != nil {
		t.Fatal(err)
	}
	resolved, err := resolveInventoryDirectory(alias)
	if err != nil || resolved.Snapshot != layout.Snapshot {
		t.Fatal("existing alias admission not preserved", err)
	}
	_, release, err := inventoryAdmit(layout.Snapshot)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := inventoryAdmit(resolved.Snapshot); !errors.Is(err, errInventoryBusy) {
		t.Fatal("alias bypassed existing guard", err)
	}
	if err := release(); err != nil {
		t.Fatal(err)
	}
	if members, err := os.ReadDir(layout.Directory); err != nil || len(members) != 0 {
		t.Fatal("layout created a per-inventory store", err)
	}
	t.Log("ASSERT_P3_EXCLUSIVE_LAYOUT: PASS")
}
