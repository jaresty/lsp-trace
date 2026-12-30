package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"lsp-trace/census"
	"lsp-trace/internal/acquisition/provider"
	"lsp-trace/refactoring"
	"lsp-trace/structure"
)

func TestIndependentOwnersCLIWithoutProvider(t *testing.T) {
	testIndependentOwnersCLIWithoutProvider(t, false)
}

func TestExplorationConsumerHandoffs(t *testing.T) {
	testIndependentOwnersCLIWithoutProvider(t, true)
}

func testIndependentOwnersCLIWithoutProvider(t *testing.T, explore bool) {
	_, d, record := assignmentCLIBatch(t, func(s *provider.Scope) {
		if explore {
			s.ExplorationRoots = []string{"."}
			s.DownDepth = 2
			s.UpDepth = 2
		}
	})
	if explore {
		if len(record.Files) != 1 || len(record.Discovery.Targets) != 8 {
			t.Fatal("exploration widened inventory discovery targets")
		}
		found := false
		for _, ob := range record.Observations {
			if ob.Phase == "execution" && ob.Method == "callHierarchy/outgoingCalls" && ob.Error == "" && bytes.Contains(ob.Params, []byte("context.go")) {
				found = true
			}
		}
		if !found {
			t.Fatal("shared census did not query explored dependency")
		}
	}
	fixtureConfig(t, "artifact_store = "+strconv.Quote(d.Artifacts.Path())+"\n")
	cd := census.Dependencies{Artifacts: d.Artifacts, Objects: d.Objects}
	cdir := t.TempDir()
	path := filepath.Join(cdir, "census.json")
	m, err := census.Capture(context.Background(), path, cd, func(context.Context) (provider.Record, error) { return record, nil })
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(record.Scope.Workspace, "selected.go")); !os.IsNotExist(err) {
		t.Fatal("fixture selected source not removed")
	}
	originalPath := os.Getenv("PATH")
	t.Setenv("PATH", "")
	invoke := func(args ...string) []byte {
		t.Helper()
		var out, stderr bytes.Buffer
		if code := runContext(context.Background(), args, &out, &stderr); code != 0 {
			t.Fatalf("%v: code=%d %s", args, code, stderr.String())
		}
		return out.Bytes()
	}
	before, _ := os.ReadFile(path)
	censusRaw := invoke("census", "read", cdir)
	var readCensus struct{ Native *provider.ReferenceView }
	if json.Unmarshal(censusRaw, &readCensus) != nil || readCensus.Native == nil || len(readCensus.Native.Observations) == 0 {
		t.Fatal("explicit census diagnostics missing")
	}
	sdir := filepath.Join(t.TempDir(), "structure")
	invoke("structure", "derive", cdir, sdir)
	structureRaw := invoke("structure", "read", sdir)
	var readStructure struct{ Numerical json.RawMessage }
	if json.Unmarshal(structureRaw, &readStructure) != nil || len(readStructure.Numerical) == 0 {
		t.Fatal("explicit numerical detail missing")
	}
	for _, direction := range []string{"incoming", "outgoing"} {
		raw := invoke("refactor", cdir, "--direction", direction)
		var report refactoring.Report
		if json.Unmarshal(raw, &report) != nil || report.Census != *m.Evidence || report.Direction != direction || report.Scope != "ALL_ELIGIBLE_PAIRS" || report.Truncated {
			t.Fatal("invalid qualified report", string(raw))
		}
		raw = invoke("refactor", cdir, "--direction", direction, "--structure", sdir)
		if json.Unmarshal(raw, &report) != nil || report.Scope != "CROSS_COMMUNITY" {
			t.Fatal("structural comparison scope lost")
		}
	}
	for i := 0; i < 2; i++ {
		dir := filepath.Join(t.TempDir(), "inventory")
		args := []string{"inventory", "start", cdir, dir}
		if i == 0 {
			args = append(args, "--structure", sdir)
		}
		var out, stderr bytes.Buffer
		if runContext(context.Background(), args, &out, &stderr) == 0 {
			t.Fatal("legacy carrier admitted to capture inventory")
		}
		if _, err := os.Stat(dir); !os.IsNotExist(err) {
			t.Fatal("legacy refusal created inventory")
		}
	}
	after, _ := os.ReadFile(path)
	if !bytes.Equal(before, after) {
		t.Fatal("offline consumers mutated census")
	}
	if _, err := os.Stat(filepath.Join(cdir, "inventory.json")); !os.IsNotExist(err) {
		t.Fatal("census contains inventory")
	}
	if _, err := os.Stat(filepath.Join(cdir, "structure.json")); !os.IsNotExist(err) {
		t.Fatal("census contains structure")
	}
	// A second valid census is not interchangeable with the selected census.
	t.Setenv("PATH", originalPath)
	_, _, otherRecord := assignmentCLIBatch(t)
	t.Setenv("PATH", "")
	other, err := census.Capture(context.Background(), filepath.Join(t.TempDir(), "census.json"), cd, func(context.Context) (provider.Record, error) { return otherRecord, nil })
	if err != nil {
		t.Fatal(err)
	}
	otherStructure, err := structure.Derive(context.Background(), *other.Evidence, cd)
	if err != nil {
		t.Fatal(err)
	}
	otherDir := t.TempDir()
	if err = structure.Save(context.Background(), filepath.Join(otherDir, "structure.json"), otherStructure, cd); err != nil {
		t.Fatal(err)
	}
	dest := filepath.Join(t.TempDir(), "must-not-exist")
	var out, stderr bytes.Buffer
	if code := runContext(context.Background(), []string{"inventory", "start", cdir, dest, "--structure", otherDir}, &out, &stderr); code == 0 {
		t.Fatal("mismatched census/structure admitted")
	}
	if _, err := os.Stat(dest); !os.IsNotExist(err) {
		t.Fatal("mismatch created destination")
	}
}
func TestRetainedArgumentPreflight(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("PATH", "")
	for _, args := range [][]string{
		{"census", "read"}, {"census", "read", "--unknown"}, {"structure", "derive", "a"}, {"structure", "read", "a", "b"}, {"structure", "read", "--wrong"},
		{"inventory", "start", "a", "b", "--wrong", "x"}, {"inventory", "start", "--structure", "b"}, {"refactor", "a"}, {"refactor", "a", "--direction", "both"}, {"refactor", "a", "--direction", "incoming", "--direction", "outgoing"}, {"refactor", "a", "--structure", "b"},
	} {
		var out, stderr bytes.Buffer
		if code := runContext(context.Background(), args, &out, &stderr); code != 2 {
			t.Errorf("invalid arguments reached effects: %v code=%d %s", args, code, stderr.String())
		}
	}
}
