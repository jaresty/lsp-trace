package censusacquisition

import (
	"bytes"
	"testing"
)

func TestFrozenMixedSchemasExcludeNativeRootPolicy(t *testing.T) {
	for _, version := range []string{MixedCollectionVersion, MixedCollectionVersionV2, MixedCollectionVersionV3, MixedCollectionVersionV4} {
		t.Run(version, func(t *testing.T) {
			// The owner verifies the original schema pin before returning bytes.
			raw, _, err := MixedCollectionSchemaForVersion(version)
			if err != nil {
				t.Fatal(err)
			}
			if bytes.Contains(raw, []byte("root_traversal_policy")) {
				t.Fatal("native policy leaked into frozen collection schema")
			}
		})
	}
}
