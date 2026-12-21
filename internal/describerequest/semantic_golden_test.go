package describerequest

import (
	"bytes"
	"errors"
	"strings"
	"testing"
)

// These cases pin the existing parser contract, including JSON's replacement
// behavior for invalid UTF-8. Inventory must validate its original bytes first.
func TestSemanticResponseGolden(t *testing.T) {
	base := validSemanticV2()
	replace := func(old, new string) []byte { return []byte(strings.Replace(base, old, new, 1)) }
	cases := []struct {
		name string
		raw  []byte
		want error
	}{
		{"complete", []byte(base), nil},
		{"abstained", replace("COMPLETE", "ABSTAINED"), nil},
		{"resolved", replace(`"status": "UNRESOLVED", "value": ""`, `"status": "RESOLVED", "value": "caller"`), nil},
		{"unicode", replace("validates a bounded response", "雪 — café"), nil},
		{"invalid_utf8_json_replacement", replace("validates a bounded response", string([]byte{0xff})), nil},
		{"empty", nil, ErrSemanticSyntaxV2},
		{"bom", append([]byte{0xef, 0xbb, 0xbf}, []byte(base)...), ErrSemanticSyntaxV2},
		{"trailing", []byte(base + "{}"), ErrSemanticSyntaxV2},
		{"nested_duplicate", replace(`"status":`, `"status":"RESOLVED","status":`), ErrSemanticSyntaxV2},
		{"escaped_duplicate", replace(`"status":`, `"sta\u0074us":"RESOLVED","status":`), ErrSemanticSyntaxV2},
		{"missing", replace(`"verdict": "COMPLETE",`, ``), ErrSemanticSchemaV2},
		{"unknown_nested", replace(`"consumer_relative": false`, `"consumer_relative": false,"invented":true`), ErrSemanticSchemaV2},
		{"number_overflow", replace(`"verdict": "COMPLETE"`, `"verdict": 1e999`), ErrSemanticSyntaxV2},
		{"type", replace(`"verdict": "COMPLETE"`, `"verdict": 1`), ErrSemanticValueV2},
		{"verdict", replace("COMPLETE", "UNKNOWN"), ErrSemanticValueV2},
		{"status", replace("UNRESOLVED", "UNKNOWN"), ErrSemanticValueV2},
		{"unresolved_value", replace(`"value": ""`, `"value": "invented"`), ErrSemanticValueV2},
		{"null_limits", replace(`["consumer is unresolved"]`, `null`), ErrSemanticValueV2},
	}
	for _, parse := range []struct {
		name string
		fn   func([]byte) (SemanticResponseV2, []byte, error)
	}{{"bounded", ParseSemanticResponseV2}, {"unbounded", ParseSemanticResponseV2Unbounded}} {
		for _, tc := range cases {
			t.Run(parse.name+"/"+tc.name, func(t *testing.T) {
				original := bytes.Clone(tc.raw)
				semantic, canonical, err := parse.fn(tc.raw)
				if !errors.Is(err, tc.want) {
					t.Fatalf("got %v, want %v", err, tc.want)
				}
				if !bytes.Equal(tc.raw, original) {
					t.Fatal("parser mutated original bytes")
				}
				if err == nil {
					again, encoded, err := parse.fn(canonical)
					if err != nil || !bytes.Equal(encoded, canonical) || again.TargetRole != semantic.TargetRole {
						t.Fatal("canonical semantic round trip changed", err)
					}
				}
			})
		}
	}
}

func TestSemanticResponseQuotaModes(t *testing.T) {
	for _, tc := range []struct{ name, old, replacement string }{
		{"field_bytes", "validates a bounded response", strings.Repeat("x", 4097)},
		{"limitation_count", `["consumer is unresolved"]`, `["a","b","c","d","e","f","g","h","i"]`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw := []byte(strings.Replace(validSemanticV2(), tc.old, tc.replacement, 1))
			if _, _, err := ParseSemanticResponseV2(raw); !errors.Is(err, ErrSemanticValueV2) {
				t.Fatal("bounded quota", err)
			}
			if _, _, err := ParseSemanticResponseV2Unbounded(raw); err != nil {
				t.Fatal("unbounded semantic", err)
			}
		})
	}
}
