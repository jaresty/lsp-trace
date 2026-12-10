package applicationinventory

import (
	"slices"
	"testing"
)

func TestFixtureFundingBoundary(t *testing.T) {
	// Frozen issuer stage vector; undo only the old ordinary envelope charge.
	const legacy = 24 << 10
	stages := []uint64{2267436, 2267688, 2267688, 2267702, 2267709, 2267709, 2267709, 7870570, 6205401, 27333490, 8595232}
	base := slices.Clone(stages)
	base[9] = base[9] - ordinaryV1ProjectionQuote(legacy) - 4*legacy + 6*localInventoryBytes
	base[10] = base[10] - ordinaryV1ResultQuote(legacy) + 8*localInventoryBytes
	t.Logf("pre-ordinary stages=%v defaultStep=%d durableCeiling=%d localCeiling=%d", base, durableStepLimit, durableRunLimit, localInventoryBytes)
	for _, tc := range []struct {
		name   string
		upper  int
		accept bool
	}{
		{"legacy", legacy, true}, {"lower-bound-not-issuance", 31889, true},
		{"local-ceiling", localInventoryBytes, true}, {"one-byte-over", localInventoryBytes + 1, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := durableCompletionPlan{PortableDiscovery: true, Stages: slices.Clone(base)}
			err := p.fundOrdinaryV1(tc.upper)
			if !tc.accept {
				if err == nil || p.OrdinaryV1Upper != 0 || !slices.Equal(p.Stages, base) {
					t.Fatalf("out-of-envelope funding mutated plan: %v %+v", err, p)
				}
				t.Logf("funding refused upper=%d with no plan mutation", tc.upper)
				return
			}
			if err != nil {
				t.Fatalf("bounded funding rejected upper=%d: %v", tc.upper, err)
			}
			delta := uint64(tc.upper - legacy)
			if p.OrdinaryV1Upper != tc.upper || !slices.Equal(p.Stages[:9], stages[:9]) || p.Stages[9] != stages[9]+14*delta || p.Stages[10] != stages[10]+8*delta {
				t.Fatalf("funding stage mismatch %v", p.Stages)
			}
			var total uint64
			for _, n := range p.Stages {
				total += n
			}
			t.Logf("funding accepted upper=%d stages=%v Reviewer=%d Result=%d stageSum=%d", tc.upper, p.Stages, p.Stages[9], p.Stages[10], total)
		})
	}
}
