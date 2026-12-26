package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"lsp-trace/internal/sourceobject"
	inv "lsp-trace/inventory"
)

// Writer tests start through the real source route and a controlled pipe peer,
// rather than retaining a public legacy carrier command just for fixtures.
func inventorySourceFixtureConfig(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	workspace := filepath.Join(dir, "workspace")
	if err := os.Mkdir(workspace, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(workspace, "main.go"), []byte("package p\nfunc A() { B() }\nfunc B() {}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	config := inventorySourceConfig{Workspace: workspace, Roots: []string{"."}, DownDepth: 1, UpDepth: 1, Command: exe, Args: []string{"-test.run=^TestInventorySourcePeer$"}, Env: []string{"INVENTORY_SOURCE_PEER=1"}}
	raw, err := json.Marshal(config)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "source.json")
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

// Canonical CLI fixtures acquire through census, then continue by directory.
func inventoryCanonicalFixture(t *testing.T) (string, inv.View) {
	t.Helper()
	workspace := t.TempDir()
	if err := os.WriteFile(filepath.Join(workspace, "main.go"), []byte("package p\nfunc A() { B() }\nfunc B() {}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	store := t.TempDir()
	configureSourceCensusPeer(t, store)
	directory := filepath.Join(t.TempDir(), "inventory")
	var out, diagnostic bytes.Buffer
	if runCensusWithDependencies([]string{workspace, directory, "--down-depth", "1", "--up-depth", "1"}, &out, &diagnostic, censusRunnerDependencies{}) != 0 {
		t.Fatal(diagnostic.String())
	}
	var v inv.View
	if err := json.Unmarshal(out.Bytes(), &v); err != nil {
		t.Fatal(err)
	}
	// Continuation must need neither the provider nor its source workspace.
	if err := os.RemoveAll(workspace); err != nil {
		t.Fatal(err)
	}
	configureGlobalFixture(t, store, "")
	return directory, v
}

func inventoryCanonicalOwner(t *testing.T, directory string) *inv.Owner {
	t.Helper()
	root, err := openConfiguredArtifactStore("")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := root.Close(); err != nil {
			t.Error(err)
		}
	})
	objects, err := sourceobject.NewUnbounded(root)
	if err != nil {
		t.Fatal(err)
	}
	o, err := inv.ReopenReferenceContext(t.Context(), filepath.Join(directory, "inventory.json"), inv.ReferenceDependencies{Artifacts: root, Objects: objects})
	if err != nil {
		t.Fatal(err)
	}
	return o
}

// Library-only retained fixtures exercise the existing provider-record owner;
// they do not expose or emulate a public retained-start command.
func inventoryDigest(raw []byte) string { return fmt.Sprintf("sha256:%x", sha256.Sum256(raw)) }
func inventoryNativeFixture(t *testing.T, path string) inv.View {
	t.Helper()
	raw, err := os.ReadFile("testdata/inventory-provider-record.json")
	if err != nil {
		t.Fatal(err)
	}
	scope, batch, err := inv.RetainedBatch(t.Context(), raw)
	if err != nil {
		t.Fatal(err)
	}
	o, err := inv.NewRetained(path, func(context.Context, inv.Scope) (inv.Batch, error) { return batch, nil })
	if err != nil {
		t.Fatal(err)
	}
	run, err := o.Start(t.Context(), scope)
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.After(5 * time.Second)
	ticker := time.NewTicker(time.Millisecond)
	defer ticker.Stop()
	for {
		v, err := o.Read(run, inv.Selection{})
		if err != nil {
			t.Fatal(err)
		}
		if v.Status != "acquiring" {
			if v.Status == "failed" || v.Status == "canceled" {
				t.Fatal(v.Failure)
			}
			return v
		}
		select {
		case <-deadline:
			t.Fatal("fixture acquisition did not finish")
		case <-ticker.C:
		}
	}
}
