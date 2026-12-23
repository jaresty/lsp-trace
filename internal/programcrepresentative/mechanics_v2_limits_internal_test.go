package programcrepresentative

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestMechanicsV2AdapterContractGolden(t *testing.T) {
	contract, err := newAdapterContractV2("fixture-version")
	if err != nil {
		t.Fatal(err)
	}
	canonical, err := json.Marshal(contract)
	if err != nil {
		t.Fatal(err)
	}
	// The adapter now binds the versioned upstream multiplex algorithm identity.
	const wantIdentity = "sha256:a1a16deed3e3017838d7696f8c80c59b77b6ddaf0c02fda15dc05d8138bf204a"
	const wantSHA256 = "sha256:fe600afe6c6077caf133083d1aaad8d363dab720b0afbb6d17283c5f5a072703"
	const wantLength = 1599
	if contract.SchemaVersion != AdapterContractSchemaVersionV2 || contract.Authority != 0 || contract.Accepted || contract.Identity != wantIdentity || rawDigest(canonical) != wantSHA256 || len(canonical) != wantLength {
		t.Fatalf("ASSERT_MECHANICS_V2_ADAPTER_CONTRACT_GOLDEN identity=%s sha256=%s length=%d canonical=%s", contract.Identity, rawDigest(canonical), len(canonical), canonical)
	}
}

func TestMechanicsV2SourceLimitsInclusiveAndPlusOne(t *testing.T) {
	if err := validateSourceLimitsV2(MaxSeedGroupsV2, MaxMembershipsV2, MaxMembershipsPerGroupV2, MaxGroupOccurrencesV2, MaxSumGroupOccurrencesV2); err != nil {
		t.Fatalf("ASSERT_MECHANICS_V2_ALL_SOURCE_LIMITS_EQUALITY err=%v", err)
	}
	tests := []struct {
		name                                                             string
		seedGroups, memberships, perGroup, perOccurrence, sumOccurrences int
	}{
		{"seed-groups", MaxSeedGroupsV2 + 1, 0, 0, 0, 0},
		{"memberships", 0, MaxMembershipsV2 + 1, 0, 0, 0},
		{"memberships-per-group", 0, 0, MaxMembershipsPerGroupV2 + 1, 0, 0},
		{"group-occurrences", 0, 0, 0, MaxGroupOccurrencesV2 + 1, 0},
		{"sum-group-occurrences", 0, 0, 0, 0, MaxSumGroupOccurrencesV2 + 1},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if err := validateSourceLimitsV2(tc.seedGroups, tc.memberships, tc.perGroup, tc.perOccurrence, tc.sumOccurrences); err == nil {
				t.Fatal("ASSERT_MECHANICS_V2_SOURCE_LIMIT_PLUS_ONE")
			}
		})
	}
}

func TestMechanicsV2StringLimitInclusiveAndPlusOne(t *testing.T) {
	if !validateStringCapV2(strings.Repeat("x", MaxStringBytesV2)) {
		t.Fatal("ASSERT_MECHANICS_V2_STRING_LIMIT_EQUALITY")
	}
	if validateStringCapV2(strings.Repeat("x", MaxStringBytesV2+1)) {
		t.Fatal("ASSERT_MECHANICS_V2_STRING_LIMIT_PLUS_ONE")
	}
}
