package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"lsp-trace/internal/operation"
	"lsp-trace/internal/publication"
)

// Exercise real offline handlers; the callback only controls cancellation timing.
type commonCancellationExecutor struct {
	t     *testing.T
	after func()
	calls int
}

func (e *commonCancellationExecutor) Execute(ctx context.Context, req operation.Request) (operation.Result, *operation.Failure) {
	e.calls++
	var result operation.Result
	var failure *operation.Failure
	switch req.Name {
	case operation.SchemaGet:
		result, failure = operation.SchemaGetHandler(ctx, req)
	case operation.Validate:
		result, failure = operation.ValidateHandler(ctx, req)
	default:
		e.t.Fatalf("unexpected actual operation %s", req.Name)
	}
	if e.after != nil {
		e.after()
	}
	return result, failure
}

func requireCancelledRPC(t *testing.T, raw []byte) {
	t.Helper()
	var wire struct {
		Error  *rpcError       `json:"error"`
		Result json.RawMessage `json:"result"`
	}
	if err := json.Unmarshal(raw, &wire); err != nil {
		t.Fatal(err)
	}
	if wire.Error == nil || wire.Error.Code != -32800 || len(wire.Result) != 0 {
		t.Fatalf("expected cancellation without successful result: %s", raw)
	}
}

func requireOperationFailure(t *testing.T, raw []byte) {
	t.Helper()
	var wire struct {
		Error  *rpcError  `json:"error"`
		Result callResult `json:"result"`
	}
	if err := json.Unmarshal(raw, &wire); err != nil {
		t.Fatal(err)
	}
	if wire.Error != nil {
		if wire.Error.Code != -32800 {
			t.Fatalf("unexpected RPC failure: %s", raw)
		}
		return
	}
	env := wire.Result.StructuredContent
	if !wire.Result.IsError && (env.DelegatedIsError == nil || !*env.DelegatedIsError) {
		t.Fatalf("operation success survived cancellation: %s", raw)
	}
}

func TestCommonOperationSuccessCancellation(t *testing.T) {
	for _, route := range []string{"direct", "execute"} {
		for _, form := range []string{"inline", "artifact", "publication"} {
			for _, boundary := range []string{"normal", "call-return", "preencoding", "shutdown", "publication-readback"} {
				if boundary == "publication-readback" && form != "publication" {
					continue
				}
				t.Run(route+"/"+form+"/"+boundary, func(t *testing.T) {
					ctx, cancel := context.WithCancel(context.Background())
					defer cancel()
					executor := &commonCancellationExecutor{t: t}
					s := &Server{Registry: NewRegistry(false), Executor: executor, readBufferSize: 16}
					var root *publication.Root
					if form == "publication" {
						dir := t.TempDir()
						if err := os.Chmod(dir, 0700); err != nil {
							t.Fatal(err)
						}
						var err error
						root, err = publication.OpenRoot(dir)
						if err != nil {
							t.Fatal(err)
						}
						defer root.Close()
						s.PublicationRoot, s.Registry = root, NewRegistryWithPublication(false, true)
					}
					readback := false
					s.PublicationTrace = func(event publication.TraceEvent) {
						if event.Stage == "REREAD_EQUAL" && boundary == "publication-readback" {
							readback = true
							cancel()
						}
					}
					if boundary == "call-return" {
						executor.after = cancel
					}
					if boundary == "shutdown" {
						executor.after = s.Shutdown
					}
					reached := false
					s.BeforeResponse = func() {
						reached = true
						if boundary == "preencoding" {
							cancel()
						}
					}
					tool := "lsp_trace_v1_schema_get"
					args := map[string]any{"schema": map[string]any{"family": "filter", "version": "v1"}}
					if form == "inline" {
						args["detail"] = "compact"
					}
					if form == "publication" {
						args["output_selector"] = "result.json"
					}
					if route == "execute" {
						args = map[string]any{"request": map[string]any{"operation": tool, "arguments": args}}
						tool = "lsp_trace_v1_execute"
					}
					params := mustCallParams(t, tool, args)
					if boundary == "call-return" {
						result := s.callContext(ctx, response{JSONRPC: "2.0", ID: 1}, params)
						raw, err := json.Marshal(result)
						if err != nil {
							t.Fatal(err)
						}
						requireCancelledRPC(t, raw)
					} else {
						wire, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": json.RawMessage(params)})
						if err != nil {
							t.Fatal(err)
						}
						var out bytes.Buffer
						if err := s.ServeContext(ctx, bytes.NewReader(wire), &out); err != nil {
							t.Fatal(err)
						}
						if !reached {
							t.Fatal("delivery observer not reached")
						}
						if boundary == "normal" {
							var reply struct {
								Error  *rpcError  `json:"error"`
								Result callResult `json:"result"`
							}
							if err := json.Unmarshal(out.Bytes(), &reply); err != nil {
								t.Fatal(err)
							}
							env := reply.Result.StructuredContent
							if reply.Error != nil || reply.Result.IsError || env.OperationStatus != "SUCCEEDED" {
								t.Fatalf("normal success: %s", out.Bytes())
							}
							if route == "execute" {
								if err := json.Unmarshal([]byte(env.DelegatedEnvelope), &env); err != nil {
									t.Fatal(err)
								}
							}
							if env.OperationStatus != "SUCCEEDED" || env.IsError {
								t.Fatalf("delegated success: %+v", env)
							}
							if form == "publication" && env.PublicationReceipt == nil || form == "artifact" && env.Content == nil || form == "inline" && env.Result == nil {
								t.Fatalf("wrong result form: %+v", env)
							}
						} else {
							requireCancelledRPC(t, out.Bytes())
						}
					}
					if boundary == "publication-readback" && !readback {
						t.Fatal("publication readback not reached")
					}
					if root != nil {
						if err := root.ValidatePrivate(); err != nil {
							t.Fatal(err)
						}
						_, err := os.Stat(filepath.Join(root.Path(), "result.json"))
						installed := boundary == "normal" || boundary == "preencoding" || boundary == "publication-readback"
						if installed && err != nil || !installed && !os.IsNotExist(err) {
							t.Fatalf("installed boundary: %v", err)
						}
					}
					if executor.calls != 1 {
						t.Fatalf("execution count=%d", executor.calls)
					}
				})
			}
		}
	}
}

func TestCommonCancellationPreservesActualValidationErrors(t *testing.T) {
	for _, route := range []string{"direct", "execute"} {
		for _, boundary := range []string{"pre-cancel", "after-handler", "preencoding", "shutdown"} {
			t.Run(route+"/"+boundary, func(t *testing.T) {
				ctx, cancel := context.WithCancel(context.Background())
				defer cancel()
				executor := &commonCancellationExecutor{t: t}
				s := &Server{Registry: NewRegistry(false), Executor: executor, readBufferSize: 16}
				switch boundary {
				case "pre-cancel":
					cancel()
				case "after-handler":
					executor.after = cancel
				case "preencoding":
					s.BeforeResponse = cancel
				case "shutdown":
					executor.after = s.Shutdown
				}
				tool := "lsp_trace_v1_validate"
				args := map[string]any{"schema": map[string]any{"family": "graph", "version": "v1"}, "input": map[string]any{}}
				if route == "execute" {
					args = map[string]any{"request": map[string]any{"operation": tool, "arguments": args}}
					tool = "lsp_trace_v1_execute"
				}
				wire, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": json.RawMessage(mustCallParams(t, tool, args))})
				if err != nil {
					t.Fatal(err)
				}
				var out bytes.Buffer
				if err := s.ServeContext(ctx, bytes.NewReader(wire), &out); err != nil {
					t.Fatal(err)
				}
				var reply struct {
					Error  *rpcError  `json:"error"`
					Result callResult `json:"result"`
				}
				if err := json.Unmarshal(out.Bytes(), &reply); err != nil {
					t.Fatal(err)
				}
				if reply.Error != nil {
					t.Fatalf("actual validation error replaced: %s", out.Bytes())
				}
				env := reply.Result.StructuredContent
				if route == "execute" {
					if env.DelegatedIsError == nil || !*env.DelegatedIsError {
						t.Fatalf("delegated error missing: %+v", env)
					}
					if err := json.Unmarshal([]byte(env.DelegatedEnvelope), &env); err != nil {
						t.Fatal(err)
					}
				}
				if !env.IsError || env.OperationStatus != "FAILED" || env.Code != "INPUT_INVALID" {
					t.Fatalf("actual validation failure changed: %+v", env)
				}
				if executor.calls != 1 {
					t.Fatalf("execution count=%d", executor.calls)
				}
			})
		}
	}
}
