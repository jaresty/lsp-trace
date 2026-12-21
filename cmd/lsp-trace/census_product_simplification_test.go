//go:build darwin || linux

package main

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func TestCensusStructuredDefaultDiagnostics(t *testing.T) {
	legacy, err := parseCensusCLIOptions([]string{"census", "--workspace", "work", "--server", "fake", "--publication-root", "/private"})
	if err != nil || legacy.Machine || legacy.FolderInvocation {
		t.Fatalf("legacy machine behavior changed: %+v %v", legacy, err)
	}
	for _, args := range [][]string{{"--unknown"}, {"/does/not/exist"}, {"durable", "task"}} {
		var out, diagnostic bytes.Buffer
		if runCensus(args, &out, &diagnostic) == 0 || !json.Valid(diagnostic.Bytes()) {
			t.Fatalf("structured default diagnostic: %q %s", args, diagnostic.String())
		}
	}
	var out, diagnostic bytes.Buffer
	runCensus([]string{"--help"}, &out, &diagnostic)
	if strings.Contains(out.String(), "--durable-describe") {
		t.Fatal("legacy describe advertised")
	}
}
