package provisionalfeaturecatalog

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// Exercise the display-only projection boundary. The public bare-command test
// separately establishes that only a sealed live successor reaches the store.
func TestProposalProjectionRequiresPaidBound(t *testing.T) {
	w := NativeCatalogWireV3{Revision: "proposal", Predecessor: "base", Actor: "caller", Reason: "proposal reason", Groups: []NativeGroupV3{{ID: "g", Label: strings.Repeat("<", 128), Reason: "belongs together", Members: []string{"item-a", "item-b"}}}, Evidence: []SelectedEvidenceV3{{ID: "not-a-group-field", Record: json.RawMessage(`{"large_evidence":"excluded"}`)}}}
	const upper = 4096
	for _, tc := range []struct {
		name  string
		limit int
		grant uint64
		pass  bool
	}{{"exact-budget", upper, 4*upper + 4096, true}, {"one-byte-short", upper, 4*upper + 4096 - 1, false}, {"underquoted-fields", 1, 4100, false}} {
		t.Run(tc.name, func(t *testing.T) {
			b, e := NewCallerBudgetV3(time.Now().Add(time.Minute), tc.grant)
			if e != nil {
				t.Fatal(e)
			}
			c := NativeCatalogV3{&nativeCatalogStateV3{budget: b, wire: w}}
			raw, e := c.ProposalProjectionBytes(context.Background(), tc.limit)
			if !tc.pass {
				if e == nil || len(raw) != 0 {
					t.Fatal("unpaid projection escaped")
				}
				return
			}
			var v ProposalProjectionV3
			if e != nil || DecodeNativeV3(raw, &v) != nil || v.Revision != w.Revision || len(v.Groups) != 1 || v.Groups[0].Label != w.Groups[0].Label || len(v.Groups[0].Members) != 2 || strings.Contains(string(raw), "large_evidence") {
				t.Fatal("not a bounded group projection", e)
			}
		})
	}
}
