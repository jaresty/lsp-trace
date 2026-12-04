//go:build darwin || linux

package inventorysuccessor

import (
	"context"
	"encoding/json"
	"os"
	"testing"
)

// Captured from the second native reservation's ReservationBefore, not
// synthesized by a test-side issuer. Pure replay only: no grant is reusable.
func TestMixedAdmissionPredecessor(t *testing.T) {
	raw, err := os.ReadFile("testdata/mixed-first-admission-v1/predecessor.json")
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name   string
		change func(*inventoryParentViewV1, map[string]json.RawMessage)
	}{
		{"exact", nil},
		{"stale frozen predecessor", func(h *inventoryParentViewV1, _ map[string]json.RawMessage) {
			h.MixedAdmission.Claim.Parent = h.MixedAdmission.Claim.NativeParent
		}},
		{"foreign run", func(h *inventoryParentViewV1, _ map[string]json.RawMessage) { h.MixedAdmission.Claim.RunID = "other" }},
		{"reprice stage", func(h *inventoryParentViewV1, _ map[string]json.RawMessage) { h.MixedAdmission.Claim.H++ }},
		{"drop paid vector", func(h *inventoryParentViewV1, _ map[string]json.RawMessage) { h.MixedAdmission.Claim.Allocation[0]-- }},
		{"switch admission", func(h *inventoryParentViewV1, _ map[string]json.RawMessage) {
			h.MixedAdmission.Admission = h.MixedAdmission.Claim.Prefix
		}},
		{"alter admission bytes", func(h *inventoryParentViewV1, _ map[string]json.RawMessage) { h.MixedAdmission.Record[0] ^= 1 }},
		{"wrong cursor", func(_ *inventoryParentViewV1, f map[string]json.RawMessage) {
			var a retainedProgressV1
			_ = json.Unmarshal(f["Acquisition"], &a)
			a.Next.Member++
			f["Acquisition"], _ = json.Marshal(a)
		}},
		{"repeat debit", func(h *inventoryParentViewV1, f map[string]json.RawMessage) {
			f["Used"], _ = json.Marshal(h.Used + h.MixedAdmission.Claim.H)
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h, f, err := inventoryParentDecodeV1(raw)
			if err != nil || h.MixedAdmission == nil {
				t.Fatal("invalid fixture", err)
			}
			if tc.change != nil {
				tc.change(&h, f)
				f["MixedAdmission"], _ = json.Marshal(h.MixedAdmission)
			}
			if got := h.MixedAdmission.predecessor(context.Background(), h, f); got != (tc.change == nil) {
				t.Fatalf("predecessor accepted=%v", got)
			}
		})
	}
}
