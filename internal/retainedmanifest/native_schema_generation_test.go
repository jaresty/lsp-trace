package retainedmanifest_test

import (
	"bytes"
	"encoding/json"
	"flag"
	"lsp-trace/internal/acquisition"
	gp "lsp-trace/internal/graphprovenance"
	rm "lsp-trace/internal/retainedmanifest"
	"os"
	"reflect"
	"strings"
	"testing"
)

type object = map[string]any

var defs map[string]any
var raw = reflect.TypeFor[json.RawMessage]()

func schema(t reflect.Type) object {
	if t == reflect.TypeFor[acquisition.CompletionPolicy]() {
		return object{"const": string(acquisition.RequestScopeV1), "description": "Completion of requested work, including connection search. Depth boundaries are intentional; actual lost work is partial. Absence retains historical completion semantics; null is invalid."}
	}
	if t == reflect.TypeFor[acquisition.RootTraversalPolicy]() {
		return object{"const": string(acquisition.IndependentRootsV1), "description": "Current native trace and slice start requested directions independently at admitted roots. Absence preserves historical traversal; null is invalid."}
	}
	if t == raw {
		return object{}
	}
	if t.Kind() == reflect.Pointer {
		return object{"anyOf": []any{schema(t.Elem()), object{"type": "null"}}}
	}
	switch t.Kind() {
	case reflect.Bool:
		return object{"type": "boolean"}
	case reflect.String:
		return object{"type": "string"}
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return object{"type": "integer"}
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return object{"type": "integer", "minimum": 0}
	case reflect.Float32, reflect.Float64:
		return object{"type": "number"}
	case reflect.Interface:
		return object{}
	case reflect.Map:
		return object{"type": []string{"object", "null"}, "additionalProperties": schema(t.Elem())}
	case reflect.Slice, reflect.Array:
		if t.Elem().Kind() == reflect.Uint8 {
			return object{"type": []string{"string", "null"}, "contentEncoding": "base64"}
		}
		return object{"type": []string{"array", "null"}, "items": schema(t.Elem())}
	case reflect.Struct:
		key := strings.ReplaceAll(t.PkgPath(), "/", "_") + "_" + t.Name()
		if _, ok := defs[key]; !ok {
			defs[key] = object{}
			p := object{}
			required := []string{}
			for i := 0; i < t.NumField(); i++ {
				f := t.Field(i)
				if !f.IsExported() {
					continue
				}
				tag := strings.Split(f.Tag.Get("json"), ",")
				if tag[0] == "-" {
					continue
				}
				name := tag[0]
				if f.Anonymous && name == "" {
					inner := schema(f.Type)
					d := defs[strings.TrimPrefix(inner["$ref"].(string), "#/$defs/")].(object)
					for k, v := range d["properties"].(object) {
						p[k] = v
					}
					required = append(required, d["required"].([]string)...)
					continue
				}
				if name == "" {
					name = f.Name
				}
				p[name] = schema(f.Type)
				if !strings.Contains(f.Tag.Get("json"), ",omitempty") {
					required = append(required, name)
				}
			}
			defs[key] = object{"type": "object", "additionalProperties": false, "properties": p, "required": required}
			if t == reflect.TypeFor[acquisition.Request]() {
				defs[key].(object)["allOf"] = []any{
					object{"if": object{"required": []string{"root_traversal_policy"}}, "then": object{"properties": object{"mode": object{"const": string(acquisition.Slice)}}}},
					object{"if": object{"required": []string{"completion_policy"}}, "then": object{"required": []string{"root_traversal_policy"}, "properties": object{"mode": object{"const": string(acquisition.Slice)}, "root_traversal_policy": object{"const": string(acquisition.IndependentRootsV1)}}}},
				}
			}
		}
		return object{"$ref": "#/$defs/" + key}
	}
	panic(t.String())
}

var updateNativeSchemas = flag.Bool("update-native-schemas", false, "regenerate native record and manifest closed-DTO schemas")

func TestNativeSchemaDTOContracts(t *testing.T) {
	for _, entry := range []struct {
		name      string
		typ       reflect.Type
		field     string
		constants object
	}{
		{gp.NativeRecordFormat, reflect.TypeFor[gp.NativeRecord](), "format", object{"policy": gp.NativeRecordPolicy, "qualification": gp.NativeRecordQualification}},
		{rm.VersionV2, reflect.TypeFor[rm.ManifestV2](), "schema_version", object{"policy": rm.MixedPolicyV2, "authority": 0, "accepted": false}},
	} {
		defs = map[string]any{}
		top := schema(entry.typ)
		key := strings.TrimPrefix(top["$ref"].(string), "#/$defs/")
		properties := defs[key].(object)["properties"].(object)
		properties[entry.field] = object{"const": entry.name}
		for k, v := range entry.constants {
			properties[k] = object{"const": v}
		}
		top["$defs"] = defs
		top["$schema"] = "https://json-schema.org/draft/2020-12/schema"
		top["$id"] = "https://jaresty.github.io/lsp-trace/schemas/" + entry.name + ".schema.json"
		b, e := json.MarshalIndent(top, "", "  ")
		if e != nil {
			panic(e)
		}
		b = append(b, '\n')
		for _, prefix := range []string{"../schema/schemas/", "../../schema/schemas/"} {
			p := prefix + entry.name + ".schema.json"
			if *updateNativeSchemas {
				if e = os.WriteFile(p, b, 0644); e != nil {
					t.Fatal(e)
				}
			}
			got, e := os.ReadFile(p)
			if e != nil || !bytes.Equal(got, b) {
				t.Fatalf("native DTO schema drift %s: %v", p, e)
			}
		}
	}
}
