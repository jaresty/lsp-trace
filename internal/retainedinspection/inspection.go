// Package retainedinspection owns the native reference inspection contract.
package retainedinspection

import "encoding/json"

func obj(p map[string]any, req ...string) map[string]any {
	if req == nil {
		req = []string{}
	}
	return map[string]any{"type": "object", "additionalProperties": false, "properties": p, "required": req}
}

func MixedArtifactEnvelopeSchema() []byte {
	id := MixedArtifactEnvelopeSchemaID
	s := obj(map[string]any{"envelope_version": map[string]any{"const": "1"}, "envelope_schema_id": map[string]any{"const": id}, "tool": map[string]any{"const": "lsp_trace_v1_inspect_hydrated"}, "request_id": map[string]any{"type": "string", "minLength": 1}, "outcome": map[string]any{"const": "COMPLETE"}, "operation_status": map[string]any{"const": "SUCCEEDED"}, "isError": map[string]any{"const": false}, "artifact_schema_id": map[string]any{"const": MixedProjectionSchemaID}, "content": map[string]any{"type": "string"}}, "envelope_version", "envelope_schema_id", "tool", "request_id", "outcome", "operation_status", "isError", "artifact_schema_id", "content")
	s["$schema"] = "https://json-schema.org/draft/2020-12/schema"
	s["$id"] = id
	b, _ := json.Marshal(s)
	return b
}

func MixedDomainErrorEnvelopeSchema() []byte {
	id := MixedDomainErrorEnvelopeSchemaID
	diag := map[string]any{"type": "array", "maxItems": 64, "items": map[string]any{"type": "string", "minLength": 1, "maxLength": 1024}}
	key := obj(map[string]any{"graph_subject_id": map[string]any{"type": "string", "minLength": 1, "maxLength": 1024}, "logical_source_id": map[string]any{"type": "string", "minLength": 1, "maxLength": 4096, "format": "uri"}}, "graph_subject_id", "logical_source_id")
	s := obj(map[string]any{"envelope_version": map[string]any{"const": "1"}, "envelope_schema_id": map[string]any{"const": id}, "tool": map[string]any{"const": "lsp_trace_v1_inspect_hydrated"}, "request_id": map[string]any{"type": "string", "minLength": 1}, "outcome": map[string]any{"const": "DOMAIN_ERROR"}, "operation_status": map[string]any{"const": "FAILED"}, "isError": map[string]any{"const": true}, "phase": map[string]any{"enum": []string{"DECODE", "INGRESS", "ADMIT", "SELECT", "RESOLVE", "PROJECT", "ASSEMBLE"}}, "state": map[string]any{"enum": []string{"INVALID_REQUEST", "PROJECTION_FAILED", "CANCELLED", "PARENT_MISSING", "PARENT_CORRUPT", "MANIFEST_MISMATCH", "ENTRY_MISSING", "UNAVAILABLE", "STORAGE_CLASS_MISMATCH", "CUSTODY_MISMATCH", "RESOLUTION_FAILED", "IDENTITY_MISMATCH", "MISSING", "CORRUPT", "WITHHELD", "COLLECTED", "LIMIT", "AMBIGUOUS_SOURCE_OBSERVATION"}}, "selection_key": key, "diagnostics": diag}, "envelope_version", "envelope_schema_id", "tool", "request_id", "outcome", "operation_status", "isError", "phase", "state")
	s["$schema"] = "https://json-schema.org/draft/2020-12/schema"
	s["$id"] = id
	b, _ := json.Marshal(s)
	return b
}
