package sessionruntime

import (
	"context"
	"testing"
)

func TestPrivateDiscoverySiteAccounting(t *testing.T) {
	for _, tc := range []struct {
		name       string
		site, want PrivateDiscoverySite
		work       bool
	}{
		{"slice", PrivateDiscoverySlicePreDispatch, PrivateDiscoverySlicePreDispatch, false},
		{"decode", PrivateDiscoverySemanticDecode, PrivateDiscoverySemanticDecode, false},
		{"unrelated currency", PrivateDiscoverySlicePreDispatch, 0, true},
		{"unmarked", 0, 0, false},
		{"unrecognized", 255, 0, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := &privateDiscoveryWindow{ctx: context.Background()}
			field, currency := &w.remaining.RetainedBytes, PrivateDiscoveryRetainedBytes
			if tc.work {
				field, currency = &w.remaining.Work, PrivateDiscoveryWork
			}
			*field = 1
			if w.spendAt(tc.site, field, 2) || *field != 1 {
				t.Fatal("incorrect reservation")
			}
			w.spendAt(PrivateDiscoverySemanticDecode, &w.remaining.RetainedBytes, 3)
			got, ok := PrivateDiscoveryRefusalFromError(w.refusalError(PrivateDiscoveryCleanup, true))
			want := PrivateDiscoveryRefusal{Site: tc.want, Stage: PrivateDiscoveryAccounting, Currency: currency, Requested: 2, Remaining: 1, AmountsAvailable: true, CleanupUncertain: true}
			if !ok || got != want {
				t.Fatalf("got %+v; want %+v", got, want)
			}
		})
	}
}
