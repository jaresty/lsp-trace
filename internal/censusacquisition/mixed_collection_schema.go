package censusacquisition

import (
	"bytes"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"sync"

	jsonschema "github.com/santhosh-tekuri/jsonschema/v6"
	ac "lsp-trace/internal/acquisition"
)

// Each version has its own frozen schema pin. Unsupported/interface/RawMessage
// fields fail schema construction; lexical bytes remain base64 strings.
type mixedSchemaState struct {
	once     sync.Once
	raw      []byte
	compiled *jsonschema.Schema
	err      error
}

var mixedSchemas = map[string]*mixedSchemaState{
	MixedCollectionVersion:   {},
	MixedCollectionVersionV2: {},
	MixedCollectionVersionV3: {},
	MixedCollectionVersionV4: {},
}

func MixedCollectionSchema() ([]byte, string) {
	raw, digest, _ := MixedCollectionSchemaForVersion(MixedCollectionVersion)
	return raw, digest
}

// MixedCollectionSchemaForVersion leaves the V1 request shape and pin intact.
func MixedCollectionSchemaForVersion(version string) ([]byte, string, error) {
	s := loadMixedSchemaVersion(version)
	if s == nil {
		return nil, "", fmt.Errorf("unknown mixed collection version")
	}
	return bytes.Clone(s.raw), rawDigest(s.raw), s.err
}
func loadMixedSchemaVersion(version string) *mixedSchemaState {
	s := mixedSchemas[version]
	if s == nil {
		return nil
	}
	s.once.Do(func() {
		schema, err := mixedTypeSchemaVersion(reflect.TypeOf(MixedCollection{}), version != MixedCollectionVersion, version == MixedCollectionVersionV3 || version == MixedCollectionVersionV4, version == MixedCollectionVersionV4)
		if err != nil {
			s.err = err
			return
		}
		top := schema.(map[string]any)
		top["$schema"] = "https://json-schema.org/draft/2020-12/schema"
		top["$id"] = version
		s.raw, s.err = json.Marshal(top)
		if s.err != nil {
			return
		}
		pin := MixedCollectionSchemaSHA256
		if version == MixedCollectionVersionV2 {
			pin = MixedCollectionSchemaV2SHA256
		}
		if version == MixedCollectionVersionV3 {
			pin = MixedCollectionSchemaV3SHA256
		}
		if version == MixedCollectionVersionV4 {
			pin = MixedCollectionSchemaV4SHA256
		}
		if rawDigest(s.raw) != pin {
			s.err = fmt.Errorf("mixed DTO schema changed without version review: %s %s", version, rawDigest(s.raw))
			return
		}
		doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(s.raw))
		if err != nil {
			s.err = err
			return
		}
		compiler := jsonschema.NewCompiler()
		if err = compiler.AddResource(version, doc); err != nil {
			s.err = err
			return
		}
		s.compiled, s.err = compiler.Compile(version)
	})
	return s
}
func mixedTypeSchema(t reflect.Type) (any, error) { return mixedTypeSchemaVersion(t, false) }
func mixedTypeSchemaVersion(t reflect.Type, identity bool, reached ...bool) (any, error) {
	withReached := len(reached) > 0 && reached[0]
	withBoundary := len(reached) > 1 && reached[1]
	if t == reflect.TypeOf(json.RawMessage{}) {
		return nil, fmt.Errorf("RawMessage forbidden in mixed wire DTO")
	}
	nullable := func(s any) any { return map[string]any{"anyOf": []any{s, map[string]any{"type": "null"}}} }
	switch t.Kind() {
	case reflect.Pointer:
		s, e := mixedTypeSchemaVersion(t.Elem(), identity, withReached, withBoundary)
		return nullable(s), e
	case reflect.Struct:
		props := map[string]any{}
		required := []string{}
		for i := 0; i < t.NumField(); i++ {
			f := t.Field(i)
			// These existing collection versions predate native independent roots.
			// Keep their exact schemas/pins and reject the new field rather than
			// silently changing the meaning of historical collections.
			if t == reflect.TypeOf(ac.Request{}) && (f.Name == "RootTraversalPolicy" || f.Name == "CompletionPolicy") {
				continue
			}
			// Frozen V1 excludes exactly the new opt-in field, not all optional fields.
			if !identity && t == reflect.TypeOf(ac.Request{}) && f.Name == "SelfResolutionPolicy" {
				continue
			}
			if !withReached && t == reflect.TypeOf(MixedCollection{}) && f.Name == "ReachedSources" {
				continue
			}
			if !withBoundary && ((t == reflect.TypeOf(MixedCollection{}) && (f.Name == "ScopePolicy" || f.Name == "SourceBoundaries")) || (t == reflect.TypeOf(MixedBatch{}) && f.Name == "SourceBoundaries")) {
				continue
			}
			if f.PkgPath != "" {
				continue
			}
			// All existing portable carriers froze this field as a required
			// integer. The live coordinator's later optional pointer must not
			// silently change those schemas or their admission policy.
			if t == reflect.TypeOf(ac.Limits{}) && f.Name == "MaxRequests" {
				props["max_requests"] = map[string]any{"type": "integer"}
				required = append(required, "max_requests")
				continue
			}
			tag := strings.Split(f.Tag.Get("json"), ",")
			name := tag[0]
			if name == "-" {
				continue
			}
			if name == "" {
				name = f.Name
			}
			if f.Anonymous {
				return nil, fmt.Errorf("embedded wire field %s", f.Name)
			}
			s, e := mixedTypeSchemaVersion(f.Type, identity, withReached, withBoundary)
			if e != nil {
				return nil, e
			}
			props[name] = s
			optional := false
			for _, opt := range tag[1:] {
				if opt == "omitempty" {
					optional = true
				}
			}
			if !optional {
				required = append(required, name)
			}
		}
		return map[string]any{"type": "object", "properties": props, "required": required, "additionalProperties": false}, nil
	case reflect.Slice:
		if t.Elem().Kind() == reflect.Uint8 {
			return nullable(map[string]any{"type": "string", "contentEncoding": "base64"}), nil
		}
		s, e := mixedTypeSchemaVersion(t.Elem(), identity, withReached, withBoundary)
		return nullable(map[string]any{"type": "array", "items": s}), e
	case reflect.String:
		return map[string]any{"type": "string"}, nil
	case reflect.Bool:
		return map[string]any{"type": "boolean"}, nil
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return map[string]any{"type": "integer"}, nil
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return map[string]any{"type": "integer", "minimum": 0}, nil
	default:
		return nil, fmt.Errorf("non-closed mixed wire type %s", t)
	}
}
func validateMixedSchema(raw []byte) error {
	var header struct {
		Version string `json:"version"`
	}
	if err := json.Unmarshal(raw, &header); err != nil {
		return err
	}
	s := loadMixedSchemaVersion(header.Version)
	if s == nil {
		return fmt.Errorf("unknown mixed collection version")
	}
	if s.err != nil {
		return s.err
	}
	value, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
	if err != nil {
		return err
	}
	return s.compiled.Validate(value)
}
