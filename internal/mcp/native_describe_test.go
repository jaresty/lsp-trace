package mcp

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestNativeDescribeWholeResponse(t *testing.T) {
	r := NewRegistry(false)
	for _, tool := range []string{"lsp_trace_v1_trace", "lsp_trace_v3_slice"} {
		description, ok := r.DescribeOperation(tool)
		if !ok {
			t.Fatal(tool)
		}
		native, ok := description["native_acquisition"].(map[string]any)
		if !ok || native["root_traversal_policy"] != "INDEPENDENT_ROOTS_V1" || native["depth_zero"] != "NOT_REQUESTED; no query or depth frontier in that direction; not proof of no calls" || native["completion_policy"] != "REQUEST_SCOPE_V1" || !strings.Contains(native["completion"].(string), "requested connections") || native["root_prerequisite"] == nil {
			t.Fatalf("shared native semantics missing: %s %+v", tool, native)
		}
	}
	slice, ok := r.DescribeOperation("lsp_trace_v3_slice")
	if !ok {
		t.Fatal("missing slice")
	}
	for _, key := range []string{"graph_v5_production", "graph_v5_source_snapshot"} {
		if _, exists := slice[key]; exists {
			t.Errorf("ASSERT_NATIVE_DESCRIBE_NO_CLASSIC_%s", key)
		}
	}
	native, ok := slice["native_acquisition"].(map[string]any)
	if !ok || native["host_artifact_store_required"] != true || native["output_version"] != "lsp-trace.native-acquisition-record.v1" {
		t.Error("ASSERT_NATIVE_DESCRIBE_ROOT_DEFAULT")
	}
	reference, ok := slice["mixed_reference_output"].(map[string]any)
	if !ok || reference["output_version"] != "lsp-trace.native-retained-manifest.v1" || reference["host_artifact_store_required"] != true {
		t.Error("ASSERT_NATIVE_DESCRIBE_REFERENCE")
	}
	// The shared input schema still describes other supported acquisition routes;
	// inspect all explanatory fields, not just its enum or one guidance sentence.
	explanatory := map[string]any{}
	for key, value := range slice {
		if key != "input_schema" {
			explanatory[key] = value
		}
	}
	raw, _ := json.Marshal(explanatory)
	for _, bad := range []string{"omission-free", "lsp-trace.graph-v5-source-snapshot.v1", "automatic V3"} {
		if strings.Contains(string(raw), bad) {
			t.Errorf("ASSERT_NATIVE_DESCRIBE_COMPLETE: %s", bad)
		}
	}
	incoming, ok := r.DescribeOperation("lsp_trace_v3_incoming")
	if !ok || incoming["graph_v5_source_snapshot"] == nil || incoming["graph_v5_production"] == nil {
		t.Error("ASSERT_INCOMING_CLASSIC_GUIDANCE_RETAINED")
	}
}
