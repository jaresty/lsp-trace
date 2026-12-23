package mcp

import (
	"context"
	"encoding/json"
	"testing"

	"lsp-trace/internal/operation"
	"lsp-trace/internal/session"
)

type nativeBindingResolver struct {
	t          *testing.T
	canonical  string
	generation uint64
	failure    session.Failure
	calls      int
}

func (r *nativeBindingResolver) ResolveSessionSelector(id string, generation uint64) (string, uint64, session.Failure) {
	r.calls++
	if id != "host-alias" || generation != 9007199254740993 {
		r.t.Fatalf("host did not receive original exact selector: %q/%d", id, generation)
	}
	return r.canonical, r.generation, r.failure
}

type nativeBindingExecutor struct {
	resolver *nativeBindingResolver
	artifact []byte
	calls    []operation.Request
}

func (e *nativeBindingExecutor) Execute(_ context.Context, r operation.Request) (operation.Result, *operation.Failure) {
	e.calls = append(e.calls, r)
	// A later lookup would now disagree. Delivery must use the frozen request.
	e.resolver.canonical = "changed-after-execution"
	return operation.Result{Artifact: e.artifact}, nil
}
func TestNativeGroupedHostBindingFrozenBeforeExecution(t *testing.T) {
	raw, root := boundarySource(t)
	artifact := boundaryArtifact(t, raw, 19, root)
	for _, wrapped := range []bool{false, true} {
		for _, mode := range []string{"valid", "resolution-failure", "generation-drift"} {
			t.Run(mode+map[bool]string{false: "/direct", true: "/execute"}[wrapped], func(t *testing.T) {
				args := boundaryArguments(t, raw, json.Number("19"), true)
				args["session_id"] = "host-alias"
				resolver := &nativeBindingResolver{t: t, canonical: "session", generation: 9007199254740993}
				if mode == "resolution-failure" {
					resolver.failure = session.SessionNotFound
				}
				if mode == "generation-drift" {
					resolver.generation++
				}
				executor := &nativeBindingExecutor{resolver: resolver, artifact: artifact}
				server := &Server{Registry: NewRegistry(false), Executor: executor, ArtifactStore: root, PublicationRoot: root, AcquisitionSessionResolver: resolver}
				name := "lsp_trace_v3_slice"
				input := args
				if wrapped {
					input = map[string]any{"request": map[string]any{"operation": name, "arguments": args}}
					name = "lsp_trace_v1_execute"
				}
				response := directMatrixCall(server, name, input)
				if response.Error != nil {
					t.Fatal(response.Error)
				}
				env := response.Result.(callResult).StructuredContent
				if wrapped {
					if err := json.Unmarshal([]byte(env.DelegatedEnvelope), &env); err != nil {
						t.Fatal(err)
					}
				}
				if resolver.calls != 1 || args["session_id"] != "host-alias" {
					t.Fatal("resolver repeated or caller request mutated")
				}
				if mode != "valid" {
					if !env.IsError || len(executor.calls) != 0 || env.Content != nil || env.PublicationReceipt != nil {
						t.Fatal("failed binding reached effects", env)
					}
					return
				}
				if env.IsError || len(executor.calls) != 1 || env.Content == nil {
					t.Fatal("frozen native binding rejected", env)
				}
				var sent groupedPresentationInput
				if err := json.Unmarshal(executor.calls[0].Input, &sent); err != nil {
					t.Fatal(err)
				}
				if sent.SessionID != "session" || sent.Generation != 9007199254740993 {
					t.Fatal("canonical exact binding changed", sent.SessionID, sent.Generation)
				}
			})
		}
	}
}
