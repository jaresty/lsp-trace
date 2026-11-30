package sessionruntime

import (
	"bytes"
	"encoding/json"
	"errors"
	"reflect"
	"testing"
)

// Test-only observation of calls to the unchanged production field decoder.
// The callback forwards its error unchanged; it cannot grant readiness.
type repair83ObservedEncoding struct {
	privateInitializationEncoding
	calls []string
}

func (e *repair83ObservedEncoding) UnmarshalJSON(raw []byte) error {
	e.calls = append(e.calls, string(raw))
	return e.privateInitializationEncoding.UnmarshalJSON(raw)
}

// Go1.27's encoding/json uses the v2 engine with DefaultOptionsV1. Unlike the
// earlier engine's custom-method early return, it continues after a field type
// error while retaining that error. Provenance describes the last field actually
// visited, not whether the complete initialize response is admissible.
func TestRepair83LegacyJSONCallbackProvenance(t *testing.T) {
	for _, tc := range []struct {
		name, raw  string
		calls      []string
		value      privateInitializationEncoding
		encoding   PrivateDiscoveryEncoding
		origin     PrivateDiscoveryEncodingOrigin
		errorValue string
		syntax     bool
	}{
		{
			name: "invalid-then-valid", raw: `{"capabilities":{"positionEncoding":4,"positionEncoding":"utf-8"}}`,
			calls: []string{"4", `"utf-8"`}, value: privateInitializationEncoding{Value: "utf-8", Present: true},
			encoding: PrivateEncodingUTF8, origin: PrivateEncodingAdvertised, errorValue: "number",
		},
		{
			name: "valid-then-invalid", raw: `{"capabilities":{"positionEncoding":"utf-8","positionEncoding":4}}`,
			calls: []string{`"utf-8"`, "4"}, value: privateInitializationEncoding{Value: "utf-8", Present: true, Invalid: true},
			encoding: PrivateEncodingUnsupported, origin: PrivateEncodingInvalidField, errorValue: "number",
		},
		{
			name: "invalid-then-null", raw: `{"capabilities":{"positionEncoding":4,"positionEncoding":null}}`,
			calls: []string{"4", "null"}, value: privateInitializationEncoding{Present: true, Invalid: true},
			encoding: PrivateEncodingUnsupported, origin: PrivateEncodingInvalidField, errorValue: "number",
		},
		{
			name: "first-error-retained", raw: `{"capabilities":{"positionEncoding":4,"positionEncoding":true,"positionEncoding":"utf-32"}}`,
			calls: []string{"4", "true", `"utf-32"`}, value: privateInitializationEncoding{Value: "utf-32", Present: true},
			encoding: PrivateEncodingUTF32, origin: PrivateEncodingAdvertised, errorValue: "number",
		},
		{
			name: "null-then-valid", raw: `{"capabilities":{"positionEncoding":null,"positionEncoding":"utf-8"}}`,
			calls: []string{"null", `"utf-8"`}, value: privateInitializationEncoding{Value: "utf-8", Present: true},
			encoding: PrivateEncodingUTF8, origin: PrivateEncodingAdvertised,
		},
		{
			name: "valid-then-null", raw: `{"capabilities":{"positionEncoding":"utf-8","positionEncoding":null}}`,
			calls: []string{`"utf-8"`, "null"}, value: privateInitializationEncoding{Value: "utf-8", Present: true, Invalid: true},
			encoding: PrivateEncodingUnsupported, origin: PrivateEncodingInvalidField,
		},
		{
			name: "valid-then-valid", raw: `{"capabilities":{"positionEncoding":"utf-16","positionEncoding":"utf-32"}}`,
			calls: []string{`"utf-16"`, `"utf-32"`}, value: privateInitializationEncoding{Value: "utf-32", Present: true},
			encoding: PrivateEncodingUTF32, origin: PrivateEncodingAdvertised,
		},
		{
			name: "syntax-before-callbacks", raw: `{"capabilities":{"positionEncoding":"utf-8"},`,
			encoding: PrivateEncodingUnknown, origin: PrivateEncodingOriginUnknown, syntax: true,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw := []byte(tc.raw)
			original := append([]byte(nil), raw...)
			var observed struct {
				Capabilities struct {
					PositionEncoding repair83ObservedEncoding `json:"positionEncoding"`
				} `json:"capabilities"`
			}
			observedErr := json.Unmarshal(raw, &observed)
			field := observed.Capabilities.PositionEncoding
			if !reflect.DeepEqual(field.calls, tc.calls) || field.privateInitializationEncoding != tc.value {
				t.Fatalf("REPAIR83_CALLBACKS calls=%q field=%+v", field.calls, field.privateInitializationEncoding)
			}
			w, _, _ := discoveryWindow(nil)
			if !w.prepayResponseFacts() {
				t.Fatal("prepay")
			}
			initialized, err := decodePrivateInitialization(raw, w)
			without, withoutErr := decodePrivateInitialization(raw, nil)
			if (err != nil) != (tc.errorValue != "" || tc.syntax) || !reflect.DeepEqual(err, observedErr) || !reflect.DeepEqual(err, withoutErr) || !reflect.DeepEqual(err, repair83OriginalDecode(raw)) || !reflect.DeepEqual(initialized, without) {
				t.Fatalf("REPAIR83_CALLBACK_ERROR_PRESERVED actual=%v observed=%v", err, observedErr)
			}
			if tc.errorValue != "" {
				var typeErr *json.UnmarshalTypeError
				if !errors.As(err, &typeErr) || typeErr.Value != tc.errorValue || typeErr.Type != reflect.TypeOf("") {
					t.Fatalf("REPAIR83_FIRST_TYPE_ERROR %v", err)
				}
			}
			if tc.syntax {
				var syntaxErr *json.SyntaxError
				if !errors.As(err, &syntaxErr) {
					t.Fatalf("REPAIR83_SYNTAX_ERROR %v", err)
				}
			}
			if initialized.Capabilities.PositionEncoding != tc.value {
				t.Fatalf("REPAIR83_CALLBACK_FIELD %+v", initialized.Capabilities.PositionEncoding)
			}
			got := w.responseFactsSnapshot()
			if !got.Valid() || got.Context.Encoding != tc.encoding || got.Context.EncodingOrigin != tc.origin {
				t.Fatalf("REPAIR83_CALLBACK_PROVENANCE %+v", got.Context)
			}
			if !bytes.Equal(raw, original) {
				t.Fatal("REPAIR83_INPUT_MUTATED")
			}
			encoded, marshalErr := json.Marshal(got)
			if marshalErr != nil || bytes.Contains(encoded, []byte("positionEncoding")) || bytes.Contains(encoded, []byte("utf-8")) || bytes.Contains(encoded, []byte("utf-32")) {
				t.Fatal("REPAIR83_CALLBACK_SNAPSHOT_PRIVACY", marshalErr)
			}
		})
	}
}
