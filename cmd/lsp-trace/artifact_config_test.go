package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func configureGlobalFixture(t *testing.T, store, profiles string) string {
	t.Helper()
	user := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", user)
	if err := os.Mkdir(filepath.Join(user, "lsp-trace"), 0755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(user, "lsp-trace", "config.toml")
	if err := os.WriteFile(path, []byte("artifact_store="+strconv.Quote(store)+"\n"+profiles), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestGlobalStoreConfiguration(t *testing.T) {
	store, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	global := configureGlobalFixture(t, store, "default_profile='fixed'\n[profiles.fixed]\ncommand='never-executed'\nargs=['user']\nlanguage_ids=['go']\n")
	workspace := t.TempDir()
	args := []string{"--workspace", workspace, "--at", "a.go:1:1"}
	c, err := parseTrace(args)
	if err != nil || c.artifactStore != store || c.command != "never-executed" || len(c.args) != 1 {
		t.Fatal("ASSERT_GLOBAL_PROFILE_TRACE", c, err)
	}
	cwd, _ := os.Getwd()
	minimal, err := parseTrace([]string{"--at", "a.go:1:1"})
	if err != nil || minimal.workspace != cwd {
		t.Fatal("ASSERT_TRACE_CWD_NOT_REPO", err)
	}
	if err := os.WriteFile(filepath.Join(workspace, ".lsp-trace.toml"), []byte("[profiles.fixed]\nargs=['workspace']\n"), 0600); err != nil {
		t.Fatal(err)
	}
	c, err = parseTrace(args)
	if err != nil || c.args[0] != "workspace" || c.artifactStore != store {
		t.Fatal("workspace profile precedence", err)
	}
	explicit := filepath.Join(t.TempDir(), "providers.toml")
	if err := os.WriteFile(explicit, []byte("default_profile='other'\n[profiles.other]\ncommand='other-command'\n"), 0600); err != nil {
		t.Fatal(err)
	}
	c, err = parseTrace(append(args, "--config", explicit))
	if err != nil || c.command != "other-command" || c.artifactStore != store {
		t.Fatal("explicit provider config changed store", err)
	}
	if err := os.WriteFile(explicit, []byte("artifact_store="+strconv.Quote(store)+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := parseTrace(append(args, "--config", explicit)); err == nil {
		t.Fatal("explicit config selected store")
	}
	if err := os.WriteFile(filepath.Join(workspace, ".lsp-trace.toml"), []byte("artifact_store="+strconv.Quote(store)+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := configuredArtifactStore(workspace); err == nil || !strings.Contains(err.Error(), "workspace artifact_store") {
		t.Fatal("workspace store not rejected", err)
	}
	if err := os.Remove(filepath.Join(workspace, ".lsp-trace.toml")); err != nil {
		t.Fatal(err)
	}
	// Offline store selection requires no default profile or provider secrets.
	if err := os.WriteFile(global, []byte("artifact_store="+strconv.Quote(store)+"\n[profiles.unused]\nenv=['UNSET_REQUIRED_VALUE']\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if got, err := configuredArtifactStore(workspace); err != nil || got != store {
		t.Fatal("offline provider dependency", err)
	}
	t.Log("ASSERT_GLOBAL_ONLY_CONFIG_AND_TRACE_DEFAULTS: PASS")
}

func TestGlobalStoreBeforeEffects(t *testing.T) {
	workspace := t.TempDir()
	destination := filepath.Join(t.TempDir(), "inventory")
	config := configureGlobalFixture(t, filepath.Join(t.TempDir(), "missing"), "default_profile='fixed'\n[profiles.fixed]\ncommand='never-executed'\n")
	for _, body := range []string{"", "artifact_store='relative'\n", "artifact_store=" + strconv.Quote(filepath.Join(t.TempDir(), "missing")) + "\ndefault_profile='fixed'\n[profiles.fixed]\ncommand='never-executed'\n"} {
		if err := os.WriteFile(config, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
		var out, stderr bytes.Buffer
		lookups := 0
		deps := censusRunnerDependencies{lookPath: func(string) (string, error) { lookups++; return "", errors.New("unexpected lookup") }}
		if runCensusWithDependencies([]string{workspace, destination, "--server", "never-executed"}, &out, &stderr, deps) == 0 || out.Len() != 0 || lookups != 0 {
			t.Fatal("missing store succeeded")
		}
		if _, err := os.Stat(destination); !os.IsNotExist(err) {
			t.Fatal("destination effect before global admission")
		}
	}
	t.Log("ASSERT_GLOBAL_STORE_ZERO_EFFECT: PASS")
}
