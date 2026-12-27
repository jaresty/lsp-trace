package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestReturnedSourcePolicyConfiguration(t *testing.T) {
	workspace := t.TempDir()
	config := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(config, []byte("[profiles.controlled]\ncommand = \"never-executed\"\nlanguage_ids = [\"go\"]\n[file_associations]\n\"*.special\" = \"go\"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	profile, err := resolveSharedProvider(workspace, profileFlags{Name: "controlled", ConfigPath: config}, "")
	if err != nil {
		t.Fatal(err)
	}
	settings, err := censusSourceConfig(censusCLIOptions{Workspace: workspace, Sources: []string{"."}, resolvedProfile: &profile})
	if err != nil {
		t.Fatal(err)
	}
	if settings.LanguagePolicy == nil {
		t.Fatal("effective referenced-source language policy dropped")
	}
	if id, eligible, err := settings.LanguagePolicy.Resolve("returned.special"); err != nil || id != "go" || !eligible {
		t.Fatal("explicit association lost")
	}
	if id, eligible, err := settings.LanguagePolicy.Resolve("unknown.extension"); err != nil || id != "" || eligible {
		t.Fatal("first configured language used as fallback")
	}
	if err := os.WriteFile(config, []byte("[profiles.controlled]\ncommand = \"never-executed\"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	profile, err = resolveSharedProvider(workspace, profileFlags{Name: "controlled", ConfigPath: config}, "")
	if err != nil {
		t.Fatal(err)
	}
	if profile.LanguagePolicy != nil {
		t.Fatal("omitted language policy changed legacy behavior")
	}
}
