package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"lsp-trace/internal/operation"
	"lsp-trace/internal/publication"
	ri "lsp-trace/internal/retainedinspection"
	rm "lsp-trace/internal/retainedmanifest"
	ro "lsp-trace/internal/retainedoperation"
	fixture "lsp-trace/internal/retainedprojectiontestfixture"
	"lsp-trace/internal/sourceobject"
)

type boundaryReader struct {
	data []byte
	err  error
}

func (r *boundaryReader) Read(p []byte) (int, error) {
	if len(r.data) == 0 {
		return 0, r.err
	}
	n := copy(p, r.data)
	r.data = r.data[n:]
	return n, nil
}

func TestMixedBoundaryServeFraming(t *testing.T) {
	sentinel := errors.New("reader stopped")
	for _, tc := range []struct {
		name, input string
		readErr     error
		responses   int
	}{
		{"lines", "{\"jsonrpc\":\"2.0\",\"id\":1,\"method\":\"ping\"}\r\n{\"jsonrpc\":\"2.0\",\"method\":\"notifications/initialized\"}\n{\"jsonrpc\":\"2.0\",\"id\":2,\"method\":\"ping\"}", io.EOF, 2},
		{"empty-and-malformed", "\nnot-json\n", io.EOF, 2},
		{"final-reader-error", "{\"jsonrpc\":\"2.0\",\"id\":1,\"method\":\"ping\"}", sentinel, 1},
		{"empty", "", io.EOF, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, size := range []int{16, 64 * 1024} {
				s := &Server{readBufferSize: size}
				var out bytes.Buffer
				err := s.ServeContext(context.Background(), &boundaryReader{[]byte(tc.input), tc.readErr}, &out)
				if tc.readErr == io.EOF && err != nil || tc.readErr != io.EOF && !errors.Is(err, tc.readErr) {
					t.Fatal(err)
				}
				if n := bytes.Count(out.Bytes(), []byte{'\n'}); n != tc.responses {
					t.Fatalf("responses=%d want=%d output=%s", n, tc.responses, out.String())
				}
			}
		})
	}
}

type boundaryWriter struct{ err error }

func (w boundaryWriter) Write([]byte) (int, error) { return 0, w.err }

func TestMixedBoundaryServeWriteError(t *testing.T) {
	want := errors.New("writer stopped")
	s := &Server{readBufferSize: 16}
	err := s.ServeContext(context.Background(), strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"ping"}`), boundaryWriter{want})
	if !errors.Is(err, want) {
		t.Fatalf("write error lost: %v", err)
	}
}

type mixedBoundaryExecutor struct {
	parent publication.StoredObject
	after  func()
}

func (e mixedBoundaryExecutor) Execute(ctx context.Context, r operation.Request) (operation.Result, *operation.Failure) {
	var result operation.Result
	var failure *operation.Failure
	if r.Name == operation.InspectHydrated {
		lookup, err := sourceobject.NewUnbounded(r.ArtifactStore)
		if err != nil {
			panic(err)
		}
		result, failure = ro.NewInspectHydratedHandlerWithMixed(nil, lookup)(ctx, r)
	} else {
		raw, err := ro.ExportNativeReference(ctx, r.ArtifactStore, e.parent, ro.MixedRetentionLimits{})
		if err != nil {
			panic(err)
		}
		result = operation.Result{Artifact: raw}
	}
	if e.after != nil {
		e.after()
	}
	return result, failure
}

func TestMixedBoundaryServeCancellation(t *testing.T) {
	for _, gateway := range []bool{false, true} {
		for _, projection := range []bool{false, true} {
			for _, stage := range []string{"NONE", "EXECUTED", "ENTER", "REREAD_EQUAL", "DELIVERY", "INLINE"} {
				name := stage
				if gateway {
					name += "/execute"
				} else {
					name += "/direct"
				}
				if projection {
					name += "/projection"
				} else {
					name += "/export"
				}
				t.Run(name, func(t *testing.T) {
					dir := t.TempDir()
					if err := os.Chmod(dir, 0700); err != nil {
						t.Fatal(err)
					}
					root, err := publication.OpenRoot(dir)
					if err != nil {
						t.Fatal(err)
					}
					defer root.Close()
					_, parent := fixture.MixedReferenceParent(t, true, root)
					manifest, err := ro.ExportNativeReference(context.Background(), root, parent, ro.MixedRetentionLimits{})
					if err != nil {
						t.Fatal(err)
					}
					ctx, cancel := context.WithCancel(context.Background())
					defer cancel()
					executor := mixedBoundaryExecutor{parent: parent}
					if stage == "EXECUTED" {
						executor.after = cancel
					}
					s := &Server{Registry: NewRegistryWithPublication(false, true), Executor: executor, ArtifactStore: root, PublicationRoot: root, readBufferSize: 16}
					reached := false
					s.PublicationTrace = func(e publication.TraceEvent) {
						if e.Stage == stage {
							reached = true
							cancel()
						}
					}
					s.BeforeResponse = func() {
						if stage == "DELIVERY" || stage == "INLINE" {
							reached = true
							cancel()
						}
					}
					tool := "lsp_trace_v3_slice"
					args := map[string]any{"session_id": "fixture", "generation": json.Number("9007199254740993"), "output_version": rm.VersionV2, "seed_manifest": map[string]any{"schema_version": "lsp-trace.seed-manifest.v2", "coordinate_convention": "zero-based-session", "root": map[string]any{"id": "root", "locator": map[string]any{"uri": "file:///workspace/a.go", "line": 0, "character": 0}}, "required_targets": []any{}}}
					if projection {
						tool = "lsp_trace_v1_inspect_hydrated"
						args = map[string]any{"mode": ri.MixedMode, "manifest": string(manifest), "validation": "METADATA", "body": "OMIT", "selections": []any{}, "limits": map[string]any{"max_source_bytes": json.Number("18446744073709551615")}}
					}
					if stage != "INLINE" {
						args["output_selector"] = "answer.json"
					}
					if gateway {
						args = map[string]any{"request": map[string]any{"operation": tool, "arguments": args}}
						tool = "lsp_trace_v1_execute"
					}
					wire, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": map[string]any{"name": tool, "arguments": args}})
					if err != nil {
						t.Fatal(err)
					}
					var out bytes.Buffer
					err = s.ServeContext(ctx, bytes.NewReader(wire), &out)
					if stage == "NONE" {
						if err != nil || !strings.Contains(out.String(), `"SUCCEEDED"`) {
							t.Fatalf("positive control: %v %s", err, out.String())
						}
					} else {
						if err != nil {
							t.Fatal(err)
						}
						// The common contract delivers cancellation or the actual
						// publication failure, never a successful operation result.
						requireOperationFailure(t, out.Bytes())
						if stage != "EXECUTED" && !reached {
							t.Fatal("barrier not reached")
						}
					}
					_, statErr := os.Stat(filepath.Join(dir, "answer.json"))
					installed := stage == "NONE" || stage == "REREAD_EQUAL" || stage == "DELIVERY"
					if installed && statErr != nil || !installed && !errors.Is(statErr, os.ErrNotExist) {
						t.Fatalf("publication boundary: %v", statErr)
					}
					if err := root.ValidatePrivate(); err != nil {
						t.Fatalf("borrowed root closed: %v", err)
					}
				})
			}
		}
	}
}
