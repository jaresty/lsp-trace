package mcpcontract

import (
	"bytes"
	"encoding/json"
	"lsp-trace/internal/operation"
	"lsp-trace/internal/schema"
	"reflect"
	"testing"
)

// WithRetainedCalls is a current composition, not a frozen twenty-tool snapshot:
// V2 acquisition producers are retired while their shared schemas remain.
func assertCurrentRetainedComposition(t *testing.T, manifest *Manifest, additions map[string]string) {
	t.Helper()
	want := map[string]string{
		"lsp_trace_v1_capabilities":              "input-capabilities.v1.schema.json",
		"lsp_trace_v1_schema_get":                "input-schema-get.v1.schema.json",
		"lsp_trace_v1_validate":                  "input-validate.v1.schema.json",
		"lsp_trace_v1_verify":                    "input-verify.v1.schema.json",
		"lsp_trace_v1_inspect":                   "input-inspect.v1.schema.json",
		"lsp_trace_v1_filter":                    "input-filter.v1.schema.json",
		"lsp_trace_v1_execute":                   "input-execute.v1.schema.json",
		"lsp_session_v1_list":                    "input-reserved.v1.schema.json",
		"lsp_session_v1_status":                  "input-reserved.v1.schema.json",
		"lsp_session_v1_restart":                 "input-reserved.v1.schema.json",
		"lsp_session_v1_stop":                    "input-reserved.v1.schema.json",
		"lsp_trace_v1_incoming":                  "input-incoming.v1.schema.json",
		"lsp_trace_v1_slice":                     "input-slice.v1.schema.json",
		"lsp_trace_v1_export_retained_calls":     "input-export-retained-calls.v1.schema.json",
		"lsp_trace_v1_bounded_retained_analysis": "input-bounded-retained-analysis.v1.schema.json",
		"lsp_trace_v1_bounded_retained_metrics":  "input-bounded-retained-metrics.v1.schema.json",
		"lsp_trace_v1_bounded_retained_ranking":  "input-bounded-retained-ranking.v1.schema.json",
		"lsp_trace_v2_verify":                    "input-verify.v2.schema.json",
	}
	for name, file := range additions {
		want[name] = file
	}
	got := make(map[string]string)
	for _, tool := range manifest.Tools {
		if _, duplicate := got[tool.Name]; duplicate {
			t.Fatalf("duplicate current composition tool: %s", tool.Name)
		}
		got[tool.Name] = tool.InputSchemaID
	}
	for name, file := range want {
		want[name] = "https://jaresty.github.io/lsp-trace/mcp/schemas/" + file
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("current composition name/schema membership: got %v want %v", got, want)
	}
	// Retiring producers must not remove shared historical schema resources.
	for _, id := range []string{AcquisitionV2InputID, GraphProvenanceV2ArtifactID, VerifyV2InputID} {
		found := false
		for _, registration := range manifest.Schemas {
			found = found || registration.ID == id
		}
		if !found {
			t.Errorf("retained consumer schema missing: %s", id)
		}
	}
}

func TestMetricsAdditiveContractAndClosedInputs(t *testing.T) {
	historical, err := LoadManifest()
	if err != nil {
		t.Fatal(err)
	}
	before, _ := json.Marshal(historical)
	runtime := WithRetainedCalls(historical)
	after, _ := json.Marshal(historical)
	if !bytes.Equal(before, after) || len(historical.Tools) != 13 || len(runtime.Tools) != 18 {
		t.Fatalf("ASSERT_RETAINED_CALLS_CURRENT_18_HISTORICAL_13_IMMUTABLE: historical=%d retained=%d", len(historical.Tools), len(runtime.Tools))
	}
	for i, tool := range historical.Tools {
		if !reflect.DeepEqual(tool, runtime.Tools[i]) {
			t.Fatal("ASSERT_METRICS_HISTORICAL_TOOL_UNCHANGED", tool.Name)
		}
	}
	assertCurrentRetainedComposition(t, runtime, nil)
	oldAnalysis := WithBoundedAnalysis(historical).Tools[len(historical.Tools)]
	for _, tool := range runtime.Tools {
		if tool.Name == oldAnalysis.Name && !reflect.DeepEqual(tool, oldAnalysis) {
			t.Fatal("ASSERT_METRICS_OLD_ANALYSIS_CONTRACT_UNCHANGED")
		}
	}
	for _, valid := range []string{`{"input":{}}`, `{"input":"{}"}`, `{"input":"{}","detail":"compact","output_selector":"a.json"}`} {
		if err := ValidateJSON(BoundedMetricsInputID, []byte(valid)); err != nil {
			t.Fatal(err)
		}
	}
	for _, invalid := range []string{`{}`, `{"Input":"{}"}`, `{"input":"{}","operation":"METRICS"}`, `{"input":"{}","max_work":1}`, `{"input":"{}","parameters":{}}`, `{"input":null}`, `{"input":"{}","output_selector":""}`, `{"input":"{}","detail":"other"}`} {
		if err := ValidateJSON(BoundedMetricsInputID, []byte(invalid)); err == nil {
			t.Fatal("ASSERT_METRICS_CLOSED_INPUT", invalid)
		}
	}
	if err := ValidateJSON(BoundedAnalysisInputID, []byte(`{"input":"{}","operation":"METRICS"}`)); err == nil {
		t.Fatal("ASSERT_OLD_ANALYSIS_ENUM_UNCHANGED")
	}
	if _, err := schema.BytesFor("bounded-retained-metrics", "v1"); err != nil {
		t.Fatal(err)
	}
	v, err := NewOperationInputValidator()
	if err != nil {
		t.Fatal(err)
	}
	if err = v.ValidateOperationInput(operation.BoundedRetainedMetrics, json.RawMessage(`{"input":{},"input":{}}`)); err == nil {
		t.Fatal("ASSERT_METRICS_OPERATION_DUPLICATE_REJECT")
	}
}
