package mcpcontract

import (
	"bytes"
	"encoding/json"
	hi "lsp-trace/internal/hydratedinspection"
	"testing"
)

func TestHydratedContractAdditive(t *testing.T) {
	historical, err := LoadManifest()
	if err != nil {
		t.Fatal(err)
	}
	before, _ := json.Marshal(historical)
	previous := WithRetainedCalls(historical)
	hydrated := WithHydratedInspection(previous)
	exportedV2 := WithRetainedCallsV2Export(hydrated)
	runtime := WithRetainedCallsV2Verifier(exportedV2)
	after, _ := json.Marshal(historical)
	if !bytes.Equal(before, after) || len(historical.Tools) != 13 || len(previous.Tools) != 18 || len(hydrated.Tools) != 19 || len(exportedV2.Tools) != 20 || len(runtime.Tools) != 21 {
		t.Fatalf("PUBLIC_ADDITIVE_CONTRACT FAIL: historical=%d previous=%d hydrated=%d exported_v2=%d runtime=%d", len(historical.Tools), len(previous.Tools), len(hydrated.Tools), len(exportedV2.Tools), len(runtime.Tools))
	}
	assertCurrentRetainedComposition(t, previous, nil)
	assertCurrentRetainedComposition(t, hydrated, map[string]string{
		"lsp_trace_v1_inspect_hydrated": "input-inspect-hydrated.v4.schema.json",
	})
	assertCurrentRetainedComposition(t, exportedV2, map[string]string{
		"lsp_trace_v1_inspect_hydrated":      "input-inspect-hydrated.v4.schema.json",
		"lsp_trace_v2_export_retained_calls": "input-export-retained-calls.v2.schema.json",
	})
	assertCurrentRetainedComposition(t, runtime, map[string]string{
		"lsp_trace_v1_inspect_hydrated":      "input-inspect-hydrated.v4.schema.json",
		"lsp_trace_v2_export_retained_calls": "input-export-retained-calls.v2.schema.json",
		"lsp_trace_v2_verify_retained_calls": "input-verify-retained-calls.v2.schema.json",
	})
	for _, id := range []string{hi.InputSchemaID, hi.SchemaID, HydratedEnvelopeID("https://jaresty.github.io/lsp-trace/mcp/schemas/envelope-artifact.v1.schema.json"), HydratedEnvelopeID("https://jaresty.github.io/lsp-trace/mcp/schemas/envelope-domain-error.v1.schema.json")} {
		if _, err := SchemaJSON(id); err != nil {
			t.Fatal(err)
		}
	}
	if err := ValidateJSON(hi.InputSchemaID, []byte(`{"input":"{}","node_ids":["unknown"],"include_bodies":false}`)); err != nil {
		t.Fatal(err)
	}
	for _, raw := range []string{`{"input":{},"node_ids":[]}`, `{"input":"{}","position_encoding":"guess"}`, `{"input":"{}","core_policy":{"max_work":1.5}}`, `{"input":"{}","output_selector":"no-publication"}`} {
		if err := ValidateJSON(hi.InputSchemaID, []byte(raw)); err == nil {
			t.Fatal("PUBLIC_ADDITIVE_CONTRACT FAIL: loose input")
		}
	}
	for _, raw := range []string{
		`{"publication_selector":{"selector":"g.selector.json","artifact_digest":"sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","artifact_byte_length":2097152,"artifact_schema_id":"https://jaresty.github.io/lsp-trace/schemas/lsp-trace.graph-provenance.v1.schema.json","publication_mechanism":"atomic_no_replace_with_verified_generation","generation":"g-aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","verification_selector":"g.selector.json"},"node_ids":["unknown"]}`,
		`{"content_addressed_artifact":{"id":"sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","artifact_byte_length":2097152,"artifact_schema_id":"https://jaresty.github.io/lsp-trace/schemas/lsp-trace.graph-provenance.v1.schema.json","generation":"g-aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"},"node_ids":["unknown"]}`,
	} {
		if err := ValidateJSON(hi.InputSchemaID, []byte(raw)); err != nil {
			t.Fatalf("PUBLIC_HYDRATION_CARRIER_SCHEMA FAIL: %v", err)
		}
	}
	for _, raw := range []string{
		`{"input":"{}","content_addressed_artifact":{"id":"sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","artifact_byte_length":2,"artifact_schema_id":"x","generation":"g-x"}}`,
		`{"private_path":"/secret"}`,
		`{"publication_selector":{"selector":"x"}}`,
	} {
		if err := ValidateJSON(hi.InputSchemaID, []byte(raw)); err == nil {
			t.Fatalf("PUBLIC_HYDRATION_CARRIER_SCHEMA FAIL: accepted %s", raw)
		}
	}
	t.Log("PUBLIC_ADDITIVE_CONTRACT PASS: historical=13 previous=18 hydrated=19 exported_v2=20 runtime=21; closed hydration carriers")
}
