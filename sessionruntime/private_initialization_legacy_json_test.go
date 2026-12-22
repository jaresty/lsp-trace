package sessionruntime

import (
	"bytes"
	"encoding/json"
	"errors"
	"reflect"
	"testing"
)

// Test-only observation forwards the unchanged readiness field decoder's error.
type repair83ObservedEncoding struct {
	privateInitializationEncoding
	calls []string
}

func (e *repair83ObservedEncoding) UnmarshalJSON(raw []byte) error {
	e.calls = append(e.calls, string(raw))
	return e.privateInitializationEncoding.UnmarshalJSON(raw)
}

// JSON v1 on the current Go engine continues after a field type error while
// retaining the first error. Last-field observation is not readiness acceptance.
func TestRepair83LegacyJSONCallbackProvenance(t *testing.T) {
	for _, tc := range []struct {
		name, raw  string
		calls      []string
		value      privateInitializationEncoding
		errorValue string
		syntax     bool
	}{
		{"invalid-then-valid", `{"capabilities":{"positionEncoding":4,"positionEncoding":"utf-8"}}`, []string{"4", `"utf-8"`}, privateInitializationEncoding{Value: "utf-8", Present: true}, "number", false},
		{"valid-then-invalid", `{"capabilities":{"positionEncoding":"utf-8","positionEncoding":4}}`, []string{`"utf-8"`, "4"}, privateInitializationEncoding{Value: "utf-8", Present: true, Invalid: true}, "number", false},
		{"invalid-then-null", `{"capabilities":{"positionEncoding":4,"positionEncoding":null}}`, []string{"4", "null"}, privateInitializationEncoding{Present: true, Invalid: true}, "number", false},
		{"first-error-retained", `{"capabilities":{"positionEncoding":4,"positionEncoding":true,"positionEncoding":"utf-32"}}`, []string{"4", "true", `"utf-32"`}, privateInitializationEncoding{Value: "utf-32", Present: true}, "number", false},
		{"null-then-valid", `{"capabilities":{"positionEncoding":null,"positionEncoding":"utf-8"}}`, []string{"null", `"utf-8"`}, privateInitializationEncoding{Value: "utf-8", Present: true}, "", false},
		{"valid-then-null", `{"capabilities":{"positionEncoding":"utf-8","positionEncoding":null}}`, []string{`"utf-8"`, "null"}, privateInitializationEncoding{Value: "utf-8", Present: true, Invalid: true}, "", false},
		{"valid-then-valid", `{"capabilities":{"positionEncoding":"utf-16","positionEncoding":"utf-32"}}`, []string{`"utf-16"`, `"utf-32"`}, privateInitializationEncoding{Value: "utf-32", Present: true}, "", false},
		{"syntax-before-callbacks", `{"capabilities":{"positionEncoding":"utf-8"},`, nil, privateInitializationEncoding{}, "", true},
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
				t.Fatalf("CALLBACKS: calls=%q field=%+v", field.calls, field.privateInitializationEncoding)
			}
			initialized, err := decodeInitialization(raw)
			if (err != nil) != (tc.errorValue != "" || tc.syntax) || !reflect.DeepEqual(err, observedErr) {
				t.Fatalf("CALLBACK_ERROR: actual=%v observed=%v", err, observedErr)
			}
			if tc.errorValue != "" {
				var typeErr *json.UnmarshalTypeError
				if !errors.As(err, &typeErr) || typeErr.Value != tc.errorValue || typeErr.Type != reflect.TypeOf("") {
					t.Fatalf("FIRST_TYPE_ERROR: %v", err)
				}
			}
			if tc.syntax {
				var syntaxErr *json.SyntaxError
				if !errors.As(err, &syntaxErr) {
					t.Fatalf("SYNTAX_ERROR: %v", err)
				}
			}
			if initialized.Capabilities.PositionEncoding != tc.value {
				t.Fatalf("CALLBACK_FIELD: %+v", initialized.Capabilities.PositionEncoding)
			}
			if !bytes.Equal(raw, original) {
				t.Fatal("INPUT_MUTATED")
			}
		})
	}
}
