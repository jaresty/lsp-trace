package censusacquisition

import "testing"

func TestInventoryNativeSchemaPins(t *testing.T) {
	for _, version := range []string{MixedCollectionVersion, MixedCollectionVersionV2, MixedCollectionVersionV3, MixedCollectionVersionV4} {
		if _, _, err := MixedCollectionSchemaForVersion(version); err != nil {
			t.Errorf("%s: %v", version, err)
		}
	}
}
