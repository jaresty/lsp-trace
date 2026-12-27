package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func TestCensusDepthParsing(t *testing.T) {
	workspace := t.TempDir()
	for _, tt := range []struct {
		args     []string
		down, up int
	}{
		{[]string{workspace, "destination"}, 1, 0},
		{[]string{"--down-depth", "3", "--up-depth", "1", workspace, "destination"}, 3, 1},
		{[]string{workspace, "destination", "--down-depth=3", "--up-depth=1"}, 3, 1},
		{[]string{workspace, "--down-depth=0", "destination", "--up-depth", "0"}, 0, 0},
		{[]string{"-down-depth", "2", workspace, "--down-depth=3", "-up-depth=1", "destination"}, 3, 1},
		{[]string{"--", workspace, "destination"}, 1, 0},
	} {
		o, destination, err := parseCensusCLIOptions(tt.args)
		if err != nil || o.Workspace != workspace || destination != "destination" || o.DownDepth != tt.down || o.UpDepth != tt.up || len(o.Sources) != 1 || o.Sources[0] != "." {
			t.Errorf("parse %q: %+v %q %v", tt.args, o, destination, err)
			continue
		}
		// Configuration validation is offline: this command is never launched.
		o.resolvedProfile = &resolvedProfile{Command: "must-not-execute-depth-test-provider"}
		c, err := censusSourceConfig(o)
		if err != nil || c.DownDepth != tt.down || c.UpDepth != tt.up {
			t.Errorf("config %q: depths=%d/%d err=%v", tt.args, c.DownDepth, c.UpDepth, err)
		}
	}
	for _, args := range [][]string{
		nil, {workspace}, {workspace, "destination", "extra"},
		{"--down-depth"}, {"--up-depth"}, {"--down-depth=", workspace, "destination"},
		{"--down-depth", "--up-depth", "1", workspace, "destination"},
		{"--down-depth=-1", workspace, "destination"}, {"--up-depth=-1", workspace, "destination"},
		{"--down-depth=9999999999999999999999999", workspace, "destination"},
		{"--up-depth=9999999999999999999999999", workspace, "destination"},
		{"--down-depth=1.5", workspace, "destination"}, {"--up-depth=no", workspace, "destination"},
		{"--unknown", workspace, "destination"}, {workspace, "--unknown", "destination"},
		{"--down-depth=-1", "--down-depth=3", workspace, "destination"},
	} {
		if _, _, err := parseCensusCLIOptions(args); err == nil {
			t.Errorf("accepted invalid arguments %q", args)
		}
	}
	if o, destination, err := parseCensusCLIOptions([]string{"--", "-scope", "-destination"}); err != nil || o.Workspace != "-scope" || destination != "-destination" {
		t.Errorf("end-of-flags: %+v %q %v", o, destination, err)
	}
	for _, args := range [][]string{{"--help"}, {"census", "--help"}, {"census", "-h"}} {
		var out, diagnostic bytes.Buffer
		if code := run(args, &out, &diagnostic); code != 0 || diagnostic.Len() != 0 {
			t.Errorf("help %q: code=%d stderr=%q", args, code, diagnostic.String())
		}
		for _, want := range []string{"--down-depth", "--up-depth", "default 1", "default 0", "outgoing/callee", "incoming/caller", "not graph completeness"} {
			if !strings.Contains(out.String(), want) {
				t.Errorf("help %q missing %q", args, want)
			}
		}
	}
}

// A canceled context reaches configuration validation but cannot acquire a
// provider or open the artifact store. Invalid syntax must fail even earlier.
func TestCensusDepthRouting(t *testing.T) {
	root := t.TempDir()
	workspace, store, destination := filepath.Join(root, "source"), filepath.Join(root, "store"), filepath.Join(root, "inventory")
	if err := os.Mkdir(workspace, 0700); err != nil {
		t.Fatal(err)
	}
	fixtureConfig(t, "artifact_store = "+strconv.Quote(store)+"\ndefault_profile = \"test\"\n[profiles.test]\ncommand = \"must-not-execute-depth-test-provider\"\n")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	for _, args := range [][]string{
		{"census", workspace, destination},
		{"census", "--down-depth", "3", "--up-depth", "1", workspace, destination},
		{"census", workspace, destination, "--down-depth=3", "--up-depth=1"},
		{"census", workspace, "--down-depth", "0", destination, "--up-depth", "0"},
	} {
		var out, diagnostic bytes.Buffer
		code := runContext(ctx, args, &out, &diagnostic)
		if code != 1 || out.Len() != 0 || !strings.Contains(diagnostic.String(), "context canceled") {
			t.Errorf("routing %q: code=%d stdout=%q stderr=%q", args, code, out.String(), diagnostic.String())
		}
	}
	// A nonexistent scope and absent configuration make accidental filesystem
	// resolution distinguishable from the required syntax-first rejection.
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(root, "absent-config"))
	for _, flags := range [][]string{
		{"--down-depth", "-1"}, {"--up-depth=-1"},
		{"--down-depth", "999999999999999999999999999999999"},
		{"--up-depth", "no"}, {"--down-depth"},
		{"--up-depth="}, {"--unknown=1"}, {"--artifact-store=forbidden"},
		{"extra"},
	} {
		args := append([]string{"census", filepath.Join(root, "absent-source"), destination}, flags...)
		var out, diagnostic bytes.Buffer
		code := run(args, &out, &diagnostic)
		if code != 2 || out.Len() != 0 || !strings.Contains(diagnostic.String(), "usage:") {
			t.Errorf("syntax %q: code=%d stdout=%q stderr=%q", args, code, out.String(), diagnostic.String())
		}
	}
	for _, path := range []string{store, destination, filepath.Join(root, "absent-config")} {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Errorf("unexpected filesystem effect at %s: %v", path, err)
		}
	}
}
