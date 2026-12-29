package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestCensusExplorationSelection(t *testing.T) {
	root := t.TempDir()
	repo := filepath.Join(root, "repo")
	seed := filepath.Join(repo, "cmd", "cli")
	if err := os.MkdirAll(seed, 0700); err != nil {
		t.Fatal(err)
	}
	fixtureConfig(t, "default_profile = \"test\"\n[profiles.test]\ncommand = \"must-not-execute-exploration-provider\"\n")
	for _, args := range [][]string{{"--explore-root", repo, seed, "destination"}, {seed, "destination", "--explore-root=" + repo}} {
		o, destination, err := parseCensusCLIOptions(args)
		if err != nil {
			t.Fatalf("explicit exploration syntax rejected: %v", err)
		}
		if destination != "destination" {
			t.Fatal("destination changed")
		}
		o, err = resolveCensusDirectoryOptions(o)
		if err != nil {
			t.Fatal(err)
		}
		c, err := censusSourceConfig(o)
		if err != nil {
			t.Fatal(err)
		}
		canonical, _ := filepath.EvalSymlinks(repo)
		if c.Workspace != canonical || !reflect.DeepEqual(c.Roots, []string{"cmd/cli"}) {
			t.Fatalf("seed/workspace conflated: %+v", c)
		}
		var fields map[string]json.RawMessage
		raw, _ := json.Marshal(c)
		_ = json.Unmarshal(raw, &fields)
		if string(fields["ExplorationRoots"]) != `["."]` {
			t.Fatal("explicit execution envelope missing from source config")
		}
	}
}

func TestCensusExplorationRejectsEscape(t *testing.T) {
	root := t.TempDir()
	repo, sibling := filepath.Join(root, "repo"), filepath.Join(root, "repo-other")
	for _, p := range []string{repo, sibling} {
		if err := os.Mkdir(p, 0700); err != nil {
			t.Fatal(err)
		}
	}
	o, _, err := parseCensusCLIOptions([]string{"--explore-root", repo, sibling, "destination"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = resolveCensusDirectoryOptions(o); err == nil {
		t.Fatal("sibling-prefix escape accepted")
	}
	for _, args := range [][]string{{"--explore-root=", repo, "destination"}, {"--explore-root"}} {
		if _, _, err := parseCensusCLIOptions(args); err == nil {
			t.Fatal("empty exploration flag accepted")
		}
	}
}
