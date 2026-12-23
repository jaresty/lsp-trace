package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"lsp-trace/internal/mcpcontract"
	"lsp-trace/internal/operation"
	ri "lsp-trace/internal/retainedinspection"
	rm "lsp-trace/internal/retainedmanifest"
	"strings"
	"testing"
)

func TestMixedReferenceDecodeExactNumbers(t *testing.T) {
	manifest := `{"generation":9007199254740993}`
	raw, _ := json.Marshal(map[string]any{"name": mcpcontract.HydratedTool, "arguments": map[string]any{"mode": ri.MixedMode, "manifest": manifest, "validation": "METADATA", "body": "OMIT", "selections": []any{}, "limits": map[string]any{"max_source_bytes": json.Number("18446744073709551615")}}})
	var params callParams
	selected, err := decodeBoundedParams(raw, &params)
	if !selected || err != nil {
		t.Fatal("mixed inherited legacy request quota", err)
	}
	encoded, _ := json.Marshal(params.Arguments)
	if !strings.Contains(string(encoded), "18446744073709551615") || params.Arguments["manifest"] != manifest {
		t.Fatal("reference numbers or bytes rounded")
	}
	wire, _ := json.Marshal(map[string]any{"params": json.RawMessage(raw)})
	if err := preflightBoundedWire(wire); err != nil {
		t.Fatal("mixed inherited legacy wire quota", err)
	}
	validation := json.RawMessage(`{"name":"lsp_trace_v1_validate","arguments":{"schema":{"family":"retained-availability-manifest","version":"v2"},"input":{"generation":9007199254740993}}}`)
	if ok, err := decodeBoundedParams(validation, &params); !ok || err != nil || params.Arguments["input"] != `{"generation":9007199254740993}` {
		t.Fatal("metadata object generation rounded", err, params.Arguments)
	}
}

func TestMixedReferenceDirectExecuteExactGeneration(t *testing.T) {
	args := map[string]any{"session_id": "fixture", "generation": json.Number("9007199254740993"), "output_version": rm.VersionV2, "seed_manifest": map[string]any{"schema_version": "lsp-trace.seed-manifest.v2", "coordinate_convention": "zero-based-session", "root": map[string]any{"id": "root", "locator": map[string]any{"uri": "file:///workspace/a.go", "line": 0, "character": 0}}, "required_targets": []any{}}}
	for _, gateway := range []bool{false, true} {
		executor := &gatewayMatrixExecutor{failure: &operation.Failure{Code: operation.FailureInvalidInput}}
		server := matrixServer(NewRegistry(false), executor)
		name := "lsp_trace_v3_slice"
		input := args
		if gateway {
			name = "lsp_trace_v1_execute"
			input = map[string]any{"request": map[string]any{"operation": "lsp_trace_v3_slice", "arguments": args}}
		}
		server.readBufferSize = 16
		wire, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": json.RawMessage(mustCallParams(t, name, input))})
		if err != nil {
			t.Fatal(err)
		}
		var output bytes.Buffer
		if err := server.ServeContext(context.Background(), bytes.NewReader(wire), &output); err != nil {
			t.Fatal(err)
		}
		if output.Len() == 0 {
			t.Fatal("no real transport response")
		}
		if len(executor.calls) != 1 || !strings.Contains(string(executor.calls[0].Input), `"generation":9007199254740993`) {
			t.Fatalf("generation gateway=%v calls=%v", gateway, executor.calls)
		}
	}
}
