package sourcecontinuation

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	census "lsp-trace/internal/censusacquisition"
	"lsp-trace/internal/programc"
	cat "lsp-trace/internal/provisionalfeaturecatalog"
	"lsp-trace/internal/publication"
	tp "lsp-trace/internal/targetpacket"
)

const RetainedWorkspaceStageVersionV3 = "lsp-trace.retained-workspace-preparation-source.v3"
const RetainedWorkspaceManifestVersionV3 = "lsp-trace.retained-workspace-root-manifest.v3"
const RetainedWorkspaceSharedVersionV3 = "lsp-trace.retained-workspace-shared-context.v3"
const RetainedWorkspaceIndexVersionV3 = "lsp-trace.retained-workspace-shared-index.v3"
const RetainedWorkspaceSharedPrefixV3 = "retained-workspace-shared-v3-"
const RetainedWorkspaceIndexPrefixV3 = "retained-workspace-shared-index-v3-"
const RetainedWorkspaceChunkPrefixV3 = "retained-workspace-shared-chunk-v3-"
const RetainedWorkspaceChunkBytesV3 = 32768

func retainedReferenceRootUnitV3(units map[string]tp.PrivateSourceUnit, nodeID string) (tp.PrivateSourceUnit, error) {
	// An unresolved original root still owns a census slot. It must not
	// disappear or prevent other ready roots from reaching Describe.
	if nodeID == "" {
		return tp.PrivateSourceUnit{}, nil
	}
	unit, ok := units[nodeID]
	if !ok {
		return unit, errors.New("retained root member absent")
	}
	return unit, nil
}

// This is immutable evidence indexing, not an inventory task-delivery cursor.
// The manifest binds the ordered index and original shared object transitively.
type RetainedWorkspaceSharedIndexV3 struct {
	Version, SourceVersion, SealDigest, GroupingDigest string
	GlobalPartition                                    publication.StoredObject
	Original                                           publication.StoredObject
	ChunkBytes                                         int
	Chunks                                             []publication.StoredObject
}

type RetainedWorkspaceSharedContextV3 struct {
	Version, SourceVersion, PolicyStatus, SourceCeiling, Completeness, Absence string
	Authority                                                                  int
	Accepted                                                                   bool
	SealDigest, GroupingDigest                                                 string
	GlobalPartition                                                            publication.StoredObject
	Partition                                                                  programc.PartitionMathPrivate
	Members                                                                    []RetainedWorkspaceMemberContext
	Relations                                                                  []census.MixedGroupingDisposition
	Facets                                                                     []census.MixedFacet
}

type RetainedWorkspaceRootManifestV3 struct {
	Version, SourceVersion, RunID, LeadID              string
	RootIndex                                          int
	Root                                               census.MixedGroupingRoot
	RootUnit                                           tp.PrivateSourceUnit
	SealDigest, GroupingDigest                         string
	Seal, GlobalPartition, SharedContext, SharedIndex  publication.StoredObject
	PolicyStatus, SourceCeiling, Completeness, Absence string
	Authority                                          int
	Accepted                                           bool
}

// stageRetainedWorkspaceReferenceV3 computes all member contexts exactly once.
// No existing V1/V2 stage builder or default source matcher is changed.
func stageRetainedWorkspaceReferenceV3(ctx context.Context, root *publication.Root, run string, seal census.MixedSeal, g census.RetainedWorkspaceGrouping, deadlineMS int, budgets ...*CallerBudgetV3) ([]RetainedWorkspaceStage, error) {
	if ctx == nil || root == nil || !durableID(run) || deadlineMS <= 0 {
		return nil, ErrSelectedConsumerV3
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	var budget *CallerBudgetV3
	if len(budgets) > 0 {
		budget = budgets[0]
	}
	reserve := func(n int, factor uint64) error {
		if budget == nil {
			return ctx.Err()
		}
		quote := uint64(32768)
		if !retainedReferenceQuoteAddV3(&quote, n, factor) {
			return ErrSelectedConsumerV3
		}
		return budget.Reserve(ctx, quote)
	}
	// Include strict replay, source parsing, verified publication and readback.
	if err := reserve(len(seal.Bytes()), 24); err != nil {
		return nil, err
	}
	if err := reserve(len(g.Bytes()), 24); err != nil {
		return nil, err
	}
	checked, err := census.OpenRetainedWorkspaceGrouping(ctx, seal, g.Bytes(), g.Digest())
	if err != nil {
		return nil, err
	}
	var collection census.MixedCollection
	if err = json.Unmarshal(seal.Bytes(), &collection); err != nil {
		return nil, err
	}
	correspondence, err := census.SelectedRootCorrespondence(ctx, seal, checked)
	if err != nil {
		return nil, err
	}
	sr, err := publication.StoreObject(root, retainedSealPrefix, seal.Bytes())
	if err != nil {
		return nil, err
	}
	gr, err := publication.StoreObject(root, retainedGroupingPrefix, checked.Bytes())
	if err != nil {
		return nil, err
	}
	doc := checked.Document()
	shared := RetainedWorkspaceSharedContextV3{
		Version: RetainedWorkspaceSharedVersionV3, SourceVersion: RetainedWorkspaceStageVersionV3,
		PolicyStatus: "CANDIDATE_UNQUALIFIED", SourceCeiling: "ANALYZED_VERSION_UNVERIFIED", Completeness: "UNKNOWN", Absence: "PROHIBITED",
		SealDigest: seal.Digest(), GroupingDigest: checked.Digest(), GlobalPartition: gr,
		Partition: doc.Math.Partition, Relations: doc.Input.Dispositions, Facets: doc.Input.Occurrences.Facets,
		Members: make([]RetainedWorkspaceMemberContext, 0, len(doc.Input.Nodes)),
	}
	units := make(map[string]tp.PrivateSourceUnit, len(doc.Input.Nodes))
	for _, node := range doc.Input.Nodes {
		if err = ctx.Err(); err != nil {
			return nil, err
		}
		// The source matcher hashes the retained source for this member. Charge
		// its actual matching source bytes before that work, once per member.
		for _, source := range collection.AllSources() {
			if source.Supply.URI == node.Node.URI {
				if err := reserve(len(source.Supply.Content), 8); err != nil {
					return nil, err
				}
			}
		}
		member := retainedMemberWithCorrespondence(collection, node, correspondence)
		if _, exists := units[node.ID]; exists {
			return nil, errors.New("duplicate retained member identity")
		}
		units[node.ID] = member.Unit
		shared.Members = append(shared.Members, member)
	}
	raw, err := json.Marshal(shared)
	if err != nil {
		return nil, err
	}
	if err := reserve(len(raw), 24); err != nil {
		return nil, err
	}
	original, err := publication.StoreObject(root, RetainedWorkspaceSharedPrefixV3, raw)
	if err != nil {
		return nil, err
	}
	index := RetainedWorkspaceSharedIndexV3{Version: RetainedWorkspaceIndexVersionV3, SourceVersion: RetainedWorkspaceStageVersionV3, SealDigest: seal.Digest(), GroupingDigest: checked.Digest(), GlobalPartition: gr, Original: original, ChunkBytes: RetainedWorkspaceChunkBytesV3}
	for at := 0; at < len(raw); {
		if err = ctx.Err(); err != nil {
			return nil, err
		}
		count := min(RetainedWorkspaceChunkBytesV3, len(raw)-at)
		chunk, e := publication.StoreObject(root, RetainedWorkspaceChunkPrefixV3, raw[at:at+count])
		if e != nil {
			return nil, e
		}
		index.Chunks = append(index.Chunks, chunk)
		at += count
	}
	encoded, err := json.Marshal(index)
	if err != nil {
		return nil, err
	}
	if err := reserve(len(encoded), 16); err != nil {
		return nil, err
	}
	ir, err := publication.StoreObject(root, RetainedWorkspaceIndexPrefixV3, encoded)
	if err != nil {
		return nil, err
	}
	stages := make([]RetainedWorkspaceStage, 0, len(doc.Input.Roots))
	for i, r := range doc.Input.Roots {
		if err = ctx.Err(); err != nil {
			return nil, err
		}
		unit, err := retainedReferenceRootUnitV3(units, r.NodeID)
		if err != nil {
			return nil, err
		}
		lead := fmt.Sprintf("retained-root-%06d", i)
		manifest := RetainedWorkspaceRootManifestV3{
			Version: RetainedWorkspaceManifestVersionV3, SourceVersion: RetainedWorkspaceStageVersionV3,
			RunID: run, LeadID: lead, RootIndex: i, Root: r, RootUnit: unit,
			SealDigest: seal.Digest(), GroupingDigest: checked.Digest(), Seal: sr, GlobalPartition: gr, SharedContext: original, SharedIndex: ir,
			PolicyStatus: shared.PolicyStatus, SourceCeiling: shared.SourceCeiling, Completeness: shared.Completeness, Absence: shared.Absence,
		}
		packet, e := json.Marshal(manifest)
		if e != nil {
			return nil, e
		}
		// RootUnit in the manifest retains its original data identity. The external
		// unit identity is the manifest hash; no circular hash or inline prompt hash.
		unit.ID = cat.NativeDigestV3(packet)
		stage := retainedWorkspaceStageDocument{Version: RetainedWorkspaceStageVersionV3, Run: run, Lead: lead, SealDigest: seal.Digest(), GroupingDigest: checked.Digest(), SourceCeiling: shared.SourceCeiling, Seal: sr, GlobalPartition: gr, Root: r.Projection.Root, DeadlineMS: deadlineMS, Unit: unit, Packet: packet}
		encoded, e := json.Marshal(stage)
		if e != nil {
			return nil, e
		}
		if err := reserve(len(encoded), 16); err != nil {
			return nil, err
		}
		ref, e := publication.StoreObject(root, retainedStagePrefix, encoded)
		if e != nil {
			return nil, e
		}
		status := "READY"
		if unit.Body == "" {
			status = "SOURCE_CONTEXT_UNAVAILABLE"
		}
		stages = append(stages, RetainedWorkspaceStage{Lead: lead, Root: r.Projection.Root, Source: ref, Status: status})
	}
	return stages, ctx.Err()
}
