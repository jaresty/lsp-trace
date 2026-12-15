//go:build darwin || linux

package main

import (
	"context"
	"lsp-trace/internal/scopejob"
	"os"
	"path/filepath"
	"testing"
)

func TestFolderWorkspacePreservesTypeScriptSubtree(t *testing.T) {
	root := t.TempDir()
	folder := filepath.Join(root, "packages", "chosen")
	cfg := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", cfg)
	for _, d := range []string{folder, filepath.Join(root, "sibling"), filepath.Join(cfg, "lsp-trace")} {
		if e := os.MkdirAll(d, 0700); e != nil {
			t.Fatal(e)
		}
	}
	for f, v := range map[string]string{filepath.Join(root, ".lsp-trace.toml"): "", filepath.Join(folder, "inside.ts"): "export const inside=1", filepath.Join(root, "sibling", "outside.ts"): "export const outside=1", filepath.Join(cfg, "lsp-trace", "config.toml"): "[profiles.ts]\ncommand=\"/usr/bin/false\"\nlanguage_ids=[\"typescript\"]\n"} {
		if e := os.WriteFile(f, []byte(v), 0600); e != nil {
			t.Fatal(e)
		}
	}
	workspace, scope, e := censusFolderWorkspace(folder)
	if e != nil || workspace != root || scope != "packages/chosen" {
		t.Fatal(workspace, scope, e)
	}
	routes, sel, e := censusTrustedSelection(workspace)
	if e != nil || len(routes) != 1 || sel == nil {
		t.Fatal(routes, e)
	}
	c, e := scopejob.Canonical(scopejob.Config{Workspace: workspace, Roots: []string{scope}, Profile: "automatic", Language: sel.DefaultLanguage, Selection: sel, Budget: scopejob.DefaultBudget()})
	if e != nil {
		t.Fatal(e)
	}
	en, e := scopejob.OpenEnumeration(c)
	if e != nil {
		t.Fatal(e)
	}
	defer en.Close()
	batch := en.Batch(context.Background(), scopejob.BatchSteps)
	if !batch.Done || batch.Reason != "" {
		t.Fatal(batch)
	}
	found := 0
	for _, r := range batch.Records {
		if r.LanguageID == "typescript" {
			if r.Path != "packages/chosen/inside.ts" {
				t.Fatal(r)
			}
			found++
		}
	}
	if found != 1 {
		t.Fatal(batch.Records)
	}
}
