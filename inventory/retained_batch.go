package inventory

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"unicode/utf8"

	census "lsp-trace/internal/censusacquisition"
	dr "lsp-trace/internal/describerequest"
	"lsp-trace/internal/publication"
	rc "lsp-trace/internal/retainedcontext"
	sg "lsp-trace/internal/structuralgrouping"
)

func retainedObject(raw []byte) publication.StoredObject {
	return publication.StoredObject{ID: strings.TrimPrefix(digest(raw), "sha256:"), Bytes: len(raw)}
}

// RetainedBatch projects exact canonical mixed-collection JSON into common-run
// evidence. It reads only the supplied bytes: no current source, store, provider,
// or semantic owner is opened. Integrity/correspondence is not authentication.
// The carrier is the existing versioned MixedCollection, NOT a Batch, source
// provider.Record, or legacy pinned_seal startup request. No conversion is guessed.
// Pass the returned Scope and Batch through NewRetained/Start; keep one live Owner.
func RetainedBatch(ctx context.Context, raw []byte) (Scope, Batch, error) {
	var b Batch
	if ctx == nil || !utf8.Valid(raw) {
		return Scope{}, b, ErrInvalid
	}
	seal, err := census.OpenMixedSeal(ctx, raw, digest(raw))
	if err != nil {
		return Scope{}, b, err
	}
	g, err := census.SharedRetainedGrouping(ctx, seal, sg.Parameters{Seed: 1, Resolution: 1})
	if err != nil {
		return Scope{}, b, err
	}
	correspondence, err := census.SelectedRootCorrespondence(ctx, seal, g)
	if err != nil {
		return Scope{}, b, err
	}
	var c census.MixedCollection
	if err = json.Unmarshal(seal.Bytes(), &c); err != nil {
		return Scope{}, b, err
	}
	scope := Scope{Roots: []string{c.Discovery.Discovery.Workspace}}
	d := g.Document()
	sr, gr := retainedObject(seal.Bytes()), retainedObject(g.Bytes())
	shared := rc.RetainedWorkspaceSharedContextV3{Version: rc.RetainedWorkspaceSharedVersionV3, SourceVersion: rc.RetainedWorkspaceStageVersionV3, SealDigest: seal.Digest(), GroupingDigest: g.Digest(), GlobalPartition: gr, PolicyStatus: d.PolicyStatus, SourceCeiling: d.Input.SourceCeiling, Completeness: d.Completeness, Absence: d.Absence, Partition: d.Math.Partition, Relations: d.Input.Dispositions, Facets: d.Input.Occurrences.Facets}
	byNode := map[string]rc.RetainedWorkspaceMemberContext{}
	for _, n := range d.Input.Nodes {
		if err = ctx.Err(); err != nil {
			return scope, Batch{}, err
		}
		m := rc.RetainedInventoryMember(c, n, correspondence)
		shared.Members = append(shared.Members, m)
		byNode[n.ID] = m
	}
	sharedRaw, err := json.Marshal(shared)
	if err != nil {
		return scope, b, err
	}
	sharedRef := retainedObject(sharedRaw)
	index := rc.RetainedWorkspaceSharedIndexV3{Version: rc.RetainedWorkspaceIndexVersionV3, SourceVersion: rc.RetainedWorkspaceStageVersionV3, SealDigest: seal.Digest(), GroupingDigest: g.Digest(), GlobalPartition: gr, Original: sharedRef, ChunkBytes: rc.RetainedWorkspaceChunkBytesV3}
	for at := 0; at < len(sharedRaw); at += index.ChunkBytes {
		index.Chunks = append(index.Chunks, retainedObject(sharedRaw[at:min(at+index.ChunkBytes, len(sharedRaw))]))
	}
	indexRaw, err := json.Marshal(index)
	if err != nil {
		return scope, b, err
	}
	mass := d.Input.Occurrences.Mass
	b.Structure = &StructuralEvidence{Qualification: fmt.Sprintf("Supplied native scope %s; recorded down/up depth %d/%d; observed CALL entries/sites %d/%d, definitions %d, references %d. Counts are observed evidence, not completeness. SourceSummary range counters are not populated by this adapter; use Structure for native facet states, gaps, scope policy and per-root frontier. Outside selected scope/depth is not observed-empty or absent.", scope.Roots[0], c.Planning.DownDepth, c.Planning.UpDepth, mass.CallEntries, mass.CallSites, mass.Definitions, mass.References), Native: seal.Bytes(), Proposal: g.Bytes(), Gaps: []string{"Supplied native evidence only; analyzed version unverified; no live acquisition. Original facet ledgers distinguish observed empty, unavailable and traversal boundaries."}}
	b.Coverage = SourceCoverage{Run: seal.Digest(), Plan: g.Digest(), Denominator: "original selected native roots; source/semantic completeness UNKNOWN", PlanMembers: len(d.Input.Roots)}
	for i, root := range d.Input.Roots {
		if err = ctx.Err(); err != nil {
			return scope, Batch{}, err
		}
		m := byNode[root.NodeID]
		u := m.Unit
		if u.Body == "" {
			b.Structure.Gaps = append(b.Structure.Gaps, fmt.Sprintf("root %d %s: %s", i, root.NodeID, m.Status))
			continue
		}
		manifest := rc.RetainedWorkspaceRootManifestV3{Version: rc.RetainedWorkspaceManifestVersionV3, SourceVersion: rc.RetainedWorkspaceStageVersionV3, RunID: sr.ID, LeadID: fmt.Sprintf("retained-root-%06d", i), RootIndex: i, Root: root, RootUnit: u, SealDigest: seal.Digest(), GroupingDigest: g.Digest(), Seal: sr, GlobalPartition: gr, SharedContext: sharedRef, SharedIndex: retainedObject(indexRaw), PolicyStatus: d.PolicyStatus, SourceCeiling: d.Input.SourceCeiling, Completeness: d.Completeness, Absence: d.Absence}
		trace, err := json.Marshal(manifest)
		if err != nil {
			return scope, Batch{}, err
		}
		u.ID = digest(trace)
		q, err := dr.FormatRetainedWorkspaceReferenceRequestV4Unbounded(u, trace)
		if err != nil {
			return scope, Batch{}, err
		}
		b.Evidence = append(b.Evidence, Evidence{Ref: EvidenceRef(u.ID), Unit: u, Request: q, Trace: trace, Retained: &RetainedInput{Manifest: trace, SharedContext: sharedRaw, SharedIndex: indexRaw}})
	}
	rank := map[string]int{}
	for i, community := range d.Math.Partition.Communities {
		for _, id := range community.Members {
			rank[id] = i
		}
	}
	sort.SliceStable(b.Evidence, func(i, j int) bool { return rank[b.Evidence[i].Unit.InputID] < rank[b.Evidence[j].Unit.InputID] })
	b.Coverage.EligibleSources = len(b.Evidence)
	if err = ctx.Err(); err != nil {
		return scope, Batch{}, err
	}
	return scope, b, nil
}
