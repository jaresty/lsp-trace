package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"lsp-trace/internal/graphprovenance"
	"lsp-trace/internal/operation"
	"lsp-trace/internal/publication"
	rm "lsp-trace/internal/retainedmanifest"
	fixture "lsp-trace/internal/retainedprojectiontestfixture"
	"lsp-trace/internal/schema"
)

// Invoke the real validation handler, then optionally cancel at its return.
// No synthetic successful operation result or artifact store is supplied.
type mixedValidationAliasExecutor struct {
	t     *testing.T
	after context.CancelFunc
	calls int
}

func (e *mixedValidationAliasExecutor) Execute(ctx context.Context, req operation.Request) (operation.Result, *operation.Failure) {
	e.t.Helper()
	e.calls++
	if req.Name != operation.Validate {
		e.t.Fatalf("unexpected operation: %s", req.Name)
	}
	result, failure := operation.ValidateHandler(ctx, req)
	if failure != nil {
		e.t.Fatalf("real validation failed before cancellation: %v", failure)
	}
	validated, ok := result.Value.(operation.ValidationResult)
	if !ok || validated.SchemaVersion != rm.VersionV2 {
		e.t.Fatalf("alias did not validate as V2: %+v", result.Value)
	}
	if e.after != nil {
		e.after()
	}
	return result, failure
}

func TestMixedReferenceValidationAliasCancellation(t *testing.T) {
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	root, err := publication.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	_, ref := fixture.MixedReferenceParent(t, false, root)
	manifest, err := rm.BuildNativeReference(t.Context(), root, ref, graphprovenance.NativeRetentionLimits{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, route := range []string{"direct", "execute"} {
		for _, alias := range []struct{ name, version string }{
			{"short", "v1"},
			{"full", rm.VersionV2},
			{"padded-short", " v1\t"},
			{"padded-full", "\t" + rm.VersionV2 + " "},
		} {
			for _, boundary := range []string{"normal", "call-return", "preencoding"} {
				t.Run(route+"/"+alias.name+"/"+boundary, func(t *testing.T) {
					ctx, cancel := context.WithCancel(context.Background())
					defer cancel()
					executor := &mixedValidationAliasExecutor{t: t}
					if boundary == "call-return" {
						executor.after = cancel
					}
					server := &Server{Registry: NewRegistry(false), Executor: executor, readBufferSize: 16}
					reached := false
					server.BeforeResponse = func() {
						reached = true
						if boundary == "preencoding" {
							cancel()
						}
					}
					tool := "lsp_trace_v1_validate"
					args := map[string]any{"schema": map[string]any{"family": schema.FamilyRetainedAvailability, "version": alias.version}, "input": string(manifest)}
					if route == "execute" {
						args = map[string]any{"request": map[string]any{"operation": tool, "arguments": args}}
						tool = "lsp_trace_v1_execute"
					}
					params := mustCallParams(t, tool, args)
					if boundary == "call-return" {
						// Inspect the call return independently: the wire guard must not
						// mask a missing call-return cancellation check.
						resp := server.callContext(ctx, response{JSONRPC: "2.0", ID: 1}, params)
						if resp.Error == nil || resp.Error.Code != -32800 || resp.Result != nil {
							t.Fatalf("cancelled validation call returned success: error=%v result=%T", resp.Error, resp.Result)
						}
					} else {
						wire, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": json.RawMessage(params)})
						if err != nil {
							t.Fatal(err)
						}
						var out bytes.Buffer
						err = server.ServeContext(ctx, bytes.NewReader(wire), &out)
						if !reached {
							t.Fatal("preencoding boundary not reached")
						}
						if boundary == "normal" {
							if err != nil || !strings.Contains(out.String(), `"SUCCEEDED"`) || !strings.Contains(out.String(), rm.MetadataOnlyV2) {
								t.Fatalf("normal metadata validation: err=%v output=%s", err, out.String())
							}
						} else {
							if err != nil {
								t.Fatal(err)
							}
							requireCancelledRPC(t, out.Bytes())
						}
					}
					if executor.calls != 1 {
						t.Fatalf("actual validation calls=%d, want one", executor.calls)
					}
				})
			}
		}
	}
}
