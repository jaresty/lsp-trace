package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	census "lsp-trace/internal/censusacquisition"
	dr "lsp-trace/internal/describerequest"
	sc "lsp-trace/internal/inventorysuccessor/sourcecontinuation"
	"lsp-trace/internal/publication"
	rc "lsp-trace/internal/retainedcontext"
	inv "lsp-trace/inventory"
)

func inventoryDigest(raw []byte) string { return fmt.Sprintf("sha256:%x", sha256.Sum256(raw)) }
func inventoryObject(raw []byte) publication.StoredObject {
	return publication.StoredObject{ID: strings.TrimPrefix(inventoryDigest(raw), "sha256:"), Bytes: len(raw)}
}

// inventoryNativeAcquire consumes only the existing strict portable carrier.
// Opening/replaying it does not authenticate its producer or access any provider.
func inventoryNativeAcquire(ctx context.Context, raw []byte) (inv.Scope, inv.Batch, error) {
	var b inv.Batch
	seal, err := census.OpenMixedSeal(ctx, raw, inventoryDigest(raw))
	if err != nil {
		return inv.Scope{}, b, err
	}
	g, err := census.GroupRetainedWorkspaceMixedForVersion(ctx, seal, census.RetainedWorkspaceGroupingVersionV2)
	if err != nil {
		return inv.Scope{}, b, err
	}
	correspondence, err := census.SelectedRootCorrespondence(ctx, seal, g)
	if err != nil {
		return inv.Scope{}, b, err
	}
	var c census.MixedCollection
	if err = json.Unmarshal(seal.Bytes(), &c); err != nil {
		return inv.Scope{}, b, err
	}
	scope := inv.Scope{Roots: []string{c.Discovery.Discovery.Workspace}}
	d := g.Document()
	sr, gr := inventoryObject(seal.Bytes()), inventoryObject(g.Bytes())
	shared := rc.RetainedWorkspaceSharedContextV3{Version: rc.RetainedWorkspaceSharedVersionV3, SourceVersion: rc.RetainedWorkspaceStageVersionV3, SealDigest: seal.Digest(), GroupingDigest: g.Digest(), GlobalPartition: gr, PolicyStatus: d.PolicyStatus, SourceCeiling: d.Input.SourceCeiling, Completeness: d.Completeness, Absence: d.Absence, Partition: d.Math.Partition, Relations: d.Input.Dispositions, Facets: d.Input.Occurrences.Facets}
	byNode := map[string]rc.RetainedWorkspaceMemberContext{}
	for _, n := range d.Input.Nodes {
		m := sc.RetainedInventoryMember(c, n, correspondence)
		shared.Members = append(shared.Members, m)
		byNode[n.ID] = m
	}
	sharedRaw, err := json.Marshal(shared)
	if err != nil {
		return scope, b, err
	}
	sharedRef := inventoryObject(sharedRaw)
	index := rc.RetainedWorkspaceSharedIndexV3{Version: rc.RetainedWorkspaceIndexVersionV3, SourceVersion: rc.RetainedWorkspaceStageVersionV3, SealDigest: seal.Digest(), GroupingDigest: g.Digest(), GlobalPartition: gr, Original: sharedRef, ChunkBytes: rc.RetainedWorkspaceChunkBytesV3}
	for at := 0; at < len(sharedRaw); at += index.ChunkBytes {
		index.Chunks = append(index.Chunks, inventoryObject(sharedRaw[at:min(at+index.ChunkBytes, len(sharedRaw))]))
	}
	indexRaw, err := json.Marshal(index)
	if err != nil {
		return scope, b, err
	}
	mass := d.Input.Occurrences.Mass
	b.Structure = &inv.StructuralEvidence{Qualification: fmt.Sprintf("Supplied native scope %s; recorded down/up depth %d/%d; observed CALL entries/sites %d/%d, definitions %d, references %d. Counts are observed evidence, not completeness. SourceSummary range counters are not populated by this adapter; use Structure for native facet states, gaps, scope policy and per-root frontier. Outside selected scope/depth is not observed-empty or absent.", scope.Roots[0], c.Planning.DownDepth, c.Planning.UpDepth, mass.CallEntries, mass.CallSites, mass.Definitions, mass.References), Native: seal.Bytes(), Proposal: g.Bytes(), Gaps: []string{"Supplied native evidence only; analyzed version unverified; no live acquisition. Original facet ledgers distinguish observed empty, unavailable and traversal boundaries."}}
	b.Coverage = inv.SourceCoverage{Run: seal.Digest(), Plan: g.Digest(), Denominator: "original selected native roots; source/semantic completeness UNKNOWN", PlanMembers: len(d.Input.Roots)}
	for i, root := range d.Input.Roots {
		m := byNode[root.NodeID]
		u := m.Unit
		if u.Body == "" {
			b.Structure.Gaps = append(b.Structure.Gaps, fmt.Sprintf("root %d %s: %s", i, root.NodeID, m.Status))
			continue
		}
		manifest := rc.RetainedWorkspaceRootManifestV3{Version: rc.RetainedWorkspaceManifestVersionV3, SourceVersion: rc.RetainedWorkspaceStageVersionV3, RunID: sr.ID, LeadID: fmt.Sprintf("retained-root-%06d", i), RootIndex: i, Root: root, RootUnit: u, SealDigest: seal.Digest(), GroupingDigest: g.Digest(), Seal: sr, GlobalPartition: gr, SharedContext: sharedRef, SharedIndex: inventoryObject(indexRaw), PolicyStatus: d.PolicyStatus, SourceCeiling: d.Input.SourceCeiling, Completeness: d.Completeness, Absence: d.Absence}
		trace, err := json.Marshal(manifest)
		if err != nil {
			return scope, b, err
		}
		u.ID = inventoryDigest(trace)
		q, err := dr.FormatRetainedWorkspaceReferenceRequestV4(u, trace, 0, 1<<20)
		if err != nil {
			return scope, b, err
		}
		b.Evidence = append(b.Evidence, inv.Evidence{Ref: inv.EvidenceRef(u.ID), Unit: u, Request: q, Trace: trace, Retained: &inv.RetainedInput{Manifest: trace, SharedContext: sharedRaw, SharedIndex: indexRaw}})
	}
	// Stable structural nomination order; never turn a community into an assignment.
	rank := map[string]int{}
	for i, community := range d.Math.Partition.Communities {
		for _, id := range community.Members {
			rank[id] = i
		}
	}
	sort.SliceStable(b.Evidence, func(i, j int) bool { return rank[b.Evidence[i].Unit.InputID] < rank[b.Evidence[j].Unit.InputID] })
	b.Coverage.EligibleSources = len(b.Evidence)
	return scope, b, nil
}
