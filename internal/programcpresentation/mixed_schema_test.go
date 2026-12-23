package programcpresentation

import (
	"bytes"
	"encoding/json"
	"flag"
	"os"
	"reflect"
	"strings"
	"testing"
)

var updateMixedSchema = flag.Bool("update-mixed-presentation-schema", false, "regenerate the new mixed presentation schema from its closed DTO")

// The reflection guard pins every nested DTO field, including unknown-member
// rejection. Semantic correspondence remains ValidateJSON's replay obligation.
func TestMixedPresentationSchemaContract(t *testing.T) {
	var shape func(reflect.Type) map[string]any
	shape = func(typ reflect.Type) map[string]any {
		if typ == reflect.TypeOf(json.RawMessage{}) {
			return map[string]any{}
		}
		switch typ.Kind() {
		case reflect.Pointer:
			return map[string]any{"anyOf": []any{shape(typ.Elem()), map[string]any{"type": "null"}}}
		case reflect.String:
			return map[string]any{"type": "string"}
		case reflect.Bool:
			return map[string]any{"type": "boolean"}
		case reflect.Uint, reflect.Uint8, reflect.Uint32, reflect.Uint64:
			return map[string]any{"type": "integer", "minimum": 0}
		case reflect.Int, reflect.Int32, reflect.Int64:
			return map[string]any{"type": "integer"}
		case reflect.Float32, reflect.Float64:
			return map[string]any{"type": "number"}
		case reflect.Slice:
			if typ.Elem().Kind() == reflect.Uint8 {
				return map[string]any{"type": []string{"string", "null"}, "contentEncoding": "base64"}
			}
			return map[string]any{"type": []string{"array", "null"}, "items": shape(typ.Elem())}
		case reflect.Map:
			return map[string]any{"type": []string{"object", "null"}, "additionalProperties": shape(typ.Elem())}
		case reflect.Struct:
			properties := map[string]any{}
			required := []string{}
			for i := 0; i < typ.NumField(); i++ {
				f := typ.Field(i)
				if !f.IsExported() {
					continue
				}
				parts := strings.Split(f.Tag.Get("json"), ",")
				name := parts[0]
				if name == "-" {
					continue
				}
				if f.Anonymous && name == "" {
					embedded := shape(f.Type)
					for k, v := range embedded["properties"].(map[string]any) {
						properties[k] = v
					}
					required = append(required, embedded["required"].([]string)...)
					continue
				}
				if name == "" {
					name = f.Name
				}
				properties[name] = shape(f.Type)
				if !strings.Contains(f.Tag.Get("json"), "omitempty") {
					required = append(required, name)
				}
			}
			return map[string]any{"type": "object", "additionalProperties": false, "properties": properties, "required": required}
		default:
			t.Fatalf("unsupported schema field %v", typ)
			return nil
		}
	}
	document := shape(reflect.TypeOf(MixedArtifact{}))
	document["$schema"] = "https://json-schema.org/draft/2020-12/schema"
	document["$id"] = "https://jaresty.github.io/lsp-trace/schemas/" + MixedVersion + ".schema.json"
	properties := document["properties"].(map[string]any)
	properties["schema_version"] = map[string]any{"const": MixedVersion}
	properties["authority"] = map[string]any{"const": Authority}
	properties["disclaimer"] = map[string]any{"const": Disclaimer}
	properties["cross_seed_stability"] = map[string]any{"const": Stability}
	result := properties["result"].(map[string]any)["properties"].(map[string]any)
	for key, value := range map[string]any{"Version": "lsp-trace.structural-grouping-result.v1", "Status": "PROVISIONAL", "Completeness": "UNKNOWN", "Absence": "PROHIBITED", "SourceCeiling": "ANALYZED_VERSION_UNVERIFIED", "Authority": 0, "Accepted": false} {
		result[key] = map[string]any{"const": value}
	}
	raw, err := json.MarshalIndent(document, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	raw = append(raw, '\n')
	path := "../schema/schemas/" + MixedVersion + ".schema.json"
	if *updateMixedSchema {
		if err := os.WriteFile(path, raw, 0644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile("../../schema/schemas/"+MixedVersion+".schema.json", raw, 0644); err != nil {
			t.Fatal(err)
		}
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(raw, got) {
		t.Fatal("mixed schema differs from closed DTO: regenerate explicitly")
	}
}
