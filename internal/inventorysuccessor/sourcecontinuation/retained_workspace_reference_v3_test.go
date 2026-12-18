package sourcecontinuation

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	census "lsp-trace/internal/censusacquisition"
	dw "lsp-trace/internal/describeworker"
	cat "lsp-trace/internal/provisionalfeaturecatalog"
	"lsp-trace/internal/publication"
)

func TestRetainedReferenceV3IndexBinding(t *testing.T) {
	ref := func(digit string, n int) publication.StoredObject {
		return publication.StoredObject{ID: strings.Repeat(digit, 64), Bytes: n}
	}
	m := RetainedWorkspaceRootManifestV3{SourceVersion: RetainedWorkspaceStageVersionV3, SealDigest: "sha256:" + strings.Repeat("1", 64), GroupingDigest: "sha256:" + strings.Repeat("2", 64), GlobalPartition: ref("2", 100), SharedContext: ref("3", 65536)}
	index := RetainedWorkspaceSharedIndexV3{Version: RetainedWorkspaceIndexVersionV3, SourceVersion: m.SourceVersion, SealDigest: m.SealDigest, GroupingDigest: m.GroupingDigest, GlobalPartition: m.GlobalPartition, Original: m.SharedContext, ChunkBytes: 32768, Chunks: []publication.StoredObject{ref("4", 32768), ref("5", 32768)}}
	raw, err := json.Marshal(index)
	if err != nil {
		t.Fatal(err)
	}
	m.SharedIndex = publication.StoredObject{ID: strings.TrimPrefix(cat.NativeDigestV3(raw), "sha256:"), Bytes: len(raw)}
	if _, err = ValidateRetainedWorkspaceIndexV3(raw, m); err != nil {
		t.Fatalf("P2 original index rejected: %v", err)
	}
	index.Chunks[0], index.Chunks[1] = index.Chunks[1], index.Chunks[0]
	raw, err = json.Marshal(index)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = ValidateRetainedWorkspaceIndexV3(raw, m); err == nil {
		t.Fatal("P2 reordered index must fail pinned index identity")
	}
}

func TestRetainedReferenceV3QuoteOverflow(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	budget, err := cat.NewObservationalCallerBudgetV3(time.Now().Add(time.Second), 0)
	if err != nil {
		t.Fatal(err)
	}
	ref := publication.StoredObject{ID: strings.Repeat("1", 64), Bytes: int(^uint(0) >> 1)}
	m := RetainedWorkspaceRootManifestV3{SharedIndex: ref, SharedContext: ref}
	if err := VerifyRetainedWorkspaceReferencesV3(ctx, nil, m, budget); err == nil {
		t.Fatal("P3 overflow must refuse")
	}
	used, _ := budget.Usage()
	if used != 0 {
		t.Fatalf("P3 overflow must refuse before reservation: spent %d", used)
	}
}

// The retained case is opt-in and never invokes acquisition or reads workspace
// source. Both files are authenticated by their immutable recorded digests.
func TestRetainedReferenceV3RealStage(t *testing.T) {
	base := os.Getenv("LSP_TRACE_RETAINED_REFERENCE_CASE")
	if base == "" {
		t.Skip("offline retained case not supplied")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	raw, err := os.ReadFile(base + "/record-cli-three-observed.6ny_as15/mixed-collection.json")
	if err != nil {
		t.Fatal(err)
	}
	seal, err := census.OpenMixedSeal(ctx, raw, "sha256:c2fe8b0131bc38a3c916410ed68b3361c01d553d00dd70bc3d131c76f835eb25")
	if err != nil {
		t.Fatal(err)
	}
	raw, err = os.ReadFile(base + "/offline-complete-pins.aFYK97/candidate-grouping-v2.json")
	if err != nil {
		t.Fatal(err)
	}
	group, err := census.OpenRetainedWorkspaceGrouping(ctx, seal, raw, "sha256:923895118cf873347240a0e81510747ed23fba5366b714ef5ed66bde9b2ebb0c")
	if err != nil {
		t.Fatal(err)
	}
	root, err := publication.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	stages, err := StageRetainedWorkspaceInputsForVersion(ctx, root, "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", seal, group, 1000, "lsp-trace.retained-workspace-preparation-source.v3")
	if err != nil {
		t.Fatalf("P2 explicit V3 stage must accept authenticated retained inputs: %v", err)
	}
	if len(stages) != 8 {
		t.Fatalf("P6 roots: got %d, want 8", len(stages))
	}
	var config struct {
		Pins   dw.HostPinsV2
		Limits dw.SuppliedResponseLimits
	}
	configRaw, err := os.ReadFile(base + "/offline-complete-pins.aFYK97/fixture-config.json")
	if err != nil || json.Unmarshal(configRaw, &config) != nil {
		t.Fatal("fixture config unavailable")
	}
	deadline, _ := ctx.Deadline()
	budget, err := cat.NewObservationalCallerBudgetV3(deadline, 0)
	if err != nil {
		t.Fatal(err)
	}
	op := &RetainedWorkspacePreparationOperation{root: root, run: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", records: map[string]string{}}
	for _, stage := range stages {
		raw, e := publication.ReadObject(root, retainedStagePrefix, stage.Source)
		if e != nil {
			t.Fatal(e)
		}
		op.records[stage.Lead] = string(raw)
	}
	for _, stage := range stages {
		if stage.Status != "READY" {
			t.Errorf("P6 root %s status %s", stage.Lead, stage.Status)
		}
		if stage.Source.Bytes > 1<<20 {
			t.Errorf("P3 bounded stage %s: %d", stage.Lead, stage.Source.Bytes)
		}
		evidence, _, e := op.Prepare(ctx, root, stage.Source, "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", stage.Lead, "i", config.Pins, config.Limits, budget)
		if e != nil {
			t.Fatalf("P3 explicit V3 preparation must produce bounded reference evidence: %v", e)
		}
		raw, e := publication.ReadObject(root, "inventory-evidence-", evidence)
		if e != nil {
			t.Fatal(e)
		}
		var header struct{ Schema string }
		if json.Unmarshal(raw, &header) != nil || header.Schema != RetainedWorkspaceEvidenceVersionV3 {
			t.Fatalf("operation must preserve V3 evidence representation: %s", header.Schema)
		}
		if evidence.Bytes > 1<<20 {
			t.Fatalf("P3 evidence bound: %d", evidence.Bytes)
		}
	}
}
