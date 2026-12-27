package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func fixtureConfig(t *testing.T, body string) string {
	t.Helper()
	base := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", base)
	dir := filepath.Join(base, "lsp-trace")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "config.toml")
	if err := os.WriteFile(path, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestSharedConfigurationWithoutProviderOnRead(t *testing.T) {
	workspace, store := t.TempDir(), t.TempDir()
	config := fixtureConfig(t, "artifact_store = "+strconv.Quote(store)+"\n")
	got, err := configuredArtifactStore(workspace)
	if err != nil || got != store {
		t.Fatalf("store = %q, %v", got, err)
	}
	if _, err = resolveSharedProvider(workspace, profileFlags{}, ""); err == nil {
		t.Fatal("missing provider admitted")
	}
	body := "artifact_store = " + strconv.Quote(store) + "\ndefault_profile = \"go\"\n[profiles.go]\ncommand = \"configured-gopls\"\n"
	if err = os.WriteFile(config, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	profile, err := resolveSharedProvider(workspace, profileFlags{}, "")
	if err != nil || profile.Command != "configured-gopls" {
		t.Fatalf("%+v %v", profile, err)
	}
	// Explicit provider configuration cannot replace global store authority.
	explicit := filepath.Join(t.TempDir(), "provider.toml")
	if err = os.WriteFile(explicit, []byte("artifact_store = "+strconv.Quote(store)), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = resolveSharedProvider(workspace, profileFlags{ConfigPath: explicit}, ""); err == nil {
		t.Fatal("provider config selected store")
	}
	if err = os.WriteFile(filepath.Join(workspace, ".lsp-trace.toml"), []byte("artifact_store = "+strconv.Quote(store)), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = configuredArtifactStore(workspace); err == nil {
		t.Fatal("workspace store admitted")
	}
}

func TestUnsupportedCLIHasNoEffects(t *testing.T) {
	root := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(root, "absent"))
	for _, args := range [][]string{
		{"census", filepath.Join(root, "absent-source"), filepath.Join(root, "inventory"), "--artifact-store=forbidden"},
		{"inventory", "submit", filepath.Join(root, "inventory")},
	} {
		var out, errOut bytes.Buffer
		if code := run(args, &out, &errOut); code != 2 || out.Len() != 0 || !strings.Contains(errOut.String(), "usage:") {
			t.Fatalf("code=%d stdout=%q stderr=%q", code, out.String(), errOut.String())
		}
	}
	entries, err := os.ReadDir(root)
	if err != nil || len(entries) != 0 {
		t.Fatalf("unexpected effects: %v %v", entries, err)
	}
}
