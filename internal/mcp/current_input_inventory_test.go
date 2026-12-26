package mcp

import (
	"reflect"
	"sort"
	"testing"
)

// Independent current registration contract. These are identities, not inferred
// filenames: lifecycle schemas are overridden at runtime, V3 slice retains the
// shared acquisition input, and hydrated inspection uses the V4 mixed input.
var currentInputSchemaFiles = map[string]string{
	"lsp_session_v1_derive_workspace":           "input-session-derive-workspace.v1.schema.json",
	"lsp_session_v1_list":                       "input-reserved.v1.schema.json",
	"lsp_session_v1_restart":                    "input-reserved.v1.schema.json",
	"lsp_session_v1_status":                     "input-reserved.v1.schema.json",
	"lsp_session_v1_stop":                       "input-reserved.v1.schema.json",
	"lsp_trace_v1_bounded_retained_analysis":    "input-bounded-retained-analysis.v1.schema.json",
	"lsp_trace_v1_bounded_retained_metrics":     "input-bounded-retained-metrics.v1.schema.json",
	"lsp_trace_v1_bounded_retained_ranking":     "input-bounded-retained-ranking.v1.schema.json",
	"lsp_trace_v1_capabilities":                 "input-capabilities.v1.schema.json",
	"lsp_trace_v1_census":                       "input-census.v2.schema.json",
	"lsp_trace_v1_context_churn":                "input-context-churn.v1.schema.json",
	"lsp_trace_v1_context_symbol_churn":         "input-context-symbol-churn.v1.schema.json",
	"lsp_trace_v1_context_symbol_churn_capture": "input-context-symbol-churn-capture.v1.schema.json",
	"lsp_trace_v1_custody_execute":              "input-execute.v1.schema.json",
	"lsp_trace_v1_execute":                      "input-execute.v1.schema.json",
	"lsp_trace_v1_export_retained_calls":        "input-export-retained-relations.v1.schema.json",
	"lsp_trace_v1_filter":                       "input-filter.v1.schema.json",
	"lsp_trace_v1_incoming":                     "input-incoming.v1.schema.json",
	"lsp_trace_v1_inspect":                      "input-inspect.v1.schema.json",
	"lsp_trace_v1_inspect_hydrated":             "input-inspect-hydrated.v4.schema.json",
	"lsp_trace_v1_program_c_compose":            "input-program-c-compose.v1.schema.json",
	"lsp_trace_v1_program_c_instability":        "input-program-c-instability.v1.schema.json",
	"lsp_trace_v1_program_c_leiden":             "input-program-c-leiden.v1.schema.json",
	"lsp_trace_v1_schema_get":                   "input-schema-get.v1.schema.json",
	"lsp_trace_v1_slice":                        "input-slice.v1.schema.json",
	"lsp_trace_v1_structural_context":           "input-structural-context.v1.schema.json",
	"lsp_trace_v1_structural_delta":             "input-structural-delta.v1.schema.json",
	"lsp_trace_v1_trace":                        "input-trace.v1.schema.json",
	"lsp_trace_v1_validate":                     "input-validate.v1.schema.json",
	"lsp_trace_v1_verify":                       "input-verify.v1.schema.json",
	"lsp_trace_v2_bounded_retained_analysis":    "input-bounded-retained-analytics.v2.schema.json",
	"lsp_trace_v2_bounded_retained_metrics":     "input-bounded-retained-analytics.v2.schema.json",
	"lsp_trace_v2_bounded_retained_ranking":     "input-bounded-retained-analytics.v2.schema.json",
	"lsp_trace_v2_export_retained_calls":        "input-export-retained-calls.v2.schema.json",
	"lsp_trace_v2_structural_context":           "input-structural-context.v6.schema.json",
	"lsp_trace_v2_verify":                       "input-verify.v2.schema.json",
	"lsp_trace_v2_verify_retained_calls":        "input-verify-retained-calls.v2.schema.json",
	"lsp_trace_v3_slice":                        "input-acquisition.v2.schema.json",
}

func TestCurrentInputSchemaInventoryAcrossProfiles(t *testing.T) {
	wantNames := append([]string(nil), adr0004OperationNumbers...)
	sort.Strings(wantNames)
	fixtureNames := make([]string, 0, len(currentInputSchemaFiles))
	for name := range currentInputSchemaFiles {
		fixtureNames = append(fixtureNames, name)
	}
	sort.Strings(fixtureNames)
	if !reflect.DeepEqual(fixtureNames, wantNames) {
		t.Fatalf("input identity fixture does not cover exact supported names: %v", fixtureNames)
	}
	for _, profile := range []ToolProfile{ToolProfileFull, ToolProfileCompact, ToolProfileDefault, ToolProfileAdvanced} {
		t.Run(string(profile), func(t *testing.T) {
			r := NewRegistryWithProfile(false, profile)
			if got := toolNames(r.Tools()); !reflect.DeepEqual(got, wantNames) {
				t.Fatalf("dispatch inventory: got %v want %v", got, wantNames)
			}
			for _, tool := range r.Tools() {
				want := "https://jaresty.github.io/lsp-trace/mcp/schemas/" + currentInputSchemaFiles[tool.Name]
				if tool.InputSchemaID != want {
					t.Errorf("input schema identity for %s: got %s want %s", tool.Name, tool.InputSchemaID, want)
				}
			}
			if profile == ToolProfileFull && !reflect.DeepEqual(toolNames(r.Advertised()), wantNames) {
				t.Fatal("full advertisement differs from exact supported inventory")
			}
			if profile == ToolProfileCompact && !reflect.DeepEqual(toolNames(r.Advertised()), compactCanonicalNames) {
				t.Fatal("compact advertisement differs from independent twelve-name fixture")
			}
		})
	}
}
