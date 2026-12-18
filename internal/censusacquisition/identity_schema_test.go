package censusacquisition

import "testing"

func TestIdentitySchemaVersions(t *testing.T) {
	for _, version := range []string{MixedCollectionVersion, MixedCollectionVersionV2} {
		_, digest, err := MixedCollectionSchemaForVersion(version)
		if err != nil {
			t.Errorf("ASSERT_SCHEMA_VERSION %s %s: %v", version, digest, err)
		} else {
			t.Log("ASSERT_SCHEMA_VERSION: pass", version, digest)
		}
	}
	if _, _, err := MixedCollectionSchemaForVersion("unknown"); err == nil {
		t.Fatal("unknown schema accepted")
	}
}
