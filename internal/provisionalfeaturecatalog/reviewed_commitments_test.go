package provisionalfeaturecatalog

import (
	"context"
	"encoding/json"
	"slices"
	"testing"
	"time"
)

func TestReviewedMixedCommitments(t *testing.T) {
	w := NativeCatalogWireV3{Predecessor: "proposal", WithMembership: 1, WithoutMembership: 1, Groups: []NativeGroupV3{{Members: []string{"a"}}}}
	var rows []MixedDescriptionBinding
	var size uint64
	for _, id := range []string{"a", "b"} {
		trace, _ := json.Marshal(map[string]string{"LeadID": id})
		unit := NativeDigestV3(trace)
		ev := SelectedEvidenceV3{ID: id, HandoffID: NativeDigestV3([]byte(id)), OriginalInputID: unit, CheckpointID: unit, MixedTrace: trace}
		ev.Unit.ID = unit
		raw, _ := json.Marshal(ev)
		rows = append(rows, MixedDescriptionBinding{id, ev.HandoffID, NativeDigestV3(raw), len(raw)})
		w.Evidence = append(w.Evidence, ev)
		size += uint64(len(raw))
	}
	slices.Reverse(rows)
	raw, _ := json.Marshal(w)
	quote := ReviewedBindingQuote(uint64(len(raw)), size, 2)
	for _, arm := range []string{"exact", "one-short", "wrong-lead", "wrong-description", "wrong-length", "duplicate-input", "not-corrected"} {
		t.Run(arm, func(t *testing.T) {
			q := quote
			r := slices.Clone(rows)
			switch arm {
			case "one-short":
				q--
			case "wrong-lead":
				r[0].Lead = r[1].Lead
			case "wrong-description":
				r[0].DescriptionDigest = r[1].DescriptionDigest
			case "wrong-length":
				r[0].DescriptionBytes--
			case "duplicate-input":
				r[0].InputDigest = r[1].InputDigest
			}
			b, e := NewCallerBudgetV3(time.Now().Add(time.Minute), q)
			if e != nil {
				t.Fatal(e)
			}
			c := NativeCatalogV3{&nativeCatalogStateV3{raw: raw, wire: w, budget: b, corrected: arm != "not-corrected"}}
			flags, e := c.ReviewedMixedMembership(context.Background(), r)
			if arm == "exact" {
				if e != nil || !slices.Equal(flags, []bool{false, true}) {
					t.Fatal(flags, e)
				}
			} else if e == nil || flags != nil {
				t.Fatal("partial reconciliation escaped", flags)
			}
		})
	}
}
