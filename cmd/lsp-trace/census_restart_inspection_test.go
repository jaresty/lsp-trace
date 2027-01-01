package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"lsp-trace/census"
	"lsp-trace/internal/acquisition/provider"
)

func TestRestartInspectionTruth(t *testing.T) {
	scope, previous, config := captureCLISetup(t)
	ctx := context.Background()
	var out, stderr bytes.Buffer
	if code := run([]string{"census", "capture", scope, previous}, &out, &stderr); code != 0 {
		t.Fatalf("predecessor capture: %d %s", code, stderr.String())
	}
	deps, closeDeps, err := captureOfflineDependencies()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := closeDeps(); err != nil {
			t.Error(err)
		}
	})
	previousPath := filepath.Join(previous, "capture.json")
	previousRaw, err := os.ReadFile(previousPath)
	if err != nil {
		t.Fatal(err)
	}
	p, err := census.ReadRestartPredecessor(ctx, previousPath, census.CaptureSnapshotToken(previousRaw), deps)
	if err != nil {
		t.Fatal(err)
	}
	configRaw, err := os.ReadFile(config)
	if err != nil {
		t.Fatal(err)
	}
	for _, kind := range []string{"reserved", "sidecar-before-request", "acquiring", "malformed", "missing-evidence", "corrupt-sidecar"} {
		t.Run(kind, func(t *testing.T) {
			dest, err := filepath.EvalSymlinks(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			intent := census.RestartIntent{Version: census.RestartVersion, Request: kind, Destination: dest, Previous: p.Snapshot, Mode: "same-selection", ProviderSelector: "controlled-peer", Scope: p.Inspection.Invocation.Scope, Plan: p.Inspection.Invocation.Plan}
			intent.Scope.Context.ID = ""
			binding, err := census.RestartExecutionBinding(intent)
			if err != nil {
				t.Fatal(err)
			}
			selected := intent.Scope
			selected.Context.ID = binding
			session, err := provider.PrepareCapture(ctx, selected, intent.Plan, deps.Objects.Publish)
			if err != nil {
				t.Fatal(err)
			}
			invocation, err := session.PreparedInvocation()
			if err != nil {
				t.Fatal(err)
			}
			if _, err := census.ReserveRestart(ctx, deps, p, intent, invocation); err != nil {
				t.Fatal(err)
			}
			capturePath := filepath.Join(dest, "capture.json")
			switch kind {
			case "sidecar-before-request":
				path, err := census.RestartRequestPath(deps.Artifacts, kind)
				if err != nil {
					t.Fatal(err)
				}
				if err := os.Remove(path); err != nil {
					t.Fatal(err)
				}
			case "acquiring":
				raw := mustRestartJSON(t, census.CaptureManifest{Version: census.CaptureVersion, Status: "acquiring", Qualification: census.CaptureQualification})
				if err := os.WriteFile(capturePath, raw, 0600); err != nil {
					t.Fatal(err)
				}
			case "malformed":
				if err := os.WriteFile(capturePath, []byte(`{"Version":`), 0600); err != nil {
					t.Fatal(err)
				}
			case "missing-evidence":
				m, err := census.CaptureIndependent(ctx, capturePath, deps, func(context.Context) (provider.CaptureResult, error) {
					e := errors.New("controlled no-provider failure")
					return session.Finish(e), e
				})
				if err == nil || m.Evidence == nil {
					t.Fatalf("retained failure fixture: %+v %v", m, err)
				}
				if err := os.Remove(filepath.Join(deps.Artifacts.Path(), census.CaptureArtifactPrefix+m.Evidence.ID+".json")); err != nil {
					t.Fatal(err)
				}
			case "corrupt-sidecar":
				if err := os.WriteFile(filepath.Join(dest, census.RestartSidecar), []byte(`{}`), 0600); err != nil {
					t.Fatal(err)
				}
			}
			// Inspection and recovery must work without provider configuration,
			// an accessible workspace, or executables on PATH.
			if err := os.Rename(scope, scope+".offline"); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := os.Rename(scope+".offline", scope); err != nil {
					t.Error(err)
				}
			})
			if err := os.WriteFile(config, []byte("invalid TOML ["), 0600); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := os.WriteFile(config, configRaw, 0600); err != nil {
					t.Error(err)
				}
			})
			t.Setenv("PATH", t.TempDir())
			var out, stderr bytes.Buffer
			code := run([]string{"census", "inspect", dest}, &out, &stderr)
			valid := kind == "reserved" || kind == "sidecar-before-request" || kind == "acquiring"
			if !valid {
				if code == 0 || out.Len() != 0 {
					t.Fatalf("corrupt or missing dependency admitted: %d %s %s", code, out.String(), stderr.String())
				}
				return
			}
			if code != 0 {
				t.Fatalf("offline inspect: %d %s", code, stderr.String())
			}
			var view census.CaptureInspection
			if err := json.Unmarshal(out.Bytes(), &view); err != nil {
				t.Fatal(err)
			}
			if view.SourceVerification != "DEFERRED" || view.ConsumerReadiness != "NOT_EVALUATED / NOT_ADMITTED" {
				t.Fatalf("truthful qualifications missing: %+v", view)
			}
			if view.Successor == nil || view.Successor.Status != "UNKNOWN" || view.Successor.Receipt != nil {
				t.Fatalf("invented terminal outcome: %+v", view.Successor)
			}
			if view.Invocation != nil || view.State != nil || view.Manifest.Evidence != nil {
				t.Fatalf("invented capture evidence: %+v", view)
			}
			if kind != "acquiring" {
				if view.Manifest != (census.CaptureManifest{}) || view.SnapshotToken != "" {
					t.Fatalf("invented absent manifest: %+v", view)
				}
				if _, err := os.Lstat(capturePath); !os.IsNotExist(err) {
					t.Fatalf("inspection created manifest: %v", err)
				}
			} else if view.Manifest.Status != "interrupted" || view.SnapshotToken == "" {
				t.Fatalf("acquiring presentation: %+v", view)
			}
			first := append([]byte(nil), out.Bytes()...)
			out.Reset()
			stderr.Reset()
			if code := run([]string{"census", "inspect", dest}, &out, &stderr); code != 0 || !bytes.Equal(first, out.Bytes()) {
				t.Fatalf("inspection changed on repeat: %d %s", code, stderr.String())
			}
			out.Reset()
			stderr.Reset()
			if code := run([]string{"census", "restart", "--recover", dest, "--request", kind}, &out, &stderr); code == 0 || !bytes.Contains(out.Bytes(), []byte(`"UNKNOWN"`)) {
				t.Fatalf("UNKNOWN recovery exit: %d %s %s", code, out.String(), stderr.String())
			}
		})
	}
}

func TestRestartHelpOffline(t *testing.T) {
	fixtureConfig(t, "invalid TOML [")
	t.Setenv("PATH", t.TempDir())
	for _, args := range [][]string{{"--help"}, {"census", "capture", "--help"}, {"census", "inspect", "--help"}, {"census", "restart", "--help"}} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			var out, stderr bytes.Buffer
			if code := run(args, &out, &stderr); code != 0 || stderr.Len() != 0 {
				t.Fatalf("offline help: %d %s", code, stderr.String())
			}
			for _, want := range []string{"census restart PREVIOUS_DIRECTORY NEW_DIRECTORY", "--authorize-fresh", "--fresh-scope", "--queries PLAN|--symbols-only", "census restart --recover NEW_DIRECTORY --request ID"} {
				if !strings.Contains(out.String(), want) {
					t.Fatalf("help missing %q: %s", want, out.String())
				}
			}
		})
	}
}
