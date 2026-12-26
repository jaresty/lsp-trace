package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// Explicit fixture production only. The sole provider is this test executable's
// hardwired TestInventorySourcePeer. Never discovers an installed language server.
func TestGenerateCurrentRetainedProviderFixture(t *testing.T) {
	if os.Getenv("LSP_GENERATE_RETAINED_PROVIDER_FIXTURE") != "1" {
		t.Skip("explicit fixture generation only")
	}
	generateRetainedProviderFixture(t, "testdata/inventory-provider-record.json", false)
}

func TestGenerateUnavailableRetainedProviderFixture(t *testing.T) {
	if os.Getenv("LSP_GENERATE_RETAINED_PROVIDER_FIXTURE") != "1" {
		t.Skip("explicit fixture generation only")
	}
	generateRetainedProviderFixture(t, "testdata/inventory-provider-unavailable-record.json", true)
}

func generateRetainedProviderFixture(t *testing.T, path string, unavailable bool) {
	t.Helper()
	configPath := inventorySourceFixtureConfig(t)
	raw, err := os.ReadFile(configPath)
	if err != nil {
		t.Fatal(err)
	}
	var config inventorySourceConfig
	if err := json.Unmarshal(raw, &config); err != nil {
		t.Fatal(err)
	}
	config.Filters.Excludes = []string{"excluded.go"}
	if unavailable {
		config.Env = append(config.Env, "INVENTORY_SOURCE_REFERENCE_UNAVAILABLE=1")
	}
	if err := os.WriteFile(filepath.Join(config.Workspace, "excluded.go"), []byte("package p\nfunc Excluded() {}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := config.validate(); err != nil {
		t.Fatal(err)
	}
	batch, err := inventorySourceAcquire(t.Context(), config)
	if err != nil {
		t.Fatal(err)
	}
	if batch.Source == nil || len(batch.Evidence) != 2 {
		t.Fatal("controlled source acquisition did not produce two assignments")
	}
	if err := batch.Source.Validate(); err != nil {
		t.Fatal(err)
	}
	raw, err = json.Marshal(batch.Source)
	if err != nil {
		t.Fatal(err)
	}
	// This is a new observation, not an edit/conversion of the old MixedCollection.
	if err := os.WriteFile(path, append(raw, '\n'), 0600); err != nil {
		t.Fatal(err)
	}
}
