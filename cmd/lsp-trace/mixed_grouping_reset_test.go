package main

import (
	"bytes"
	"encoding/json"
	pp "lsp-trace/internal/programcpresentation"
	"os"
	"path/filepath"
	"testing"
)

func TestProgramCLeidenMixedDelivery(t *testing.T) {
	raw, err := os.ReadFile("../../internal/groupingv5/testdata/mixed-v5.json")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "mixed.json")
	if err = os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	run := func(format, input, output string) []byte {
		t.Helper()
		var out, stderr bytes.Buffer
		args := []string{"--seed", "19", "--pagerank-top-k", "2", "--hub-top-k", "2", "--format", format}
		if output != "" {
			args = append(args, "--output", output)
		}
		args = append(args, input)
		if code := runProgramCLeiden(args, bytes.NewReader(raw), &out, &stderr); code != 0 {
			t.Fatalf("mixed delivery %s: %d %s", format, code, stderr.String())
		}
		return out.Bytes()
	}
	jsonPath := run("json", path, "")
	if !bytes.Equal(jsonPath, run("json", "-", "")) {
		t.Fatal("mixed stdin/path differ")
	}
	if err := pp.ValidateJSON(jsonPath); err != nil {
		t.Fatal(err)
	}
	var a pp.MixedArtifact
	if err := json.Unmarshal(jsonPath, &a); err != nil {
		t.Fatal(err)
	}
	if a.SchemaVersion != pp.MixedVersion || a.Result.Parameters.Seed != 19 || !bytes.Equal(a.Result.Evidence, raw) || a.Result.Authority != 0 || a.Result.Accepted {
		t.Fatal("mixed CLI changed evidence, parameters or ceiling")
	}
	text := run("text", path, "")
	if !bytes.Equal(text, run("text", "-", "")) || !bytes.Contains(text, []byte("REFERENCES_SYMBOL")) || bytes.Contains(text, []byte("CROSS-COMMUNITY CALLS")) {
		t.Fatal("mixed text lost typed relations")
	}
	selector := filepath.Join(t.TempDir(), "presentation.selector.json")
	run("json", path, selector)
	published, err := readSelectedArtifact(selector)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(bytes.TrimSpace(jsonPath), bytes.TrimSpace(published)) {
		t.Fatal("published mixed presentation differs")
	}
	if err := pp.ValidateJSON(published); err != nil {
		t.Fatal(err)
	}
}
