package main

import (
	"os"
	"slices"
	"testing"
	"time"

	ai "lsp-trace/internal/applicationinventory"
	"lsp-trace/sessionruntime"
)

// Descriptor construction only: the starter is never called.
func TestConfiguredCensusDescriptorCustody(t *testing.T) {
	path, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	r := &ai.OrdinaryProviderRoute{Name: "test", Executable: path, Args: []string{"fixture"}, IsolatedEnvironment: true}
	batch := ai.InventoryNativeBatchV1{Provider: r, Workspace: t.TempDir(), Members: []sessionruntime.PrivateDiscoveryMember{{LanguageID: "go"}}}
	c, err := censusProductionInventoryConstruction(batch, time.Now().Add(time.Minute), nil)
	if err != nil || c.Start.Process.Path != path || !slices.Equal(c.Start.Process.Args, r.Args) || !slices.Equal(c.Start.Process.Env, []string{"PATH=/usr/bin:/bin"}) {
		t.Fatal("isolated descriptor mismatch", err)
	}
	r.IsolatedEnvironment = false
	if _, err := censusProductionInventoryConstruction(batch, time.Now(), nil); err == nil {
		t.Fatal("legacy merged descriptor accepted")
	}
	r.IsolatedEnvironment = true
	r.Environment = []string{"EXAMPLE"}
	if _, err := censusProductionInventoryConstruction(batch, time.Now(), nil); err == nil {
		t.Fatal("reference accepted in replay")
	}
}
