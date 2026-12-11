package main

import (
	"bytes"
	"encoding/json"
	"lsp-trace/internal/censusresult"
	"lsp-trace/sessionruntime"
	"testing"
)

func TestIndexedStderrCauseCLI(t *testing.T) {
	for _, tc := range []struct {
		condition, cause string
		valid            bool
	}{
		{"stderr_delivery_error", "", true}, {"stderr_delivery_error", "unknown", true},
		{"stderr_delivery_error", "reader_admission_denied", true}, {"stderr_delivery_error", "reader_closed", true},
		{"stderr_delivery_error", "arbitrary withheld text", false}, {"resources_not_closed", "reader_closed", false},
	} {
		d := sessionruntime.PrivateDiscoveryRefusal{Stage: sessionruntime.PrivateDiscoveryCleanup, CleanupUncertain: true}
		d.CleanupDiagnostic.FirstFailed = "child"
		d.CleanupDiagnostic.ChildCondition = tc.condition
		d.CleanupDiagnostic.StderrDeliveryCause = tc.cause
		if d.Valid() != tc.valid {
			t.Fatal("unexpected validation result")
		}
		if !tc.valid {
			continue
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
		if err != nil || got.Retry || got.PrivateDiscoveryRefusal == nil || *got.PrivateDiscoveryRefusal != d || bytes.Contains(raw, []byte(`"stderr_delivery_cause"`)) != (tc.cause != "") {
			t.Fatal("unexpected cause envelope")
		}
	}
}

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
			for _, field := range []string{`"shutdown_read"`, `"exit_write"`, `"early_stdin_close"`} {
				if bytes.Contains(raw, []byte(field)) {
					t.Fatalf("legacy or unrelated diagnostic contains %s", field)
				}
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
