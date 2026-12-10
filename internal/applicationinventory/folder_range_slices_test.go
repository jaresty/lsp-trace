//go:build darwin || linux

package applicationinventory

import (
	"slices"
	"testing"
)

func TestPlanCaptureSlices(t *testing.T) {
	for _, tc := range []struct {
		name string
		cap  uint64
		want []captureSlice
	}{
		{"fits", 40, []captureSlice{{3, 40}}},
		{"one short", 39, []captureSlice{{2, 32}, {3, 8}}},
		{"open alone", 16, []captureSlice{{0, 16}, {2, 16}, {3, 8}}},
		{"indivisible", 15, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := planCaptureSlices(2, 3, 16, 8, tc.cap)
			if !slices.Equal(got, tc.want) {
				t.Fatalf("slices %v want %v", got, tc.want)
			}
			if tc.want == nil {
				r, ok := err.(*RangeTransferByteRefusal)
				if !ok || r.Ordinal != 2 || r.Scope != "per_transfer" || r.ByteMetrics().Protected != 16 {
					t.Fatalf("refusal: %v", err)
				}
			} else if err != nil {
				t.Fatal(err)
			}
		})
	}
}
