package main

import (
	ai "lsp-trace/internal/applicationinventory"
	"lsp-trace/internal/managedprocess"
	"lsp-trace/internal/scopejob"
	"lsp-trace/sessionruntime"
	"testing"
	"time"
)

func TestConfiguredFolderProviderBinding(t *testing.T) {
	route := &ai.OrdinaryProviderRoute{Name: "ts", Executable: "/configured/ts", IsolatedEnvironment: true}
	policy, err := scopejob.FreezeSelection([]string{"typescript"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	build := bindFolderProvider(func(b ai.InventoryNativeBatchV1, _ time.Time, _ *managedprocess.OrdinaryLinuxPreparationV1) (sessionruntime.PrivateDiscoveryConstruction, error) {
		calls++
		if b.Provider != route || b.FolderProviderLanguage != "typescript" || b.Members[0].Path != "README" || b.Members[0].LanguageID != "" {
			t.Fatal("provider changed")
		}
		return sessionruntime.PrivateDiscoveryConstruction{}, nil
	}, route, policy)
	batch := ai.InventoryNativeBatchV1{FirstFolder: true, Members: []sessionruntime.PrivateDiscoveryMember{{Path: "README"}, {Path: "code.ts", LanguageID: "typescript"}}}
	if _, err := build(batch, time.Time{}, nil); err != nil || calls != 1 {
		t.Fatal(err, calls)
	}
	batch.Members[1].LanguageID = ""
	if _, err := build(batch, time.Time{}, nil); err == nil || calls != 1 {
		t.Fatal("missing source language reached construction")
	}
	batch.Members[1].LanguageID = "go"
	if _, err := build(batch, time.Time{}, nil); err == nil || calls != 1 {
		t.Fatal("mismatched member reached construction", err, calls)
	}
}
