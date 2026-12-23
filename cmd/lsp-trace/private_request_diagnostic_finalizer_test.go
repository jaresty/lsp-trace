package main

import (
	"bytes"
	"context"
	"lsp-trace/internal/projectionfailure"
	"lsp-trace/internal/requestlifecycle"
	"lsp-trace/sessionruntime"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestPrivateDiagnosticFinalizersConsumeCertifiedSources(t *testing.T) {
	for _, kind := range []string{"lifecycle", "projection-failure"} {
		for _, outcome := range []string{"success", "source-refusal", "projection-refusal", "publication-refusal"} {
			t.Run(kind+"/"+outcome, func(t *testing.T) {
				cfg := newInitializedRunnerTestConfig(t, 2*time.Second)
				cfg.requestDiagnostics = true
				root := t.TempDir()
				if err := os.Chmod(root, 0700); err != nil {
					t.Fatal(err)
				}
				selector := "diagnostic.json"
				public := []byte(`{"schema_version":"lsp-trace.graph-provenance.v3"}` + "\n")
				req := projectionfailure.Request{Operation: "slice-v3", RequestPolicy: []byte(`{"controlled":true}`), Stage: "GRAPH_PROVENANCE_V5_PROJECTION", Code: "OUTPUT_VALIDATION_FAILED", MismatchReason: "NO_EXACT_TOPMOST_SIBLING_RELATIONS"}
				if outcome == "projection-refusal" {
					public = nil
					req.Operation = "invalid"
				}
				if outcome == "publication-refusal" {
					if err := os.WriteFile(filepath.Join(root, selector), []byte("existing"), 0600); err != nil {
						t.Fatal(err)
					}
				}
				called := false
				code := runInitializedAcquisitionSession(cfg, func(ctx context.Context, s initializedAcquisitionSession) int {
					called = true
					r := s.(*initializedAcquisitionRuntime)
					handles := r.diagnosticHandles()
					if len(handles) != 1 {
						t.Fatal("readiness scope missing", len(handles))
					}
					if outcome == "source-refusal" {
						r.mu.Lock()
						r.handles = append(r.handles, handles[0])
						r.mu.Unlock()
					}
					var stage string
					var err error
					if kind == "lifecycle" {
						stage, err = r.finalizeLifecycleDiagnostic(public, root, selector)
					} else {
						stage, err = r.finalizeProjectionFailureDiagnostic(req, root, selector)
					}
					want := ""
					switch outcome {
					case "source-refusal":
						want = "SOURCE_UNCERTIFIED"
					case "projection-refusal":
						want = "PROJECTION_REJECTED"
					case "publication-refusal":
						want = "PUBLICATION_REJECTED"
					}
					if kind == "projection-failure" && (outcome == "projection-refusal" || outcome == "publication-refusal") {
						want = "PRIVATE_" + want
					}
					if stage != want || (err == nil) != (outcome == "success") {
						t.Fatalf("stage=%s want=%s err=%v", stage, want, err)
					}
					_, available := cfg.manager.DiagnosticSnapshotSetFor(r.attemptID, r.diagnosticGeneration, handles, 64)
					if available != (outcome == "source-refusal") {
						t.Fatalf("source lifetime after %s: available=%t", outcome, available)
					}
					return 0
				})
				if !called || code != 0 {
					t.Fatalf("runner code=%d called=%t stderr=%s", code, called, cfg.stderr.(*bytes.Buffer).String())
				}
				raw, err := os.ReadFile(filepath.Join(root, selector))
				switch outcome {
				case "success":
					if err != nil {
						t.Fatal(err)
					}
					if kind == "lifecycle" {
						if _, err := requestlifecycle.Verify(raw, public); err != nil {
							t.Fatal(err)
						}
					} else {
						if err := projectionfailure.Validate(raw); err != nil {
							t.Fatal(err)
						}
					}
				case "publication-refusal":
					if err != nil || string(raw) != "existing" {
						t.Fatal("existing publication changed", err)
					}
				default:
					if !os.IsNotExist(err) {
						t.Fatal("refusal wrote placeholder", err)
					}
				}
			})
		}
	}
}

func TestPrivateDiagnosticRunnerEarlyReturnAbandons(t *testing.T) {
	cfg := newInitializedRunnerTestConfig(t, 2*time.Second)
	cfg.requestDiagnostics = true
	var r *initializedAcquisitionRuntime
	code := runInitializedAcquisitionSession(cfg, func(_ context.Context, s initializedAcquisitionSession) int {
		r = s.(*initializedAcquisitionRuntime)
		return 23
	})
	if code != 23 || r == nil {
		t.Fatal("early return", code)
	}
	if _, ok := cfg.manager.DiagnosticSnapshotSetFor(r.attemptID, r.diagnosticGeneration, r.diagnosticHandles(), 64); ok {
		t.Fatal("early-return source recertified")
	}
	if err := cfg.manager.Shutdown(context.Background()); err != nil {
		t.Fatal("producer cleanup incomplete", err)
	}
	if _, _, err := cfg.manager.WithDiagnosticScope(context.Background(), sessionruntime.DiagnosticGenerationHandle{}, nil); err == nil {
		t.Fatal("shutdown admission")
	}
}
