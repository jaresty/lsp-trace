package mcp

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

var compactCanonicalNames = []string{
	"lsp_session_v1_derive_workspace", "lsp_session_v1_list", "lsp_session_v1_restart", "lsp_session_v1_status", "lsp_session_v1_stop",
	"lsp_trace_v1_capabilities", "lsp_trace_v1_execute", "lsp_trace_v1_incoming",
	"lsp_trace_v1_inspect_hydrated", "lsp_trace_v1_schema_get", "lsp_trace_v1_slice",
	"lsp_trace_v2_structural_context",
}

func toolNames(tools []Tool) []string {
	out := make([]string, len(tools))
	for i := range tools {
		out[i] = tools[i].Name
	}
	return out
}

func TestToolProfilesPreserveFullAndCompactAdvertisement(t *testing.T) {
	for name, registry := range map[string]*Registry{
		"default": NewRegistry(false), "full": NewRegistryWithProfile(false, ToolProfileFull),
	} {
		if got := len(registry.Tools()); got != 41 {
			t.Fatalf("ASSERT_%s_DISPATCHABLE_41: got %d", name, got)
		}
		if got := len(registry.Advertised()); got != 41 {
			t.Fatalf("ASSERT_%s_ADVERTISED_41: got %d", name, got)
		}
		assertSliceOutputSelectorAdvertised(t, name, registry)
	}
	compact := NewRegistryWithProfile(false, ToolProfileCompact)
	if got := toolNames(compact.Advertised()); !reflect.DeepEqual(got, compactCanonicalNames) {
		t.Fatalf("ASSERT_COMPACT_ADVERTISED_EXACT11_LEXICAL: got %v", got)
	}
	if got := len(compact.Tools()); got != 41 {
		t.Fatalf("ASSERT_COMPACT_DISPATCHABLE_41: got %d", got)
	}
	assertSliceOutputSelectorAdvertised(t, "compact", compact)
	for _, hidden := range []string{"lsp_trace_v1_validate", "lsp_trace_v2_slice", "lsp_trace_v3_incoming"} {
		tool, ok := compact.Resolve(hidden)
		if !ok || tool.Name != hidden {
			t.Fatalf("ASSERT_COMPACT_HIDDEN_DIRECT_RESOLVES[%s]: tool=%+v ok=%v", hidden, tool, ok)
		}
	}
	alias, ok := compact.Resolve("lsp_trace_validate")
	if !ok || alias.Name != "lsp_trace_v1_validate" {
		t.Fatalf("ASSERT_COMPACT_HIDDEN_ALIAS_RESOLVES: tool=%+v ok=%v", alias, ok)
	}
	advertised := compact.Advertised()
	advertised[0].Name = "mutated"
	if got := compact.Advertised()[0].Name; got != compactCanonicalNames[0] {
		t.Fatalf("ASSERT_PROFILE_SNAPSHOT_IMMUTABLE: %q", got)
	}
}

func assertSliceOutputSelectorAdvertised(t *testing.T, profile string, registry *Registry) {
	t.Helper()
	tool, ok := registry.Resolve("lsp_trace_v1_slice")
	properties, _ := tool.InputSchema["properties"].(map[string]any)
	selector, _ := properties["output_selector"].(map[string]any)
	if !ok || selector["type"] != "string" || selector["minLength"] != float64(1) {
		t.Fatalf("ASSERT_SLICE_OUTPUT_SELECTOR_ADVERTISED[%s]: tool=%+v selector=%#v", profile, tool, selector)
	}
	if got := registry.Capabilities()["inline_byte_limit"]; got != uint64(1048576) {
		t.Fatalf("ASSERT_SLICE_OUTPUT_SELECTOR_PRESERVES_1MIB_LIMIT[%s]: %v", profile, got)
	}
}

func TestDescribeHiddenOperationFromCompactRegistry(t *testing.T) {
	r := NewRegistryWithProfile(false, ToolProfileCompact)
	description, ok := r.DescribeOperation("lsp_trace_v3_slice")
	if !ok {
		t.Fatal("ASSERT_COMPACT_HIDDEN_OPERATION_DESCRIBABLE")
	}
	if description["name"] != "lsp_trace_v3_slice" || description["advertised"] != false || description["dispatchable"] != true || description["invocation_route"] != "lsp_trace_v1_execute" {
		t.Fatalf("ASSERT_COMPACT_HIDDEN_OPERATION_METADATA: %#v", description)
	}
	production, ok := description["native_acquisition"].(map[string]any)
	if description["input_schema"] == nil || description["input_schema_id"] == "" || !ok || description["graph_v5_source_snapshot"] != nil || description["graph_v5_production"] != nil {
		t.Fatalf("ASSERT_COMPACT_HIDDEN_PRODUCTION_RECIPE: %#v", description)
	}
	requestTemplate, _ := production["request_template"].(map[string]any)
	requestArguments, _ := requestTemplate["arguments"].(map[string]any)
	if production["output_version"] != "lsp-trace.native-acquisition-record.v1" || production["host_artifact_store_required"] != true || requestArguments["output_version"] != "lsp-trace.native-acquisition-record.v1" || requestArguments["seed_manifest"] == nil {
		t.Fatalf("ASSERT_NATIVE_COPYABLE_RECIPE_AND_HOST_ROOT: production=%#v arguments=%#v", production, requestArguments)
	}
	if stale := toString(production); strings.Contains(stale, `"output_version":"lsp-trace.graph-provenance.v5"`) {
		t.Fatalf("ASSERT_STALE_V5_ONLY_PRODUCTION_RECOMMENDATION_ABSENT: %s", stale)
	}
	guidance, ok := description["guidance"].(map[string]any)
	if !ok {
		t.Fatalf("ASSERT_OPERATION_GUIDANCE_PRESENT: %#v", description)
	}
	if guidance["canonical_operation"] != "lsp_trace_v3_slice" || guidance["direct_tool"] != "lsp_trace_v3_slice" || guidance["compact_visibility"] != "hidden" || guidance["direct_tool_path"] != nil {
		t.Fatalf("ASSERT_OPERATION_GUIDANCE_IDENTITY: %#v", guidance)
	}
	script, ok := guidance["mcp_script"].(map[string]any)
	if !ok || script["host_tool_path_template"] != "<server-prefix>_lsp_trace_v3_slice" || !strings.Contains(toString(script["gateway_request"]), "lsp_trace_v3_slice") {
		t.Fatalf("ASSERT_OPERATION_GUIDANCE_COPYABLE_GATEWAY_SHAPE: %#v", guidance)
	}
	if !reflect.DeepEqual(guidance["required_arguments"], []string{"session_id", "generation", "seed_manifest"}) {
		t.Fatalf("ASSERT_OPERATION_GUIDANCE_REQUIRED_ARGUMENTS: %#v", guidance)
	}
	if !reflect.DeepEqual(guidance["selector_alternatives"], []string{"output_selector"}) || guidance["selector_role"] != "artifact publication destination supplied by the caller; not an artifact or schema identity" {
		t.Fatalf("ASSERT_OPERATION_GUIDANCE_SELECTOR_DISTINCTION: %#v", guidance)
	}
	if !reflect.DeepEqual(guidance["output_schema_ids"], description["artifact_schema_ids"]) || guidance["output_schema_source"] != "registered artifact schema IDs and versioned families; no schema identity is inferred from a selector" {
		t.Fatalf("ASSERT_OPERATION_GUIDANCE_OUTPUT_AUTHORITY: %#v", guidance)
	}
	families, _ := guidance["output_families_versions"].([]string)
	if !reflect.DeepEqual(families, []string{"lsp-trace.native-acquisition-record.v1", "lsp-trace.native-retained-manifest.v1", "lsp-trace.native-community-presentation.v1"}) {
		t.Fatalf("ASSERT_OPERATION_GUIDANCE_OUTPUT_FAMILY_VERSION: %#v", guidance)
	}
	if guidance["position_convention"] != "MCP line and character values are zero-based; CLI --at PATH:LINE:COLUMN values are one-based" {
		t.Fatalf("ASSERT_OPERATION_GUIDANCE_POSITION_BASES: %#v", guidance)
	}
	const outputVersionGuidance = "native mixed acquisition: host artifact-store required; default lsp-trace.native-acquisition-record.v1; reference output lsp-trace.native-retained-manifest.v1; grouping requires native record output; embedded mixed outputs are refused before acquisition"
	if guidance["output_version_guidance"] != outputVersionGuidance {
		t.Fatalf("ASSERT_OPERATION_GUIDANCE_OUTPUT_VERSION_COMPATIBILITY: %#v", guidance)
	}
	if strings.Contains(toString(guidance), "select Graph Provenance V5 output") {
		t.Fatalf("ASSERT_STALE_V5_ONLY_GUIDANCE_ABSENT: %#v", guidance)
	}
	alias, ok := r.DescribeOperation("lsp_trace_validate")
	if !ok || alias["name"] != "lsp_trace_v1_validate" {
		t.Fatalf("ASSERT_COMPACT_ALIAS_DESCRIBES_CANONICAL: %#v", alias)
	}
	short, ok := r.DescribeOperation("capabilities")
	if !ok || short["name"] != "lsp_trace_v1_capabilities" {
		t.Fatalf("ASSERT_UNIQUE_SHORT_OPERATION_DESCRIBES_CANONICAL: %#v", short)
	}
	if _, ok := r.DescribeOperation("slice"); ok {
		t.Fatal("ASSERT_AMBIGUOUS_SHORT_OPERATION_NOT_DESCRIBED")
	}
	if _, ok := r.DescribeOperation("lsp_trace_v9_missing"); ok {
		t.Fatal("ASSERT_COMPACT_UNKNOWN_OPERATION_NOT_DESCRIBED")
	}
	description["name"] = "mutated"
	again, _ := r.DescribeOperation("lsp_trace_v3_slice")
	if again["name"] != "lsp_trace_v3_slice" {
		t.Fatal("ASSERT_OPERATION_DESCRIPTION_SNAPSHOT_IMMUTABLE")
	}
	if len(r.Advertised()) != 12 || len(r.Tools()) != 41 {
		t.Fatal("ASSERT_OPERATION_DESCRIPTION_PRESERVES_PROFILE_COUNTS")
	}
}

func TestToolProfileRejectsUnknown(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Fatal("ASSERT_TOOL_PROFILE_CLOSED: unknown accepted")
		}
	}()
	NewRegistryWithProfile(false, ToolProfile("other"))
}

func TestCompactCapabilitiesAreExactAndDescriptionsSelfContained(t *testing.T) {
	r := NewRegistryWithProfile(false, ToolProfileCompact)
	caps := r.Capabilities()
	if caps["active_tool_profile"] != "compact" || !reflect.DeepEqual(caps["advertised_tool_names"], compactCanonicalNames) {
		t.Fatalf("ASSERT_CAPABILITY_ACTIVE_AND_ADVERTISED_EXACT: %#v", caps)
	}
	if got := caps["dispatchable_tool_names"].([]string); len(got) != 41 {
		t.Fatalf("ASSERT_CAPABILITY_DISPATCHABLE_41: %v", got)
	}
	if got := caps["tools"].([]Tool); len(got) != 12 {
		t.Fatalf("ASSERT_CAPABILITY_TOOLS_MEANS_ADVERTISED: %d", len(got))
	}
	discovery, ok := caps["operation_discovery"].(map[string]any)
	if !ok || discovery["describe_with"] != "lsp_trace_v1_capabilities" || discovery["operation_argument"] != "operation" || discovery["compact_tools_are_advertised_only"] != true || discovery["hidden_operations_remain_dispatchable"] != true {
		t.Fatalf("ASSERT_CAPABILITY_PROACTIVE_OPERATION_DISCOVERY: %#v", discovery)
	}
	if !strings.Contains(discovery["schema_identity_authority"].(string), "never infer schema identity from a selector") {
		t.Fatalf("ASSERT_CAPABILITY_SELECTOR_NOT_SCHEMA: %#v", discovery)
	}
	text := strings.ToLower(strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(strings.ReplaceAll(toString(caps), " ", ""), "\n", ""), "\t", "")))
	for _, stale := range []string{"source_implementation", "deployed_availability", "public_analysis"} {
		if strings.Contains(text, stale) {
			t.Fatalf("ASSERT_CAPABILITY_STALE_FIELD_REMOVED[%s]", stale)
		}
	}
	for _, tool := range r.Tools() {
		for _, phrase := range []string{"operation requiring input matching", "returning a mcp result envelope", "source completeness", "producer authentication", "lsp_trace_v1_execute"} {
			if !strings.Contains(strings.ToLower(tool.Description), phrase) {
				t.Fatalf("ASSERT_DESCRIPTION_SELF_CONTAINED[%s]: missing %q in %q", tool.Name, phrase, tool.Description)
			}
		}
		if strings.Contains(strings.ToLower(tool.Description), "unknown|unknown") {
			t.Fatalf("ASSERT_DESCRIPTION_NO_UNKNOWN_PAIR[%s]", tool.Name)
		}
	}
}

func toString(v any) string { raw, _ := json.Marshal(v); return string(raw) }

func TestGuidanceUsesRegisteredSelectorAndRequiredAlternatives(t *testing.T) {
	description, ok := NewRegistryWithProfile(false, ToolProfileCompact).DescribeOperation("lsp_trace_v2_bounded_retained_analysis")
	if !ok {
		t.Fatal("ASSERT_GUIDANCE_ANALYTICS_DESCRIBABLE")
	}
	guidance := description["guidance"].(map[string]any)
	if !reflect.DeepEqual(guidance["selector_alternatives"], []string{"output_selector", "publication_selector"}) {
		t.Fatalf("ASSERT_GUIDANCE_SELECTORS_FROM_REGISTERED_SCHEMA: %#v", guidance)
	}
	if !reflect.DeepEqual(guidance["required_arguments"], []string{"operation", "filter", "max_work"}) {
		t.Fatalf("ASSERT_GUIDANCE_COMMON_REQUIRED_FROM_SCHEMA: %#v", guidance)
	}
	sets := guidance["required_argument_sets"].([][]string)
	if len(sets) != 2 || !reflect.DeepEqual(sets[0], []string{"input"}) || !reflect.DeepEqual(sets[1], []string{"publication_selector"}) {
		t.Fatalf("ASSERT_GUIDANCE_REQUIRED_ALTERNATIVES_FROM_SCHEMA: %#v", guidance)
	}
}

func TestPublicAnalyticsPresentationSchemaKeepsCarrierCoupling(t *testing.T) {
	for _, name := range []string{"lsp_trace_v2_bounded_retained_analysis", "lsp_trace_v2_bounded_retained_metrics", "lsp_trace_v2_bounded_retained_ranking"} {
		tool, ok := NewRegistryWithProfile(false, ToolProfileCompact).Resolve(name)
		if !ok {
			t.Fatal(name)
		}
		oneOf, ok := tool.PresentationInputSchema["oneOf"].([]any)
		if !ok || len(oneOf) != 2 {
			t.Fatalf("ASSERT_PRESENTATION_COMPACT_SELECTOR_COUPLING[%s]: %#v", name, tool.PresentationInputSchema)
		}
		for _, raw := range oneOf {
			required := raw.(map[string]any)["required"].([]any)
			if len(required) != 4 {
				t.Fatalf("ASSERT_PRESENTATION_COMPACT_SELECTOR_COUPLING[%s]: required=%v", name, required)
			}
		}
	}
}
