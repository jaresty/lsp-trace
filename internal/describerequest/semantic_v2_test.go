package describerequest

import (
	"bytes"
	"strings"
	"testing"
)

func validSemanticV2() string {
	return `{
  "verdict": "COMPLETE",
  "target_role": "validates a bounded response",
  "consumer_need": {"status": "UNRESOLVED", "value": ""},
  "provided_behavior": {"value": "strictly validates semantic JSON", "consumer_relative": false},
  "boundary_contribution": "keeps model judgment separate from host identity",
  "limitations": ["consumer is unresolved"]
}`
}

func TestSemanticResponseV2StrictCanonicalization(t *testing.T) {
	_, canonical, err := ParseSemanticResponseV2([]byte(validSemanticV2()))
	if err != nil {
		t.Fatalf("ASSERT_V2_PRETTY_JSON_ACCEPTED: %v", err)
	}
	permuted := `{"limitations":["consumer is unresolved"],"boundary_contribution":"keeps model judgment separate from host identity","provided_behavior":{"consumer_relative":false,"value":"strictly validates semantic JSON"},"consumer_need":{"value":"","status":"UNRESOLVED"},"target_role":"validates a bounded response","verdict":"COMPLETE"}`
	_, canonical2, err := ParseSemanticResponseV2([]byte(permuted))
	if err != nil || !bytes.Equal(canonical, canonical2) {
		t.Fatalf("ASSERT_V2_PERMUTATION_INVARIANT: err=%v\n%s\n%s", err, canonical, canonical2)
	}
	validSuggestions := strings.Replace(validSemanticV2(), `"limitations":`, `"citation_suggestions":{"target_role":["C1"],"consumer_need":["UNRESOLVED_CUSTODY"],"provided_behavior":["C1"],"boundary_contribution":["C1"],"limitations":["PACKET_SCOPE"]},"limitations":`, 1)
	if _, _, err := ParseSemanticResponseV2([]byte(validSuggestions)); err != nil {
		t.Fatalf("ASSERT_V2_OPTIONAL_SUGGESTIONS_ACCEPTED: %v", err)
	}
	for name, raw := range map[string]string{
		"duplicate":            strings.Replace(validSemanticV2(), `"verdict":`, `"verdict":"COMPLETE","verdict":`, 1),
		"unknown":              strings.Replace(validSemanticV2(), `"verdict":`, `"nearest_outward_consumer":"invented","verdict":`, 1),
		"legacy citations":     strings.Replace(validSemanticV2(), `"verdict":`, `"citations":["C1"],"verdict":`, 1),
		"unknown suggestion":   strings.Replace(validSuggestions, `["C1"]`, `["INVENTED"]`, 1),
		"duplicate suggestion": strings.Replace(validSuggestions, `["C1"]`, `["C1","C1"]`, 1),
		"null suggestions":     strings.Replace(validSemanticV2(), `"limitations":`, `"citation_suggestions":null,"limitations":`, 1),
		"trailing":             validSemanticV2() + `{}`,
		"fence":                "```json\n" + validSemanticV2() + "\n```",
	} {
		if _, _, err := ParseSemanticResponseV2([]byte(raw)); err == nil {
			t.Errorf("ASSERT_V2_REJECT_%s", name)
		}
	}
}
