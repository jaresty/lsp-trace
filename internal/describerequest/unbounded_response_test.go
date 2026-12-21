package describerequest

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestSemanticResponseUnbounded(t *testing.T) {
	raw := []byte(`{"verdict":"COMPLETE","target_role":"` + strings.Repeat("x", 65537) + `","consumer_need":{"status":"UNRESOLVED","value":""},"provided_behavior":{"value":"declares a function","consumer_relative":false},"boundary_contribution":"source observation","limitations":["a","b","c","d","e","f","g","h","i"]}`)
	if _, _, err := ParseSemanticResponseV2(raw); err == nil {
		t.Fatal("bounded witness did not exceed old limit")
	}
	got, canonical, err := ParseSemanticResponseV2Unbounded(raw)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.TargetRole) != 65537 || len(got.Limitations) != 9 || !json.Valid(canonical) {
		t.Fatal("semantic content truncated")
	}
	for _, bad := range [][]byte{[]byte(`{}`), []byte(strings.Replace(string(raw), `"COMPLETE"`, `"UNKNOWN"`, 1)), []byte(strings.Replace(string(raw), `"value":"declares a function"`, `"value":""`, 1))} {
		if _, _, err := ParseSemanticResponseV2Unbounded(bad); err == nil {
			t.Fatal("invalid semantic answer accepted")
		}
	}
}
