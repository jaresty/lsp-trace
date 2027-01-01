package provider

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"lsp-trace/internal/fileuri"
)

func TestRestartCaptureUnsupportedVersionOrder(t *testing.T) {
	scope, plan, _ := captureFixture(t)
	session, err := PrepareCapture(context.Background(), scope, plan, repairPublisher)
	if err != nil {
		t.Fatal(err)
	}
	// Retain real canceled-before-dispatch evidence; opaque incompatible state
	// below is used only to test refusal priority, never as accepted provenance.
	result := session.Finish(context.Canceled)
	invRaw, stateRaw := result.Bytes()
	if _, _, err = ReplayCapture(invRaw, stateRaw); err != nil {
		t.Fatalf("healthy v3 canceled replay: %v", err)
	}
	var inv CaptureInvocation
	if err = json.Unmarshal(invRaw, &inv); err != nil {
		t.Fatal(err)
	}
	inv.Version = "lsp-trace.provider-capture.v2"
	unsupported, err := json.Marshal(inv)
	if err != nil {
		t.Fatal(err)
	}
	const want = "capture: unsupported capture version (v3 required; incompatible carriers are not migrated)"
	for name, raw := range map[string][]byte{
		"intact-state":             stateRaw,
		"legacy-state-member":      []byte(`{"LegacyState":true}`),
		"incompatible-state-shape": []byte(`{}`),
		"noncanonical-state":       append([]byte(" "), stateRaw...),
	} {
		t.Run(name, func(t *testing.T) {
			if _, _, err := ReplayCapture(unsupported, raw); err == nil || err.Error() != want {
				t.Fatalf("unsupported-version diagnostic must precede state interpretation: got %v, want %q", err, want)
			}
		})
	}
	for _, tc := range []struct {
		name     string
		raw      []byte
		fragment string
	}{
		{"unknown-invocation-field", append([]byte(`{"InvocationExtra":true,`), unsupported[1:]...), "InvocationExtra"},
		{"duplicate-invocation-field", append([]byte(`{"Version":"lsp-trace.provider-capture.v2",`), unsupported[1:]...), "duplicate"},
		{"trailing-invocation-data", append(append([]byte(nil), unsupported...), []byte(` null`)...), "invalid JSON"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, _, err := ReplayCapture(tc.raw, []byte(`{"LegacyState":true}`)); err == nil || !strings.Contains(err.Error(), tc.fragment) || strings.Contains(err.Error(), "unsupported capture version") {
				t.Fatalf("invocation decoding must precede version/state checks: %v", err)
			}
		})
	}
	t.Run("supported-invocation-still-canonical", func(t *testing.T) {
		if _, _, err := ReplayCapture(append([]byte(" "), invRaw...), stateRaw); err == nil || !strings.Contains(err.Error(), "noncanonical internal admission record") {
			t.Fatalf("supported invocation canonicality changed: %v", err)
		}
	})
}

func TestRestartValidatePreparedCaptureInvocation(t *testing.T) {
	scope, plan, _ := captureFixture(t)
	plan.ExplorationRoots = []string{"."}
	session, err := PrepareCapture(context.Background(), scope, plan, repairPublisher)
	if err != nil {
		t.Fatal(err)
	}
	inv, err := session.PreparedInvocation()
	if err != nil {
		t.Fatal(err)
	}
	frozen, err := json.Marshal(inv)
	if err != nil {
		t.Fatal(err)
	}
	// Retain a real canceled-before-dispatch result before disposing the workspace.
	// It is only a replay control; prepared admission receives no CaptureState.
	result := session.Finish(context.Canceled)
	invRaw, stateRaw := result.Bytes()
	if err = os.RemoveAll(scope.Workspace); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", t.TempDir())
	t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(t.TempDir(), "absent"))
	if err = ValidatePreparedCaptureInvocation(inv); err != nil {
		t.Fatalf("detached preparation requires live resources: %v", err)
	}
	if _, _, err = ReplayCapture(invRaw, stateRaw); err != nil {
		t.Fatalf("canceled replay requires live resources: %v", err)
	}
	after, _ := json.Marshal(inv)
	if string(after) != string(frozen) {
		t.Fatal("validator changed detached input")
	}
	for name, mutate := range map[string]func(*CaptureInvocation){
		"version":             func(i *CaptureInvocation) { i.Version = "invalid" },
		"refused":             func(i *CaptureInvocation) { i.Refusal = "not prepared" },
		"missing-repository":  func(i *CaptureInvocation) { i.GitBefore.Repository = nil },
		"nonclean":            func(i *CaptureInvocation) { i.GitBefore.Status = "not-run"; i.GitBefore.Diagnostic = "not run" },
		"tracked-status":      func(i *CaptureInvocation) { i.GitBefore.TrackedStatus = []byte("changed") },
		"scope":               func(i *CaptureInvocation) { i.Scope.Roots = nil },
		"budget":              func(i *CaptureInvocation) { n := -1; i.Scope.Limits.MaxRequests = &n },
		"missing-plan":        func(i *CaptureInvocation) { i.Plan = nil },
		"plan-scope":          func(i *CaptureInvocation) { i.Plan.DownDepth++ },
		"plan-version":        func(i *CaptureInvocation) { i.Plan.Version = "invalid" },
		"plan-encoding":       func(i *CaptureInvocation) { i.Plan.Queries[0].Encoding = "utf-8" },
		"plan-source-binding": func(i *CaptureInvocation) { i.Plan.Queries[0].ByteLength++ },
		"plan-path":           func(i *CaptureInvocation) { i.Plan.Queries[0].Path = "other.go" },
		"coordinate-count":    func(i *CaptureInvocation) { i.Sources[0].PositionChecks = nil },
		"coordinate-receipt":  func(i *CaptureInvocation) { i.Sources[0].PositionChecks[0] = false },
		"selected-source":     func(i *CaptureInvocation) { i.Sources = nil },
		"source-uri":          func(i *CaptureInvocation) { i.Files[0].URI = "file:///different.go" },
	} {
		t.Run(name, func(t *testing.T) {
			var changed CaptureInvocation
			if err := json.Unmarshal(frozen, &changed); err != nil {
				t.Fatal(err)
			}
			mutate(&changed)
			if err := ValidatePreparedCaptureInvocation(changed); err == nil {
				t.Fatal("malformed prepared invocation admitted")
			} else if name == "version" && !strings.Contains(err.Error(), "unsupported capture version") {
				t.Fatalf("prepared version diagnostic changed: %v", err)
			}
			raw, err := json.Marshal(changed)
			if err != nil {
				t.Fatal(err)
			}
			// Refusal by itself is legitimate in retained failed state, but is never
			// successful preparation. All other mutants must fail canonical replay.
			if name != "refused" {
				if _, _, err := ReplayCapture(raw, stateRaw); err == nil {
					t.Fatal("malformed invocation bypassed replay")
				} else if name == "version" && !strings.Contains(err.Error(), "unsupported capture version") {
					t.Fatalf("replay version diagnostic changed: %v", err)
				}
			}
		})
	}
}

func TestRestartPreparedValidationPreservesFailedReplay(t *testing.T) {
	for _, mode := range []string{"dirty", "unavailable", "canceled", "unbound-query"} {
		t.Run(mode, func(t *testing.T) {
			scope, plan, _ := captureFixture(t)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			switch mode {
			case "dirty":
				if err := os.WriteFile(filepath.Join(scope.Workspace, "x.go"), []byte("changed"), 0600); err != nil {
					t.Fatal(err)
				}
			case "unavailable":
				if err := os.RemoveAll(filepath.Join(scope.Workspace, ".git")); err != nil {
					t.Fatal(err)
				}
			case "canceled":
				cancel()
			case "unbound-query":
				plan.Queries[0].Digest = digest([]byte("different"))
			}
			session, prepareErr := PrepareCapture(ctx, scope, plan, repairPublisher)
			if prepareErr == nil || session == nil {
				t.Fatalf("expected retained failed preparation: %v", prepareErr)
			}
			inv, err := session.PreparedInvocation()
			if err != nil {
				t.Fatal(err)
			}
			if err = ValidatePreparedCaptureInvocation(inv); err == nil {
				t.Fatal("failed preparation admitted as successful")
			}
			result := session.Finish(prepareErr)
			invRaw, stateRaw := result.Bytes()
			_, state, err := ReplayCapture(invRaw, stateRaw)
			if err != nil {
				t.Fatalf("legitimate failed replay rejected: %v", err)
			}
			state.Failure = ""
			badState, err := json.Marshal(state)
			if err != nil {
				t.Fatal(err)
			}
			if _, _, err = ReplayCapture(invRaw, badState); err == nil {
				t.Fatal("failed preparation without terminal failure admitted")
			}
		})
	}
	t.Run("empty-symbol-selection", func(t *testing.T) {
		scope, _, _ := captureFixture(t)
		scope.Roots = []string{"absent"}
		session, err := PrepareCapture(context.Background(), scope, nil, repairPublisher)
		if err != nil {
			t.Fatal(err)
		}
		inv, err := session.PreparedInvocation()
		if err != nil {
			t.Fatal(err)
		}
		if len(inv.Sources) != 0 {
			t.Fatal("fixture not empty")
		}
		if err = ValidatePreparedCaptureInvocation(inv); err != nil {
			t.Fatalf("invented nonempty source quota: %v", err)
		}
	})
}

func TestRestartPreparedInvocation(t *testing.T) {
	scope, plan, _ := captureFixture(t)
	budget := 23
	scope.Limits.MaxRequests = &budget
	scope.Limits.MaxNodes = 17
	scope.Limits.Timeout = 15 * time.Second
	scope.Limits.RequestTimeout = 3 * time.Second
	plan.DownDepth, plan.UpDepth = 2, 3
	plan.ExplorationRoots = []string{"."}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	session, err := PrepareCapture(ctx, scope, plan, repairPublisher)
	if err != nil {
		t.Fatal(err)
	}
	original, err := session.PreparedInvocation()
	if err != nil {
		t.Fatal(err)
	}
	frozen, err := json.Marshal(original)
	if err != nil {
		t.Fatal(err)
	}
	// Change both caller-owned input graphs and the entire returned snapshot graph.
	scope.Roots[0] = "changed"
	budget = 0
	plan.Queries[0].Digest = "changed"
	*plan.Queries[0].IncludeDeclaration = false
	plan.ExplorationRoots[0] = "changed"
	original.Scope.Roots[0] = "changed"
	*original.Scope.Limits.MaxRequests = 0
	original.Plan.Queries[0].Position.Line++
	*original.Plan.Queries[0].IncludeDeclaration = false
	original.Plan.ExplorationRoots[0] = "changed"
	original.Files[0].Path = "changed"
	original.Sources[0].File.Path = "changed"
	original.Sources[0].Object.Digest = "changed"
	original.Sources[0].Git.Blob = "changed"
	original.Sources[0].PositionChecks[0] = false
	original.GitBefore.Repository.Commit = "changed"
	again, err := session.PreparedInvocation()
	if err != nil {
		t.Fatal(err)
	}
	actual, _ := json.Marshal(again)
	if string(actual) != string(frozen) {
		t.Fatal("P2 prepared snapshot aliases source or returned mutation")
	}
	if !reflect.DeepEqual(session.state, CaptureState{}) {
		t.Fatal("P2 preparation acquired observations")
	}
	fake := &captureFake{caps: `{"definitionProvider":true,"referencesProvider":true,"callHierarchyProvider":true}`}
	client := fake.client(t)
	init, err := client.InitializeObserved(ctx, fileuri.FromPath(again.Scope.Workspace))
	if err != nil {
		t.Fatal(err)
	}
	if err = session.Execute(ctx, client, init); err != nil {
		t.Fatal(err)
	}
	if _, err = session.PreparedInvocation(); err == nil {
		t.Fatal("P2 executed session exposed prepared invocation")
	}
	result := session.Finish(nil)
	inv, state := result.Bytes()
	if _, _, err = ReplayCapture(inv, state); err != nil {
		t.Fatal(err)
	}
	if string(inv) != string(frozen) {
		t.Fatal("P2 execution changed detached invocation")
	}
	if _, err = session.PreparedInvocation(); err == nil {
		t.Fatal("P2 finished session exposed prepared invocation")
	}
	t.Run("finish-before-execute", func(t *testing.T) {
		scope, plan, _ := captureFixture(t)
		s, err := PrepareCapture(ctx, scope, plan, repairPublisher)
		if err != nil {
			t.Fatal(err)
		}
		s.Finish(context.Canceled)
		if _, err = s.PreparedInvocation(); err == nil {
			t.Fatal("P2 finished unexecuted session exposed prepared invocation")
		}
	})
}
