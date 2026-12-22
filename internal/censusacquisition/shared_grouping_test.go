package censusacquisition

import (
	"bytes"
	"context"
	sg "lsp-trace/internal/structuralgrouping"
	"os"
	"reflect"
	"testing"
)

func TestSharedRetainedGroupingCorrespondence(t *testing.T) {
	ctx := context.Background()
	raw, err := os.ReadFile("../../cmd/lsp-trace/testdata/inventory-grouped-native.json")
	if err != nil {
		t.Fatal(err)
	}
	seal, err := OpenMixedSeal(ctx, raw, rawDigest(raw))
	if err != nil {
		t.Fatal(err)
	}
	params := sg.Parameters{Seed: 19, Resolution: 1, PageRankTopK: 2, HubTopK: 2}
	got, err := SharedRetainedGrouping(ctx, seal, params)
	if err != nil {
		t.Fatal(err)
	}
	d := got.Document()
	if d.Version != RetainedWorkspaceGroupingVersionV3 || d.Shared == nil || d.Shared.Version != sg.ResultVersion || d.Shared.Parameters != params || !bytes.Equal(d.Shared.Evidence, raw) {
		t.Fatal("retained view lost shared evidence/parameters")
	}
	c, err := decodeMixed(raw)
	if err != nil {
		t.Fatal(err)
	}
	native, err := nativeGroupingFacts(c)
	if err != nil {
		t.Fatal(err)
	}
	// Independently use the existing strict native DTO adapter. Witness source IDs
	// differ (URI vs hashed supply) but the qualified endpoints and occurrence
	// dispositions must normalize to the same policy and numerical input.
	facts := sharedFacts(native)
	pure, err := sg.ProjectGroupingFactsV2(ctx, facts)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(d.Input.Nodes, pure.Nodes) || !reflect.DeepEqual(d.Input.Dispositions, pure.Dispositions) || d.Input.Occurrences.Mass != pure.Occurrences.Mass || !reflect.DeepEqual(d.Input.Occurrences.Occurrences, pure.Occurrences.Occurrences) || !reflect.DeepEqual(d.Input.Occurrences.Facets, pure.Occurrences.Facets) {
		t.Fatal("native and normalized shared-core projection differ")
	}
	math, err := sg.Partition(ctx, pure, params)
	if err != nil || !reflect.DeepEqual(d.Math, math) {
		t.Fatal("retained view recomputed different meaning", err)
	}
	if !reflect.DeepEqual(d.Input, d.Shared.Input) || !reflect.DeepEqual(d.Math, d.Shared.Math) {
		t.Fatal("retained facade differs from shared result")
	}
	reopened, err := OpenRetainedWorkspaceGrouping(ctx, seal, got.Bytes(), got.Digest())
	if err != nil || !bytes.Equal(reopened.Bytes(), got.Bytes()) {
		t.Fatal("new retained version failed exact replay", err)
	}
	for _, s := range d.Input.SourceObservations {
		if s.VersionPresence != "OBSERVED" || s.RevisionKind != "DOCUMENT_VERSION" {
			t.Fatal("retained source revision missing")
		}
	}
}
