package captureset

import (
	sort "sort"
)

const MaxTargets = 10000

const MaxResources = 10000

type LedgerEntry struct {
	Ordinal     int    `json:"ordinal"`
	Identity    string `json:"identity"`
	Disposition string `json:"disposition"`
}

type Ledger struct {
	Denominator int           `json:"denominator"`
	Entries     []LedgerEntry `json:"entries"`
}

type Target struct {
	CensusOrdinal         int    `json:"census_ordinal"`
	CanonicalSeedV2       string `json:"canonical_seed_v2"`
	CanonicalSeedV2SHA256 string `json:"canonical_seed_v2_sha256"`
}

// OrderTargets returns a canonical copy without mutating its input.
func OrderTargets(targets []Target) []Target {
	ordered := append([]Target(nil), targets...)
	sort.SliceStable(ordered, func(i, j int) bool {
		if ordered[i].CanonicalSeedV2 != ordered[j].CanonicalSeedV2 {
			return ordered[i].CanonicalSeedV2 < ordered[j].CanonicalSeedV2
		}
		return ordered[i].CensusOrdinal < ordered[j].CensusOrdinal
	})
	return ordered
}
