package mcp

import (
	"encoding/json"
	"lsp-trace/internal/mcpcontract"
	"lsp-trace/internal/operation"
	"testing"
)

func TestClassicManagedProducerRegistrationRetired(t *testing.T) {
	r := NewRegistry(false)
	for _, name := range []string{"lsp_trace_v2_slice", "lsp_trace_v2_incoming", "lsp_trace_v3_incoming"} {
		if _, ok := r.Resolve(name); ok {
			t.Errorf("classic producer still dispatchable: %s", name)
		}
		if _, ok := r.DescribeOperation(name); ok {
			t.Errorf("retired producer still described: %s", name)
		}
	}
	tool, ok := r.Resolve("lsp_trace_v3_slice")
	if !ok {
		t.Fatal("native slice removed")
	}
	found := false
	for _, id := range tool.ArtifactSchemaIDs {
		if id == mcpcontract.NativeAcquisitionArtifactID {
			found = true
		}
	}
	if !found {
		t.Fatal("native record contract lost")
	}
	for _, name := range []string{"lsp_trace_v1_incoming", "lsp_trace_v1_slice", "lsp_trace_v2_verify", "lsp_trace_v2_export_retained_calls"} {
		if _, ok := r.Resolve(name); !ok {
			t.Errorf("required surviving route removed: %s", name)
		}
	}
}

func TestClassicManagedProducerGatewayRetired(t *testing.T) {
	for _, name := range []string{"lsp_trace_v2_slice", "lsp_trace_v2_incoming", "lsp_trace_v3_incoming"} {
		executor := &gatewayMatrixExecutor{}
		server := matrixServer(NewRegistry(false), executor)
		arguments := map[string]any{"session_id": "fixture", "generation": 1, "seed_manifest": map[string]any{}}
		if direct := directMatrixCall(server, name, arguments); direct.Error == nil {
			t.Errorf("retired direct producer admitted: %s", name)
		}
		nested := map[string]any{"request": map[string]any{"operation": name, "arguments": arguments}}
		response := runServerMessages(t, server, callMessage("lsp_trace_v1_execute", nested))[0]
		if response["error"] == nil || len(executor.calls) != 0 {
			t.Errorf("retired gateway producer admitted: %s response=%v calls=%d", name, response, len(executor.calls))
		}
	}
}

func TestClassicManagedProducerTransportRetired(t *testing.T) {
	for _, name := range []string{"lsp_trace_v2_slice", "lsp_trace_v2_incoming", "lsp_trace_v3_incoming"} {
		if got := operationName(name); got != operationName("unregistered-operation") {
			t.Errorf("retired producer transport mapping remains: %s -> %s", name, got)
		}
		var params callParams
		if selected, err := decodeBoundedParams(json.RawMessage(`{"name":"`+name+`","arguments":{}}`), &params); selected || err != nil {
			t.Errorf("retired producer still selects acquisition decoder: %s selected=%v err=%v", name, selected, err)
		}
		if routesThroughManagedWorkspaceSession(name) {
			t.Errorf("retired producer still selects workspace routing: %s", name)
		}
	}
	for name, want := range map[string]operation.Name{
		"lsp_trace_v1_incoming": "incoming", "lsp_trace_v1_slice": "slice",
		"lsp_trace_v3_slice": "slice_v3", "lsp_trace_v2_verify": operation.VerifyV2,
		"lsp_trace_v2_export_retained_calls": operation.ExportRetainedCallsV2,
	} {
		if got := operationName(name); got != want {
			t.Errorf("surviving transport mapping changed: %s -> %s, want %s", name, got, want)
		}
	}
}
