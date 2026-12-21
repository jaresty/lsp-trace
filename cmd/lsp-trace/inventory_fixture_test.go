package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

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

// Native carriers remain comparison specimens, not a second startup interface.
func inventoryNativeFixture(t *testing.T, path string) inv.View {
	t.Helper()
	raw, err := os.ReadFile("testdata/inventory-grouped-native.json")
	if err != nil {
		t.Fatal(err)
	}
	scope, batch, err := inventoryNativeAcquire(t.Context(), raw)
	if err != nil {
		t.Fatal(err)
	}
	o, err := inv.New(path, func(context.Context, inv.Scope) (inv.Batch, error) { return batch, nil })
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
