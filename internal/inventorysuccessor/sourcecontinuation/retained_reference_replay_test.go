//go:build darwin || linux

package sourcecontinuation

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	census "lsp-trace/internal/censusacquisition"
	"lsp-trace/internal/describerequest"
	dw "lsp-trace/internal/describeworker"
	cat "lsp-trace/internal/provisionalfeaturecatalog"
	"lsp-trace/internal/publication"
)

func TestRetainedReferenceV3ResealedJoins(t *testing.T) {
	base := os.Getenv("LSP_TRACE_RETAINED_REFERENCE_CASE")
	if base == "" {
		t.Skip("retained synthetic fixture not supplied")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	raw, err := os.ReadFile(filepath.Join(base, "mixed-group-prep-evidence/controlled-delivery/mixed-collection.json"))
	if err != nil {
		t.Fatal(err)
	}
	seal, err := census.OpenMixedSeal(ctx, raw, "sha256:3303bf0cd39f34b9eaf6ab8066cd4064c4dc65b653a5accf6e1f81a38f9948f3")
	if err != nil {
		t.Fatal(err)
	}
	group, err := census.GroupRetainedWorkspaceMixedForVersion(ctx, seal, census.RetainedWorkspaceGroupingVersionV2)
	if err != nil {
		t.Fatal(err)
	}
	var config struct {
		Pins   dw.HostPinsV2
		Limits dw.SuppliedResponseLimits
	}
	raw, err = os.ReadFile(filepath.Join(base, "offline-complete-pins.aFYK97/fixture-config.json"))
	if err != nil || json.Unmarshal(raw, &config) != nil {
		t.Fatal("config")
	}
	root, err := publication.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	run := strings.Repeat("a", 64)
	budget, _ := cat.NewObservationalCallerBudgetV3(time.Now().Add(time.Minute), 0)
	stages, op, err := StageRetainedWorkspaceReferenceOperationV3(ctx, root, run, seal, group, 1000, budget)
	if err != nil || len(stages) != 2 {
		t.Fatal("stages", err)
	}
	originals := make([]RetainedWorkspaceRootManifestV3, len(stages))
	for i, s := range stages {
		ref, _, err := op.Prepare(ctx, root, s.Source, run, s.Lead, "i", config.Pins, config.Limits, budget)
		if err != nil {
			t.Fatal(err)
		}
		raw, err := publication.ReadObject(root, "inventory-evidence-", ref)
		if err != nil {
			t.Fatal(err)
		}
		originals[i], err = ParseRetainedWorkspaceReferenceEvidenceV3(raw, run, s.Lead)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = readInventoryEvidence(ctx, root, ref, run, s.Lead, budget); err != nil {
			t.Fatal("original replay", err)
		}
	}
	for _, name := range []string{"source-body", "cross-root", "cross-seal", "cross-group", "duplicate-index"} {
		t.Run(name, func(t *testing.T) {
			m := originals[0]
			switch name {
			case "source-body":
				m.RootUnit.Body = "changed retained source body"
			case "cross-root":
				m.Root = originals[1].Root
				m.RootUnit = originals[1].RootUnit
			case "cross-seal":
				m.Seal, err = publication.StoreObject(root, retainedSealPrefix, []byte(`{}`))
				m.SealDigest = "sha256:" + m.Seal.ID
			case "cross-group":
				m.GlobalPartition, err = publication.StoreObject(root, retainedGroupingPrefix, []byte(`{}`))
				m.GroupingDigest = "sha256:" + m.GlobalPartition.ID
			case "duplicate-index":
				raw, err = publication.ReadObject(root, RetainedWorkspaceIndexPrefixV3, m.SharedIndex)
				if err != nil {
					t.Fatal(err)
				}
				var index RetainedWorkspaceSharedIndexV3
				if json.Unmarshal(raw, &index) != nil {
					t.Fatal("index")
				}
				index.Chunks = append(index.Chunks, index.Chunks[0])
				raw, err = json.Marshal(index)
				if err != nil {
					t.Fatal(err)
				}
				m.SharedIndex, err = publication.StoreObject(root, RetainedWorkspaceIndexPrefixV3, raw)
			}
			if err != nil {
				t.Fatal(err)
			}
			trace, err := json.Marshal(m)
			if err != nil {
				t.Fatal(err)
			}
			unit := m.RootUnit
			unit.ID = cat.NativeDigestV3(trace)
			q, err := describerequest.FormatRetainedWorkspaceReferenceRequest(unit, trace, 1000, 1<<20)
			if err != nil {
				t.Fatal(err)
			}
			ref, _, err := retainMixedSelectionSchema(ctx, root, run, m.LeadID, MixedFolderSelection{unit: unit, request: q, trace: trace}, "i", config.Pins, config.Limits, budget, RetainedWorkspaceEvidenceVersionV3)
			if err != nil {
				t.Fatal(err)
			}
			raw, err = publication.ReadObject(root, "inventory-evidence-", ref)
			if err != nil {
				t.Fatal(err)
			}
			// Local canonical identities all agree: rejection must come from replay.
			if _, err = ParseRetainedWorkspaceReferenceEvidenceV3(raw, run, m.LeadID); err != nil {
				t.Fatalf("mutant did not reach source replay: %v", err)
			}
			if _, err = readInventoryEvidence(ctx, root, ref, run, m.LeadID, budget); err == nil {
				t.Fatal("canonically resealed join accepted")
			}
		})
	}
}
