package structure

import "testing"

func TestRepairProjectionDuplicateOrder(t *testing.T) {
	for _, tc := range []struct {
		name, site string
		deny       bool
	}{
		{"malformed-start-duplicate-end", `{"start":null,"end":{"line":1,"line":2,"character":6}}`, true},
		{"bad-coordinate-duplicate-end", `{"start":{"line":null,"character":5},"end":{"line":1,"character":5,"character":6}}`, true},
		{"reverse", `{"end":null,"start":{"line":1,"line":2,"character":5}}`, true},
		{"local-only", `{"start":null,"end":{"line":1,"character":6}}`, false},
		{"opaque", `{"start":null,"end":{"line":1,"character":6,"extension":{"line":1,"line":2}}}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d, ref, _, _ := projectionFixture(t, projectionOptions{malformedSite: tc.site})
			out := captureDerived(t, d, ref, CaptureRequest{})
			a, b := captureNamed(t, out, "a"), captureNamed(t, out, "b")
			mass := 0
			for _, u := range out.Units {
				if u.Kind == "call-site" && u.From == a.Subject && u.To == b.Subject {
					mass += u.Mass
				}
			}
			if tc.deny && mass != 0 {
				t.Fatalf("P2 forbidden sibling mass survives masked duplicate: %d", mass)
			}
			if !tc.deny && mass == 0 {
				t.Fatal("local malformed site or opaque extension revoked valid sibling")
			}
		})
	}
	for _, fault := range []string{"wrapper", "endpoint"} {
		t.Run(fault, func(t *testing.T) {
			d, ref, _, _ := projectionFixture(t, projectionOptions{callFault: fault})
			out := captureDerived(t, d, ref, CaptureRequest{})
			a := captureNamed(t, out, "a")
			for _, u := range out.Units {
				if u.Kind == "call-site" && u.From == a.Subject && u.Mass != 0 {
					t.Fatal("global wrapper/endpoint duplicate retained mass", fault, u.Mass)
				}
			}
		})
	}
}
