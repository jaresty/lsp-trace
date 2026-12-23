package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"lsp-trace/internal/graphprovenance"
	"lsp-trace/internal/presentation"
	"lsp-trace/internal/publication"
	"lsp-trace/internal/sourceobject"
)

func buildOfflineCLI(t *testing.T, name, pkg string) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	path := filepath.Join(t.TempDir(), name)
	cmd := exec.Command("go", "build", "-buildvcs=false", "-o", path, pkg)
	cmd.Dir = filepath.Join("..", "..")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build: %v: %s", err, out)
	}
	return path
}

func offlineCommand(t *testing.T, binary string, args ...string) (string, string, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, binary, args...)
	var out, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &stderr
	err := cmd.Run()
	return out.String(), stderr.String(), err
}

func TestOfflineSavedNativeProcess(t *testing.T) {
	binary := buildOfflineCLI(t, "lsp-trace", "./cmd/lsp-trace")
	fake := buildOfflineCLI(t, "fake-lsp", "./cmd/fake-lsp")
	workspace := t.TempDir()
	if err := os.WriteFile(filepath.Join(workspace, "peer.go"), []byte("package fixture\n\nfunc Peer() {}\n\nfunc Callee00() {}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	store := privateNativeStore(t)
	selector := filepath.Join(t.TempDir(), "saved.json")
	methodLog := filepath.Join(t.TempDir(), "methods.log")
	args := []string{"trace", "--workspace", workspace, "--server", fake, "--server-env", "LSP_TRACE_FAKE_LSP_DOCUMENT_SYMBOL=process-target", "--server-env", "LSP_TRACE_FAKE_LSP_TRACE=" + methodLog, "--server-env", "LSP_TRACE_FAKE_LSP_EMPTY_LOCATIONS=1", "--server-env", "LSP_TRACE_FAKE_LSP_COMPLETION=boundary", "--file", "peer.go", "--symbol", "Peer", "--down-depth", "1", "--up-depth", "0", "--artifact-store", store, "--output", selector, "--request-timeout", "2s", "--timeout", "20s"}
	if out, stderr, err := offlineCommand(t, binary, args...); err != nil {
		t.Fatalf("controlled capture: %v %s %s", err, stderr, out)
	}
	initialMethods, err := os.ReadFile(methodLog)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		final, err := os.ReadFile(methodLog)
		if err != nil || !bytes.Equal(initialMethods, final) {
			t.Fatal("offline inspection contacted a provider", err)
		}
	}()
	selected, err := readGenerationSelector(selector)
	if err != nil {
		t.Fatal(err)
	}
	direct := filepath.Join(filepath.Dir(selector), selected.Generation, generationArtifactName)
	receipt := filepath.Join(filepath.Dir(direct), generationReceiptName)
	original, err := os.ReadFile(direct)
	if err != nil {
		t.Fatal(err)
	}
	opened := admitPublicNative(t, store, original)
	if opened.Views.RequestCompletion == nil || len(opened.Views.Graph.Edges) == 0 {
		t.Fatal("fixture must have scoped completion and real call relationships")
	}
	protected := map[sourceobject.Identity]bool{}
	sources := map[sourceobject.Identity]bool{}
	protocol := ""
	for _, row := range opened.Record.Operations {
		if row.Protocol != nil {
			protected[row.Protocol.Identity] = true
			protocol = filepath.Join(store, strings.TrimPrefix(row.Protocol.Identity.Digest, "sha256:"))
		}
		if s := row.Observation.Source; s != nil && s.Content != nil {
			sources[*s.Content] = true
		}
	}
	if opened.Record.Seed != nil {
		protected[opened.Record.Seed.Identity] = true
	}
	for _, post := range opened.Record.PostTraversal {
		if post.Content != nil {
			sources[post.Content.Identity] = true
		}
	}
	removed := 0
	for id := range sources {
		if protected[id] {
			continue
		}
		if err := os.Remove(filepath.Join(store, strings.TrimPrefix(id.Digest, "sha256:"))); err != nil {
			t.Fatal(err)
		}
		removed++
	}
	if removed == 0 || protocol == "" {
		t.Fatal("source-body-only deletion / required protocol fixture absent")
	}
	if err := os.RemoveAll(workspace); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(fake); err != nil {
		t.Fatal(err)
	} // The retained server command cannot execute again.
	seen := map[graphprovenance.NativeObjectRole]int{}
	saved, err := loadSavedResult(context.Background(), selector, store, func(role graphprovenance.NativeObjectRole, _ sourceobject.Identity) { seen[role]++ })
	if err != nil {
		t.Fatal(err)
	}
	if seen[graphprovenance.NativeSourceBody] != 0 || seen[graphprovenance.NativeProtocol] == 0 {
		t.Fatalf("actual Get roles: %v", seen)
	}
	expectedTree, err := saved.native.Tree(context.Background(), presentation.TraceV5Options{})
	if err != nil {
		t.Fatal(err)
	}
	expectedJSON, err := saved.native.JSON(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var report presentation.NativeInspection
	if err := json.Unmarshal(expectedJSON, &report); err != nil {
		t.Fatal(err)
	}
	if report.Format != presentation.NativeInspectionFormat || report.Authority != "NON_AUTHORITATIVE_DERIVED_VIEW" || report.Completion == nil || len(report.Calls) == 0 || len(report.Evidence) == 0 || report.AnalyzedVersion != "ANALYZED_VERSION_UNVERIFIED" {
		t.Fatalf("incomplete derived view: %+v", report)
	}
	if report.Completion.Status != "COMPLETE" || report.Completion.Targets[0].Incoming.Status != "NOT_REQUESTED" || len(report.Completion.Targets[0].Outgoing.Boundaries) == 0 {
		t.Fatal("depth boundary/not-requested semantics lost", report.Completion)
	}
	wantCompletion, _ := json.Marshal(opened.Views.RequestCompletion)
	gotCompletion, _ := json.Marshal(report.Completion)
	if !bytes.Equal(wantCompletion, gotCompletion) {
		t.Fatal("offline report changed shared completion")
	}
	for _, input := range []string{selector, direct} {
		for _, command := range []string{"render", "inspect"} {
			for _, format := range []string{"tree", "json"} {
				t.Run(filepath.Base(input)+"/"+command+"/"+format, func(t *testing.T) {
					args := []string{command, input, "--artifact-store", store}
					if command == "render" {
						args = append(args, "--format", format)
					} else if format == "json" {
						args = append(args, "--json")
					}
					out, stderr, err := offlineCommand(t, binary, args...)
					want := expectedTree
					if format == "json" {
						want = string(expectedJSON) + "\n"
					}
					if err != nil || stderr != "" || out != want {
						t.Fatalf("saved offline parity: err=%v stderr=%s out=%s want=%s", err, stderr, out, want)
					}
				})
			}
		}
	}
	after, err := os.ReadFile(direct)
	if err != nil || !bytes.Equal(original, after) {
		t.Fatal("exact native parent was rewritten", err)
	}
	for _, tc := range []struct {
		name, code string
		args       []string
	}{
		{"missing-root", "ARTIFACT_STORE_REQUIRED", []string{"render", direct, "--format", "tree"}},
		{"wrong-root", "NATIVE_PARENT_UNAVAILABLE", []string{"inspect", direct, "--artifact-store", privateNativeStore(t), "--json"}},
		{"missing-root-path", "ARTIFACT_STORE_INVALID", []string{"render", direct, "--artifact-store", filepath.Join(t.TempDir(), "missing")}},
		{"legacy-mode", "UNSUPPORTED_VIEW", []string{"inspect", direct, "--artifact-store", store, "--all-seeds", "--json"}},
		{"no-provider-flags", "flag provided but not defined", []string{"render", direct, "--artifact-store", store, "--server", fake}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out, stderr, err := offlineCommand(t, binary, tc.args...)
			if err == nil || out != "" || !strings.Contains(stderr, tc.code) {
				t.Fatalf("refusal: %v %q %q", err, out, stderr)
			}
		})
	}
	t.Run("derived-view-is-not-parent", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "derived.json")
		if err := os.WriteFile(path, expectedJSON, 0600); err != nil {
			t.Fatal(err)
		}
		out, stderr, err := offlineCommand(t, binary, "render", path, "--artifact-store", store)
		if err == nil || out != "" || !strings.Contains(stderr, "UNSUPPORTED_FORMAT") || strings.Contains(stderr, "generation selector") {
			t.Fatalf("derived authority confusion: %v %q %q", err, out, stderr)
		}
	})
	parentPath := filepath.Join(store, graphprovenance.NativeRecordPrefix+report.Parent.ID+".json")
	for _, tc := range []struct{ name, path, code string }{
		{"receipt", receipt, "CUSTODY_INVALID"}, {"parent", parentPath, "NATIVE_PARENT_UNAVAILABLE"}, {"protocol", protocol, "NATIVE_EVIDENCE_UNAVAILABLE"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw, err := os.ReadFile(tc.path)
			if err != nil {
				t.Fatal(err)
			}
			defer func() {
				if err := os.WriteFile(tc.path, raw, 0600); err != nil {
					t.Fatal(err)
				}
			}()
			for _, missing := range []bool{false, true} {
				if missing {
					err = os.Remove(tc.path)
				} else {
					err = os.WriteFile(tc.path, []byte("corrupt controlled evidence"), 0600)
				}
				if err != nil {
					t.Fatal(err)
				}
				out, stderr, err := offlineCommand(t, binary, "inspect", selector, "--artifact-store", store, "--json")
				if err == nil || out != "" || !strings.Contains(stderr, tc.code) {
					t.Fatalf("invalid evidence fabricated view: %v %q %q", err, out, stderr)
				}
			}
		})
	}
	t.Run("protocol-root-confinement", func(t *testing.T) {
		raw, err := os.ReadFile(protocol)
		if err != nil {
			t.Fatal(err)
		}
		outside := filepath.Join(t.TempDir(), "outside-protocol")
		if err := os.WriteFile(outside, raw, 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.Remove(protocol); err != nil {
			t.Fatal(err)
		}
		defer func() {
			_ = os.Remove(protocol)
			if err := os.WriteFile(protocol, raw, 0600); err != nil {
				t.Fatal(err)
			}
		}()
		if err := os.Symlink(outside, protocol); err != nil {
			t.Fatal(err)
		}
		out, stderr, err := offlineCommand(t, binary, "inspect", direct, "--artifact-store", store, "--json")
		if err == nil || out != "" || !strings.Contains(stderr, "NATIVE_EVIDENCE_UNAVAILABLE") {
			t.Fatalf("root escape accepted: %v %q %q", err, out, stderr)
		}
	})
	t.Run("typed-cause", func(t *testing.T) {
		raw, err := os.ReadFile(protocol)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Remove(protocol); err != nil {
			t.Fatal(err)
		}
		defer func() {
			if err := os.WriteFile(protocol, raw, 0600); err != nil {
				t.Fatal(err)
			}
		}()
		_, err = loadSavedResult(context.Background(), direct, store, nil)
		var object *sourceobject.Error
		var classified *savedResultError
		if !errors.As(err, &object) || !errors.As(err, &classified) || object.Code != sourceobject.CodeMissing {
			t.Fatalf("lost native cause: %T %v", err, err)
		}
	})
	for _, stage := range []string{"before", "protocol", "admitted", "delivery"} {
		t.Run("cancel/"+stage, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			if stage == "before" {
				cancel()
			}
			ctx = context.WithValue(ctx, presentationObserverKey{}, func(at string) {
				if stage == "admitted" && at == "saved:admitted" || stage == "delivery" && at == "delivery" {
					cancel()
				}
			})
			loaded, err := loadSavedResult(ctx, direct, store, func(graphprovenance.NativeObjectRole, sourceobject.Identity) {
				if stage == "protocol" {
					cancel()
				}
			})
			var out bytes.Buffer
			if err == nil {
				err = writeSavedNative(ctx, loaded.native, "json", &out)
			}
			if !errors.Is(err, context.Canceled) || out.Len() != 0 {
				t.Fatalf("canceled view delivered: %v %s", err, &out)
			}
		})
	}
	t.Run("historical-policy-absence", func(t *testing.T) {
		historical := opened.Record
		historical.Intent.Request.CompletionPolicy = ""
		raw, err := json.Marshal(historical)
		if err != nil {
			t.Fatal(err)
		}
		root, err := publication.OpenRoot(store)
		if err != nil {
			t.Fatal(err)
		}
		_, err = publication.StoreObjectContext(context.Background(), root, graphprovenance.NativeRecordPrefix, raw)
		closeErr := root.Close()
		if err != nil || closeErr != nil {
			t.Fatal(err, closeErr)
		}
		path := filepath.Join(t.TempDir(), "historical.json")
		if err := os.WriteFile(path, raw, 0600); err != nil {
			t.Fatal(err)
		}
		out, stderr, err := offlineCommand(t, binary, "inspect", path, "--artifact-store", store, "--json")
		if err != nil {
			t.Fatal(err, stderr)
		}
		var historicalView presentation.NativeInspection
		if err := json.Unmarshal([]byte(out), &historicalView); err != nil {
			t.Fatal(err)
		}
		if historicalView.Completion != nil || historicalView.CompletionSemantics != "HISTORICAL_ACQUISITION_V1" || historicalView.HistoricalAcquisitionComplete == nil {
			t.Fatal("historical input silently upgraded")
		}
	})
	for _, command := range []string{"render", "inspect"} {
		for _, stage := range []string{"before", "delivery"} {
			t.Run(command+"/cancel/"+stage, func(t *testing.T) {
				ctx, cancel := context.WithCancel(context.Background())
				defer cancel()
				if stage == "before" {
					cancel()
				}
				ctx = context.WithValue(ctx, presentationObserverKey{}, func(at string) {
					if stage == "delivery" && at == "delivery" {
						cancel()
					}
				})
				prior := signalContext
				signalContext = func() (context.Context, context.CancelFunc) { return ctx, cancel }
				defer func() { signalContext = prior }()
				var out, stderr bytes.Buffer
				args := []string{direct, "--artifact-store", store}
				code := 0
				if command == "render" {
					code = runRender(args, &out, &stderr)
				} else {
					code = runInspect(append(args, "--json"), &out, &stderr)
				}
				if code == 0 || out.Len() != 0 || !strings.Contains(stderr.String(), "CANCELED") {
					t.Fatalf("adapter cancellation lost: %d %s %s", code, &out, &stderr)
				}
			})
		}
	}
	if err := writeSavedNative(context.Background(), saved.native, "json", offlineShortWriter{}); !errors.Is(err, io.ErrShortWrite) {
		t.Fatalf("short output accepted: %v", err)
	}
}

type offlineShortWriter struct{}

func (offlineShortWriter) Write(p []byte) (int, error) { return len(p) - 1, nil }
