package retainedinspection

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	jsonschema "github.com/santhosh-tekuri/jsonschema/v6"
)

func raw(v any) []byte { b, _ := json.Marshal(v); return b }
func clone(t *testing.T, v map[string]any) map[string]any {
	t.Helper()
	var out map[string]any
	if err := json.Unmarshal(raw(v), &out); err != nil {
		t.Fatal(err)
	}
	return out
}
func acceptsSchema(t *testing.T, schema []byte, value any) bool {
	t.Helper()
	var meta map[string]any
	if err := json.Unmarshal(schema, &meta); err != nil {
		t.Fatal(err)
	}
	id := meta["$id"].(string)
	c := jsonschema.NewCompiler()
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(schema))
	if err == nil {
		err = c.AddResource(id, doc)
	}
	if err != nil {
		t.Fatal(err)
	}
	s, err := c.Compile(id)
	if err != nil {
		t.Fatal(err)
	}
	d, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw(value)))
	return err == nil && s.Validate(d) == nil
}

func TestNativeInputSchemaAndDecoder(t *testing.T) {
	valid := `{"mode":"MIXED_REFERENCE_PROJECTION","manifest":"{}","validation":"METADATA","body":"OMIT","selections":[]}`
	if err := ValidateInputJSONV4([]byte(valid)); err != nil {
		t.Fatal(err)
	}
	if _, err := DecodeMixed([]byte(valid)); err != nil {
		t.Fatal(err)
	}
	for _, legacy := range []string{
		`{"input":"{}"}`,
		`{"input":"{}","page":true,"cursor":"e30"}`,
		`{"mode":"RETAINED_SOURCE_PROJECTION","retained_source_evidence":{"inline_snapshot_v2":"{}"},"selection":{"target":{"graph_subject_id":"n","logical_source_id":"file:///a.go"},"selections":[{"graph_subject_id":"n","logical_source_id":"file:///a.go"}]},"projection":{"body":"OMIT","privacy_policy_id":"sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","limits":{"max_source_bytes":1,"max_ranges":1,"max_objects":1,"max_work":1,"max_response_bytes":1}},"resolve_limits":{"max_distinct_objects":1,"max_unique_source_bytes":1,"max_logical_selections":1}}`,
	} {
		if err := ValidateInputJSONV4([]byte(legacy)); err == nil {
			t.Fatal("obsolete schema alternative accepted", legacy)
		}
		if _, err := DecodeMixed([]byte(legacy)); err == nil {
			t.Fatal("obsolete request decoded", legacy)
		}
	}
	for _, bad := range []string{
		strings.Replace(valid, `"OMIT"`, `"INCLUDE"`, 1),
		strings.Replace(valid, `"selections":[]`, `"selections":null`, 1),
		strings.Replace(valid, `"selections":[]`, `"selections":[],"limits":{"max_source_bytes":0}`, 1),
		strings.Replace(valid, `"selections":[]`, `"selections":[],"input":"{}"`, 1),
	} {
		if err := ValidateInputJSONV4([]byte(bad)); err == nil {
			t.Fatal("invalid native schema input accepted", bad)
		}
		if _, err := DecodeMixed([]byte(bad)); err == nil {
			t.Fatal("invalid native input decoded", bad)
		}
	}
	if _, err := DecodeMixed([]byte(strings.Replace(valid, `"body":"OMIT"`, `"body":"OMIT","body":"OMIT"`, 1))); err == nil {
		t.Fatal("duplicate accepted")
	}
}

func TestEnvelopeConventionsAndClosure(t *testing.T) {
	artifact := map[string]any{"envelope_version": "1", "envelope_schema_id": MixedArtifactEnvelopeSchemaID, "tool": "lsp_trace_v1_inspect_hydrated", "request_id": "r", "outcome": "COMPLETE", "operation_status": "SUCCEEDED", "isError": false, "artifact_schema_id": MixedProjectionSchemaID, "content": "{}"}
	if !acceptsSchema(t, MixedArtifactEnvelopeSchema(), artifact) {
		t.Fatal("valid artifact envelope rejected")
	}
	for _, mutate := range []func(map[string]any){func(v map[string]any) { v["content"] = map[string]any{} }, func(v map[string]any) { v["artifact_schema_id"] = "wrong" }, func(v map[string]any) { v["tool"] = "other" }, func(v map[string]any) { v["operation"] = 41 }} {
		v := clone(t, artifact)
		mutate(v)
		if acceptsSchema(t, MixedArtifactEnvelopeSchema(), v) {
			t.Fatal("invalid artifact accepted", v)
		}
	}
	domain := map[string]any{"envelope_version": "1", "envelope_schema_id": MixedDomainErrorEnvelopeSchemaID, "tool": "lsp_trace_v1_inspect_hydrated", "request_id": "r", "outcome": "DOMAIN_ERROR", "operation_status": "FAILED", "isError": true, "phase": "RESOLVE", "state": "MISSING", "diagnostics": []any{"safe"}}
	if !acceptsSchema(t, MixedDomainErrorEnvelopeSchema(), domain) {
		t.Fatal("valid domain error rejected")
	}
	for _, mutate := range []func(map[string]any){func(v map[string]any) { v["outcome"] = "COMPLETE" }, func(v map[string]any) { v["phase"] = "OTHER" }, func(v map[string]any) { v["state"] = "SOURCE_OBJECT_MISSING" }, func(v map[string]any) { v["path"] = "/secret" }, func(v map[string]any) { v["selector"] = "secret" }, func(v map[string]any) { v["diagnostics"] = []any{strings.Repeat("x", 1025)} }, func(v map[string]any) { v["operation"] = 41 }} {
		v := clone(t, domain)
		mutate(v)
		if acceptsSchema(t, MixedDomainErrorEnvelopeSchema(), v) {
			t.Fatal("invalid error accepted", v)
		}
	}
}
