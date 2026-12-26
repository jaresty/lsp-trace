package schema_test

import (
	"bytes"
	"encoding/json"
	"testing"
	"time"

	"lsp-trace/internal/acquisition"
	"lsp-trace/internal/schema"

	jsonschema "github.com/santhosh-tekuri/jsonschema/v6"
)

// Compile the actual embedded request definition, not a copied test schema.
// The controlled MCP planned-batch test separately exercises the full carrier.
func TestProvenanceV2IntentPolicySchema(t *testing.T) {
	raw, err := schema.BytesFor(schema.FamilyGraphProvenance, "v2")
	if err != nil {
		t.Fatal(err)
	}
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	compiler := jsonschema.NewCompiler()
	const resource = "https://jaresty.github.io/lsp-trace/schemas/lsp-trace.graph-provenance.v2.schema.json"
	if err := compiler.AddResource(resource, doc); err != nil {
		t.Fatal(err)
	}
	compiled, err := compiler.Compile(resource + "#/$defs/request")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name       string
		completion acquisition.CompletionPolicy
		traversal  acquisition.RootTraversalPolicy
	}{
		{"census", acquisition.CensusEvidenceV1, acquisition.CensusFrontiersV1},
		{"trace", acquisition.RequestScopeV1, acquisition.IndependentRootsV1},
		// Completion and traversal are independently versioned. The shared
		// validator also permits conservative evidence on independent roots.
		{"independent-evidence", acquisition.CensusEvidenceV1, acquisition.IndependentRootsV1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			q := acquisition.Request{Mode: acquisition.Slice, CompletionPolicy: tc.completion, RootTraversalPolicy: tc.traversal,
				Context: acquisition.AcquisitionContext{ID: "fixture", SessionID: "fixture", Generation: 1, PositionEncoding: "utf-16"},
				Root:    acquisition.Target{ID: "root", Locator: acquisition.Locator{URI: "file:///fixture.go", Symbol: "Root"}},
				Limits:  acquisition.Limits{Timeout: time.Second, RequestTimeout: time.Second, MaxResponseBytes: 1024, MaxMessages: 4}}
			encoded, err := json.Marshal(q)
			if err != nil {
				t.Fatal(err)
			}
			var request map[string]any
			if err := json.Unmarshal(encoded, &request); err != nil {
				t.Fatal(err)
			}
			if err := compiled.Validate(request); err != nil {
				t.Fatalf("valid explicit intent: %v", err)
			}
			if err := acquisition.ValidateIntentPolicies(q); err != nil {
				t.Fatalf("valid shared intent: %v", err)
			}
			for _, field := range []string{"completion_policy", "root_traversal_policy"} {
				for _, bad := range []struct {
					name    string
					value   any
					missing bool
				}{
					{"missing", nil, true}, {"unknown", "UNKNOWN_POLICY", false},
					{"number", 1, false}, {"empty", "", false}, {"null", nil, false},
				} {
					t.Run(field+"/"+bad.name, func(t *testing.T) {
						mutated := make(map[string]any, len(request))
						for k, v := range request {
							mutated[k] = v
						}
						if bad.missing {
							delete(mutated, field)
						} else {
							mutated[field] = bad.value
						}
						if err := compiled.Validate(mutated); err == nil {
							t.Fatalf("invalid %s accepted: %v", field, bad)
						}
					})
				}
			}
			request["unrecognized_intent"] = true
			if err := compiled.Validate(request); err == nil {
				t.Fatal("request closure weakened")
			}
		})
	}
}

func TestProvenanceIntentSemanticPolicyPairs(t *testing.T) {
	for _, q := range []acquisition.Request{
		{Mode: acquisition.Slice, CompletionPolicy: acquisition.RequestScopeV1, RootTraversalPolicy: acquisition.CensusFrontiersV1},
		{Mode: acquisition.Incoming, CompletionPolicy: acquisition.RequestScopeV1, RootTraversalPolicy: acquisition.IndependentRootsV1},
		{Mode: acquisition.Slice, CompletionPolicy: acquisition.CensusEvidenceV1},
		{Mode: acquisition.Slice, RootTraversalPolicy: acquisition.CensusFrontiersV1},
		{Mode: acquisition.Slice, CompletionPolicy: "UNKNOWN", RootTraversalPolicy: acquisition.CensusFrontiersV1},
		{Mode: acquisition.Slice, CompletionPolicy: acquisition.CensusEvidenceV1, RootTraversalPolicy: "UNKNOWN"},
	} {
		if err := acquisition.ValidateIntentPolicies(q); err == nil {
			t.Fatalf("invalid semantic policy admitted: %+v", q)
		}
	}
}
