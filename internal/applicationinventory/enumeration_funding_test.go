//go:build darwin || linux

package applicationinventory

import (
	"lsp-trace/internal/scopejob"
	"math"
	"testing"
)

func TestEnumerationFundingQuoteBoundaries(t *testing.T) {
	for _, policy := range []string{enumerationResourcePolicy, selectionResourcePolicy, operationFundingPolicy} {
		used := uint64(17)
		for claims := 0; claims < 2; claims++ {
			want := used + scopejob.BatchBytes
			if claims == 0 {
				want += enumerationFixed
			}
			got, ok := enumerationCharge(policy, claims, used, &want)
			if !ok || got != want {
				t.Fatalf("%s claim %d got %d,%v want %d", policy, claims, got, ok, want)
			}
			used = got
		}
	}
	for _, v := range []string{enumerationResourcePolicy, selectionResourcePolicy} {
		if _, ok := enumerationCharge(v, enumerationMaxBatches, 0, nil); ok {
			t.Errorf("legacy claim count bypass: %s", v)
		}
		if _, ok := enumerationCharge(v, 1, durableRunLimit-scopejob.BatchBytes+1, nil); ok {
			t.Errorf("legacy byte limit bypass: %s", v)
		}
	}
	zero := uint64(0)
	if _, ok := enumerationCharge(operationFundingPolicy, 0, 1, &zero); ok {
		t.Error("spent exceeds explicit zero ceiling")
	}
	if _, ok := enumerationCharge(operationFundingPolicy, -1, 0, nil); ok {
		t.Error("negative claim count")
	}
}

func TestEnumerationFundingThirdClaim(t *testing.T) {
	const used uint64 = 62437520 // retained ordinary baseline, after two committed claims
	const exact = used + scopejob.BatchBytes
	short, fit := uint64(exact-1), uint64(exact)
	for _, tc := range []struct {
		name, version string
		used          uint64
		limit         *uint64
		want          bool
	}{
		{"new-default", "lsp-trace.inventory-enumeration-resource.v3", used, nil, true},
		{"historical-selection", selectionResourcePolicy, used, nil, false},
		{"historical-plain", enumerationResourcePolicy, used, nil, false},
		{"explicit-short", "lsp-trace.inventory-enumeration-resource.v3", used, &short, false},
		{"explicit-fit", "lsp-trace.inventory-enumeration-resource.v3", used, &fit, true},
		{"overflow", "lsp-trace.inventory-enumeration-resource.v3", math.MaxUint64, nil, false},
		{"unknown", "unknown", used, nil, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			total, got := enumerationCharge(tc.version, 2, tc.used, tc.limit)
			if got && total != exact {
				t.Errorf("cumulative charge=%d want=%d", total, exact)
			}
			if got != tc.want {
				t.Errorf("third-claim funded=%t want=%t", got, tc.want)
			}
		})
	}
}
