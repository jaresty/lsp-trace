package retainedprojection

import (
	"crypto/sha256"
	"encoding/hex"
	"testing"

	gp "lsp-trace/internal/graphprovenance"
	"lsp-trace/internal/publication"
	ri "lsp-trace/internal/retainedinspection"
	rm "lsp-trace/internal/retainedmanifest"
	nativefixture "lsp-trace/internal/retainedprojectiontestfixture"
)

// Native acquisition and capture belong to the shared fixture. This helper only
// exports the captured parent and selects one of its derived source bindings.
func nativeCustodyFixture(t *testing.T) (ri.MixedRequest, *publication.Root, rm.ManifestV2) {
	t.Helper()
	parent, root := nativefixture.NativeFixture(t, nativefixture.MixedReferenceOptions{Notification: true})
	ref, err := publication.StoreObjectContext(t.Context(), root, gp.NativeRecordPrefix, parent)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := rm.BuildNativeReference(t.Context(), root, ref, gp.NativeRetentionLimits{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	m, err := rm.CheckMetadataV2(raw)
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range m.Bindings {
		if b.Range == nil {
			continue
		}
		for _, id := range b.Candidates {
			for _, o := range m.Observations {
				if o.ID == id && o.Source != nil {
					return ri.MixedRequest{Mode: ri.MixedMode, Manifest: string(raw), Validation: "SEMANTIC", Body: "INCLUDE", Selections: []ri.MixedSelection{{BindingID: b.ID, ObservationID: id}}}, root, m
				}
			}
		}
	}
	t.Fatal("native fixture has no selected source binding")
	return ri.MixedRequest{}, nil, rm.ManifestV2{}
}

func custodyDigest(raw []byte) string {
	sum := sha256.Sum256(raw)
	return "sha256:" + hex.EncodeToString(sum[:])
}
