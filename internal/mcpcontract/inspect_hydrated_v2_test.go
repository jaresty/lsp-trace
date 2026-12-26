package mcpcontract

import (
	"bytes"
	"encoding/json"
	"testing"

	"lsp-trace/internal/operation"
	ri "lsp-trace/internal/retainedinspection"
)

func TestHydratedNativeComposition(t *testing.T) {
	base, err := LoadManifest()
	if err != nil {
		t.Fatal(err)
	}
	original, _ := json.Marshal(base)
	composed := WithHydratedInspection(WithRetainedCalls(base))
	count := 0
	for _, tool := range composed.Tools {
		if tool.Name != HydratedTool {
			continue
		}
		count++
		if tool.InputSchemaID != ri.InputSchemaV4ID {
			t.Fatal("native input not advertised")
		}
		if len(tool.ArtifactSchemaIDs) != 1 || tool.ArtifactSchemaIDs[0] != ri.MixedProjectionSchemaID {
			t.Fatal("non-native artifact advertised", tool.ArtifactSchemaIDs)
		}
		for _, id := range []string{ri.MixedArtifactEnvelopeSchemaID, ri.MixedDomainErrorEnvelopeSchemaID} {
			if !containsString(tool.EnvelopeSchemaIDs, id) {
				t.Fatal("missing native envelope", id)
			}
			if _, err := SchemaJSON(id); err != nil {
				t.Fatal(err)
			}
		}
	}
	if count != 1 {
		t.Fatal("registration count", count)
	}
	after, _ := json.Marshal(base)
	if !bytes.Equal(original, after) {
		t.Fatal("composition mutated base manifest")
	}
	for _, s := range composed.Schemas {
		for _, family := range []string{"input-inspect-hydrated.v2", "input-inspect-hydrated.v3", "envelope-inspect-hydrated-artifact.v2", "envelope-inspect-hydrated-artifact.v3", "envelope-inspect-hydrated-domain-error.v2"} {
			if s.Family == family {
				t.Fatal("retired schema registered", family)
			}
		}
	}
}

func TestHydratedNativeSchemaJSONValidatesEnvelopes(t *testing.T) {
	artifact := []byte(`{"envelope_version":"1","envelope_schema_id":"` + ri.MixedArtifactEnvelopeSchemaID + `","tool":"` + HydratedTool + `","request_id":"r","outcome":"COMPLETE","operation_status":"SUCCEEDED","isError":false,"artifact_schema_id":"` + ri.MixedProjectionSchemaID + `","content":"{}"}`)
	domain := []byte(`{"envelope_version":"1","envelope_schema_id":"` + ri.MixedDomainErrorEnvelopeSchemaID + `","tool":"` + HydratedTool + `","request_id":"r","outcome":"DOMAIN_ERROR","operation_status":"FAILED","isError":true,"phase":"RESOLVE","state":"MISSING"}`)
	for _, tc := range []struct {
		id  string
		raw []byte
	}{{ri.MixedArtifactEnvelopeSchemaID, artifact}, {ri.MixedDomainErrorEnvelopeSchemaID, domain}} {
		if err := ValidateJSON(tc.id, tc.raw); err != nil {
			t.Fatal(err)
		}
		bad := bytes.Replace(tc.raw, []byte(`"tool":"`+HydratedTool+`"`), []byte(`"tool":"wrong"`), 1)
		if err := ValidateJSON(tc.id, bad); err == nil {
			t.Fatal("wrong tool accepted")
		}
	}
}

func TestOperationValidatorRequiresNativeInspection(t *testing.T) {
	validator, err := NewOperationInputValidator()
	if err != nil {
		t.Fatal(err)
	}
	native := json.RawMessage(`{"mode":"MIXED_REFERENCE_PROJECTION","manifest":"{}","validation":"METADATA","body":"OMIT","selections":[]}`)
	if err := validator.ValidateOperationInput(operation.InspectHydrated, native); err != nil {
		t.Fatal(err)
	}
	for _, input := range []json.RawMessage{json.RawMessage(`{"input":"{}","node_ids":["node"]}`), json.RawMessage(`{"mode":"RETAINED_SOURCE_PROJECTION","retained_source_evidence":{"inline_snapshot_v2":"{}"}}`)} {
		if err := validator.ValidateOperationInput(operation.InspectHydrated, input); err == nil {
			t.Fatal("retired inspection input admitted", string(input))
		}
	}
}

func containsString(values []string, want string) bool {
	for _, v := range values {
		if v == want {
			return true
		}
	}
	return false
}
