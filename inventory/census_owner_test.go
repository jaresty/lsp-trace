package inventory

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"lsp-trace/census"
	"lsp-trace/internal/acquisition/provider"
	"lsp-trace/refactoring"
	"lsp-trace/structure"
)

func TestCensusIndependentCapture(t *testing.T) {
	_, d, r := sourceBatch(t)
	deps := census.Dependencies{Artifacts: d.Artifacts, Objects: d.Objects}
	path := filepath.Join(t.TempDir(), "census.json")
	m, err := census.Capture(context.Background(), path, deps, func(context.Context) (provider.Record, error) {
		raw, e := os.ReadFile(path)
		if e != nil {
			t.Fatal(e)
		}
		var acquiring census.Manifest
		if json.Unmarshal(raw, &acquiring) != nil || acquiring.Status != "acquiring" {
			t.Fatal("acquiring not persisted before callback")
		}
		return r, nil
	})
	if err != nil || m.Status != "ready" {
		t.Fatal("capture failed", err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]any
	_ = json.Unmarshal(raw, &fields)
	for _, key := range []string{"Batch", "Partition", "Tasks", "Assignments", "Format"} {
		if _, ok := fields[key]; ok {
			t.Fatalf("capture contains %s", key)
		}
	}
	if err = os.RemoveAll(r.Scope.Workspace); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", "")
	if _, err = census.Read(context.Background(), path, deps); err != nil {
		t.Fatal("offline capture read", err)
	}
	s, err := structure.Derive(context.Background(), *m.Evidence, deps)
	if err != nil {
		t.Fatal("offline structure derive", err)
	}
	if _, err = structure.Open(context.Background(), s, deps); err != nil {
		t.Fatal("structure reopen", err)
	}
	before, _ := os.ReadFile(path)
	canceled, stop := context.WithCancel(context.Background())
	stop()
	if _, err := structure.Derive(canceled, *m.Evidence, deps); !errors.Is(err, context.Canceled) {
		t.Fatal("canceled derivation did not refuse", err)
	}
	s.Census.Bytes++
	if _, err = structure.Open(context.Background(), s, deps); err == nil {
		t.Fatal("structure accepted altered census length")
	}
	after, _ := os.ReadFile(path)
	if string(before) != string(after) {
		t.Fatal("structure mutated census")
	}

	if _, err = census.Capture(context.Background(), path, deps, func(context.Context) (provider.Record, error) { t.Fatal("retried capture"); return r, nil }); !errors.Is(err, os.ErrExist) {
		t.Fatal("overwrite admitted", err)
	}
}
func TestCensusCleanupFailureAndCancellation(t *testing.T) {
	goodDeps, goodRef, _, _ := projectionFixture(t, projectionOptions{pairedRoots: true})
	good, err := refactoring.Analyze(context.Background(), goodRef, "outgoing", nil, goodDeps)
	if err != nil || good.CensusStatus != "completed" || len(good.Pairs) == 0 {
		t.Fatal("modern positive control", good, err)
	}
	_, d, r := sourceBatch(t)
	deps := census.Dependencies{Artifacts: d.Artifacts, Objects: d.Objects}
	for _, cancelWork := range []bool{false, true} {
		ctx, cancel := context.WithCancel(context.Background())
		path := filepath.Join(t.TempDir(), "census.json")
		m, err := census.Capture(ctx, path, deps, func(context.Context) (provider.Record, error) {
			if cancelWork {
				cancel()
			}
			return r, errors.New("transport cleanup failed")
		})
		cancel()
		want := "failed"
		if cancelWork {
			want = "canceled"
		}
		if err == nil || m.Status != want || m.Evidence == nil {
			t.Fatalf("terminal %s lost diagnostics: %+v %v", want, m, err)
		}
		got, err := census.Read(context.Background(), path, deps)
		if err != nil || got.Status != want {
			t.Fatal("terminal reopen", got, err)
		}
		t.Run(want+"-structure", func(t *testing.T) {
			if _, err := structure.Derive(context.Background(), *m.Evidence, deps); err == nil {
				t.Error("failed terminal reference admitted by structure")
			}
		})
		t.Run(want+"-inventory", func(t *testing.T) {
			if _, _, err := StartRetained(context.Background(), filepath.Join(t.TempDir(), "inventory.json"), *m.Evidence, nil, d); err == nil {
				t.Error("failed terminal reference admitted by inventory")
			}
		})
		t.Run(want+"-refactoring", func(t *testing.T) {
			modernDeps, modernRef, _, _ := projectionFixture(t, projectionOptions{pairedRoots: true, terminal: want})
			report, err := refactoring.Analyze(context.Background(), modernRef, "outgoing", nil, modernDeps)
			if err != nil {
				t.Fatal(err)
			}
			if report.CensusStatus != want || report.Availability != "PARTIAL" {
				t.Fatal("terminal qualification lost")
			}
			if len(report.Pairs) == 0 {
				t.Fatal("terminal no-score check is vacuous")
			}
			for _, p := range report.Pairs {
				if p.Score != nil || p.Admitted {
					t.Fatal("failed census authorized similarity")
				}
			}
		})
		t.Run(want+"-manifest", func(t *testing.T) {
			m.Status = "ready"
			m.Failure = ""
			raw, _ := json.Marshal(m)
			if err := os.WriteFile(path, raw, 0600); err != nil {
				t.Fatal(err)
			}
			if _, err := census.Read(context.Background(), path, deps); err == nil {
				t.Error("manifest rewrite promoted bound terminal failure")
			}
		})
	}
}
