package censusacquisition

import (
	"bytes"
	"encoding/json"
	"reflect"
	"testing"

	jsonschema "github.com/santhosh-tekuri/jsonschema/v6"
	"lsp-trace/internal/acquisition"
)

func TestFrozenMixedSchemasExcludeNativeRootPolicy(t *testing.T) {
	for _, version := range []string{MixedCollectionVersion, MixedCollectionVersionV2, MixedCollectionVersionV3, MixedCollectionVersionV4} {
		t.Run(version, func(t *testing.T) {
			// The owner verifies the original schema pin before returning bytes.
			raw, _, err := MixedCollectionSchemaForVersion(version)
			if err != nil {
				t.Fatal(err)
			}
			if bytes.Contains(raw, []byte("root_traversal_policy")) || bytes.Contains(raw, []byte("completion_policy")) {
				t.Fatal("native policy leaked into frozen collection schema")
			}
			requestSchema, err := mixedTypeSchemaVersion(reflect.TypeOf(acquisition.Request{}), version != MixedCollectionVersion, version == MixedCollectionVersionV3 || version == MixedCollectionVersionV4, version == MixedCollectionVersionV4)
			if err != nil {
				t.Fatal(err)
			}
			schemaBytes, err := json.Marshal(requestSchema)
			if err != nil {
				t.Fatal(err)
			}
			var schemaValue any
			if err = json.Unmarshal(schemaBytes, &schemaValue); err != nil {
				t.Fatal(err)
			}
			compiler := jsonschema.NewCompiler()
			if err = compiler.AddResource("urn:frozen-request", schemaValue); err != nil {
				t.Fatal(err)
			}
			compiled, err := compiler.Compile("urn:frozen-request")
			if err != nil {
				t.Fatal(err)
			}
			for _, policy := range []acquisition.CompletionPolicy{"", acquisition.RequestScopeV1} {
				encoded, err := json.Marshal(acquisition.Request{CompletionPolicy: policy, Limits: acquisition.Limits{MaxRequests: new(0)}})
				if err != nil {
					t.Fatal(err)
				}
				var value any
				if err = json.Unmarshal(encoded, &value); err != nil {
					t.Fatal(err)
				}
				err = compiled.Validate(value)
				if (err == nil) != (policy == "") {
					t.Fatalf("frozen request policy=%q err=%v", policy, err)
				}
			}
		})
	}
}
