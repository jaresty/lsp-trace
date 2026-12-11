package main

import (
	"bytes"
	"encoding/json"
	"lsp-trace/internal/censusresult"
	"lsp-trace/sessionruntime"
	"testing"
)

func TestIndexedChildConditionCLI(t *testing.T) {
	for _, tc := range []struct{ first, condition string }{{"child", ""}, {"child", "reap_incomplete"}, {"child", "resources_not_closed"}, {"child", "observed_survivor"}, {"indexed_stop", "session_unretired"}, {"indexed_stop", "unavailable"}} {
		t.Run(tc.first+"/"+tc.condition, func(t *testing.T) {
			d := sessionruntime.PrivateDiscoveryRefusal{Stage: sessionruntime.PrivateDiscoveryCleanup, CleanupUncertain: true}
			input := map[string]string{"first_failed": tc.first}
			if tc.condition != "" {
				input["child_condition"] = tc.condition
			}
			p, err := json.Marshal(input)
			if err != nil {
				t.Fatal(err)
			}
			if err = json.Unmarshal(p, &d.CleanupDiagnostic); err != nil {
				t.Fatal(err)
			}
			out, err := censusInventoryDiscoveryDiagnostic(d)
			if err != nil {
				t.Fatal(err)
			}
			raw, err := marshalCensusCLIDiagnostic(out)
			if err != nil {
				t.Fatal(err)
			}
			got, err := censusresult.DecodeDiagnostic(raw)
			if err != nil || got.Retry || got.Stage != censusresult.StageDiscovery || got.PrivateDiscoveryRefusal == nil || *got.PrivateDiscoveryRefusal != d {
				t.Fatal("changed diagnostic envelope", err)
			}
			if tc.condition == "" {
				if bytes.Contains(raw, []byte(`"child_condition"`)) {
					t.Fatal("legacy condition not omitted")
				}
			} else if !bytes.Contains(raw, []byte(`"child_condition":"`+tc.condition+`"`)) {
				t.Fatal("missing bounded child condition")
			}
		})
	}
}
