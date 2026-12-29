package main

import (
	"bytes"
	"context"
	"lsp-trace/census"
	"lsp-trace/internal/acquisition/provider"
	"lsp-trace/structure"
	"os"
	"path/filepath"
	"strconv"
	"testing"
)

func TestNoEligibleInventoryPreservesCensusStructure(t *testing.T) {
	_, d, r := assignmentCLIBatch(t)
	for i := range r.Observations {
		for j := range r.Observations[i].ReturnedSources {
			x := &r.Observations[i].ReturnedSources[j]
			x.Outcome, x.Reason, x.Source = "UNAVAILABLE", "SOURCE_CHANGED", nil
		}
	}
	sources := r.Sources[:0]
	for _, s := range r.Sources {
		if s.Kind == "" {
			sources = append(sources, s)
		}
	}
	r.Sources = sources
	if err := r.Validate(); err != nil {
		t.Fatal(err)
	}
	fixtureConfig(t, "artifact_store = "+strconv.Quote(d.Artifacts.Path())+"\n")
	t.Setenv("PATH", "")
	deps := census.Dependencies{Artifacts: d.Artifacts, Objects: d.Objects}
	dir := t.TempDir()
	path := filepath.Join(dir, "census.json")
	m, err := census.Capture(context.Background(), path, deps, func(context.Context) (provider.Record, error) { return r, nil })
	if err != nil || m.Status != "ready" {
		t.Fatal("census invalidated by task eligibility", err)
	}
	before, _ := os.ReadFile(path)
	if _, err = structure.Derive(context.Background(), *m.Evidence, deps); err != nil {
		t.Fatal("no-target structure refused", err)
	}
	var out, stderr bytes.Buffer
	if code := runContext(context.Background(), []string{"inventory", "start", dir, filepath.Join(t.TempDir(), "inventory")}, &out, &stderr); code != 1 {
		t.Fatalf("no-eligible inventory should be explicitly not ready: %d %s %s", code, out.String(), stderr.String())
	}
	if !bytes.Contains(out.Bytes(), []byte("no eligible structural communities")) {
		t.Fatal("no-eligible qualification lost", out.String())
	}
	after, _ := os.ReadFile(path)
	if !bytes.Equal(before, after) {
		t.Fatal("failed inventory changed census")
	}
	if _, err = census.Read(context.Background(), path, deps); err != nil {
		t.Fatal("census no longer valid", err)
	}
}
