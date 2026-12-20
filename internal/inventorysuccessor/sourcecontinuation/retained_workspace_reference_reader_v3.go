package sourcecontinuation

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"reflect"

	census "lsp-trace/internal/censusacquisition"
	"lsp-trace/internal/describerequest"
	dw "lsp-trace/internal/describeworker"
	cat "lsp-trace/internal/provisionalfeaturecatalog"
	"lsp-trace/internal/publication"
	tp "lsp-trace/internal/targetpacket"
)

const RetainedWorkspaceEvidenceVersionV3 = "lsp-trace.retained-workspace-describe.v3"

func retainedReferenceQuoteAddV3(total *uint64, bytes int, factor uint64) bool {
	if bytes <= 0 || factor == 0 || uint64(bytes) > (^uint64(0)-*total)/factor {
		return false
	}
	*total += uint64(bytes) * factor
	return true
}

func ValidateRetainedWorkspaceManifestV3(raw []byte, unit tp.PrivateSourceUnit, run, lead string) (RetainedWorkspaceRootManifestV3, error) {
	var m RetainedWorkspaceRootManifestV3
	if durableStrict(raw, &m) != nil || m.Version != RetainedWorkspaceManifestVersionV3 || m.SourceVersion != RetainedWorkspaceStageVersionV3 || !durableID(run) || m.RunID != run || m.LeadID != lead || m.RootIndex < 0 || lead != fmt.Sprintf("retained-root-%06d", m.RootIndex) || m.Root.NodeID != unit.InputID || !m.Seal.Valid() || !m.GlobalPartition.Valid() || !m.SharedContext.Valid() || !m.SharedIndex.Valid() || m.SealDigest != "sha256:"+m.Seal.ID || m.GroupingDigest != "sha256:"+m.GlobalPartition.ID || m.PolicyStatus != "CANDIDATE_UNQUALIFIED" || m.SourceCeiling != "ANALYZED_VERSION_UNVERIFIED" || m.Completeness != "UNKNOWN" || m.Absence != "PROHIBITED" || m.Authority != 0 || m.Accepted || unit.ID != cat.NativeDigestV3(raw) {
		return m, ErrSelectedConsumerV3
	}
	canonical, err := json.Marshal(m)
	if err != nil || !bytes.Equal(canonical, raw) {
		return m, ErrSelectedConsumerV3
	}
	unit.ID = m.RootUnit.ID
	if !reflect.DeepEqual(unit, m.RootUnit) {
		return m, ErrSelectedConsumerV3
	}
	return m, nil
}

// ValidateRetainedWorkspaceIndexV3 validates policy, identity, order cardinality,
// and exact chunk lengths without opening the full shared object.
func ValidateRetainedWorkspaceIndexV3(raw []byte, m RetainedWorkspaceRootManifestV3) (RetainedWorkspaceSharedIndexV3, error) {
	var index RetainedWorkspaceSharedIndexV3
	if !m.SharedIndex.Valid() || len(raw) != m.SharedIndex.Bytes || cat.NativeDigestV3(raw) != "sha256:"+m.SharedIndex.ID {
		return index, ErrSelectedConsumerV3
	}
	if durableStrict(raw, &index) != nil || index.Version != RetainedWorkspaceIndexVersionV3 || index.SourceVersion != m.SourceVersion || index.SealDigest != m.SealDigest || index.GroupingDigest != m.GroupingDigest || index.GlobalPartition != m.GlobalPartition || index.Original != m.SharedContext || index.ChunkBytes != RetainedWorkspaceChunkBytesV3 || !index.Original.Valid() || len(index.Chunks) != (index.Original.Bytes-1)/RetainedWorkspaceChunkBytesV3+1 {
		return index, ErrSelectedConsumerV3
	}
	for i, r := range index.Chunks {
		if !r.Valid() || r.Bytes != min(RetainedWorkspaceChunkBytesV3, index.Original.Bytes-i*RetainedWorkspaceChunkBytesV3) {
			return index, ErrSelectedConsumerV3
		}
	}
	canonical, err := json.Marshal(index)
	if err != nil || !bytes.Equal(canonical, raw) {
		return index, ErrSelectedConsumerV3
	}
	return index, nil
}

func readRetainedReferenceObject(ctx context.Context, root *publication.Root, prefix string, ref publication.StoredObject) ([]byte, error) {
	if ctx == nil || root == nil || !ref.Valid() {
		return nil, ErrSelectedConsumerV3
	}
	raw, err := publication.ReadVerifiedBoundFileCheckedContext(ctx, root, prefix+ref.ID+".json", int64(ref.Bytes))
	if err != nil {
		return nil, err
	}
	if len(raw) != ref.Bytes || cat.NativeDigestV3(raw) != "sha256:"+ref.ID {
		return nil, ErrSelectedConsumerV3
	}
	return raw, ctx.Err()
}

// VerifyRetainedWorkspaceReferencesV3 proves availability/integrity only. It
// never claims that an interpreter retrieved or understood the source context.
func VerifyRetainedWorkspaceReferencesV3(ctx context.Context, root *publication.Root, m RetainedWorkspaceRootManifestV3, b *CallerBudgetV3) error {
	return verifyRetainedWorkspaceReferencesV3(ctx, root, m, b, nil)
}

func verifyRetainedWorkspaceReferencesV3(ctx context.Context, root *publication.Root, m RetainedWorkspaceRootManifestV3, b *CallerBudgetV3, custody *[]inventoryDescriptionRead) error {
	if b == nil || !m.SharedIndex.Valid() || !m.SharedContext.Valid() {
		return ErrSelectedConsumerV3
	}
	quote := uint64(32768)
	if !retainedReferenceQuoteAddV3(&quote, m.SharedIndex.Bytes, 8) || !retainedReferenceQuoteAddV3(&quote, m.SharedContext.Bytes, 6) || b.Reserve(ctx, quote) != nil {
		return ErrSelectedConsumerV3
	}
	raw, err := readInventoryDescriptionReference(ctx, root, RetainedWorkspaceIndexPrefixV3, m.SharedIndex, custody)
	if err != nil {
		return err
	}
	index, err := ValidateRetainedWorkspaceIndexV3(raw, m)
	if err != nil {
		return err
	}
	h := sha256.New()
	total := 0
	for _, ref := range index.Chunks {
		raw, err = readInventoryDescriptionReference(ctx, root, RetainedWorkspaceChunkPrefixV3, ref, custody)
		if err != nil {
			return err
		}
		if len(raw) > m.SharedContext.Bytes-total {
			return ErrSelectedConsumerV3
		}
		total += len(raw)
		_, _ = h.Write(raw)
	}
	if total != m.SharedContext.Bytes || hex.EncodeToString(h.Sum(nil)) != m.SharedContext.ID {
		return ErrSelectedConsumerV3
	}
	return ctx.Err()
}

func prepareRetainedReferenceStageV3(ctx context.Context, root *publication.Root, v retainedWorkspaceStageDocument, run, lead, actor string, pins dw.HostPinsV2, limits dw.SuppliedResponseLimits, b *CallerBudgetV3, replay bool) (publication.StoredObject, uint64, error) {
	return prepareRetainedReferenceStage(ctx, root, v, run, lead, actor, pins, limits, b, replay, RetainedWorkspaceEvidenceVersionV3)
}

func prepareRetainedReferenceStage(ctx context.Context, root *publication.Root, v retainedWorkspaceStageDocument, run, lead, actor string, pins dw.HostPinsV2, limits dw.SuppliedResponseLimits, b *CallerBudgetV3, replay bool, schema string) (publication.StoredObject, uint64, error) {
	bad := func(e error) (publication.StoredObject, uint64, error) { return publication.StoredObject{}, 0, e }
	m, err := ValidateRetainedWorkspaceManifestV3(v.Packet, v.Unit, run, lead)
	if err != nil || v.Version != RetainedWorkspaceStageVersionV3 || v.Run != run || v.Lead != lead || v.Root != m.Root.Projection.Root || v.Seal != m.Seal || v.GlobalPartition != m.GlobalPartition || v.SealDigest != m.SealDigest || v.GroupingDigest != m.GroupingDigest || v.SourceCeiling != m.SourceCeiling {
		return bad(ErrSelectedConsumerV3)
	}
	if replay {
		if err = replayRetainedReferenceStageV3(ctx, root, m, b); err != nil {
			return bad(err)
		}
	}
	format := describerequest.FormatRetainedWorkspaceReferenceRequest
	switch schema {
	case RetainedWorkspaceEvidenceVersionV3:
	case RetainedWorkspaceEvidenceVersionV4:
		format = describerequest.FormatRetainedWorkspaceReferenceRequestV4
	default:
		return bad(ErrSelectedConsumerV3)
	}
	q, err := format(v.Unit, v.Packet, v.DeadlineMS, 1<<20)
	if err != nil {
		return bad(err)
	}
	return retainMixedSelectionSchema(ctx, root, run, lead, MixedFolderSelection{unit: v.Unit, request: q, trace: v.Packet}, actor, pins, limits, b, schema)
}

func replayRetainedReferenceStageV3(ctx context.Context, root *publication.Root, m RetainedWorkspaceRootManifestV3, b *CallerBudgetV3) error {
	return replayRetainedReferenceStageWithCustodyV3(ctx, root, m, b, nil)
}

func replayRetainedReferenceStageWithCustodyV3(ctx context.Context, root *publication.Root, m RetainedWorkspaceRootManifestV3, b *CallerBudgetV3, custody *[]inventoryDescriptionRead) error {
	// Standalone replay is intentionally stricter and more expensive than an
	// operation-owned Prepare. It never writes, stages, or silently repairs data.
	quote := uint64(32768)
	if b == nil || !retainedReferenceQuoteAddV3(&quote, m.Seal.Bytes, 16) || !retainedReferenceQuoteAddV3(&quote, m.GlobalPartition.Bytes, 16) || !retainedReferenceQuoteAddV3(&quote, m.SharedContext.Bytes, 16) || b.Reserve(ctx, quote) != nil {
		return ErrSelectedConsumerV3
	}
	raw, err := readInventoryDescriptionReference(ctx, root, retainedSealPrefix, m.Seal, custody)
	if err != nil {
		return err
	}
	seal, err := census.OpenMixedSeal(ctx, raw, m.SealDigest)
	if err != nil {
		return err
	}
	var collection census.MixedCollection
	if json.Unmarshal(raw, &collection) != nil {
		return ErrSelectedConsumerV3
	}
	raw, err = readInventoryDescriptionReference(ctx, root, retainedGroupingPrefix, m.GlobalPartition, custody)
	if err != nil {
		return err
	}
	group, err := census.OpenRetainedWorkspaceGrouping(ctx, seal, raw, m.GroupingDigest)
	if err != nil {
		return err
	}
	doc := group.Document()
	if m.RootIndex >= len(doc.Input.Roots) || !reflect.DeepEqual(m.Root, doc.Input.Roots[m.RootIndex]) {
		return ErrSelectedConsumerV3
	}
	correspondence, err := census.SelectedRootCorrespondence(ctx, seal, group)
	if err != nil {
		return err
	}
	shared := RetainedWorkspaceSharedContextV3{Version: RetainedWorkspaceSharedVersionV3, SourceVersion: m.SourceVersion, PolicyStatus: m.PolicyStatus, SourceCeiling: m.SourceCeiling, Completeness: m.Completeness, Absence: m.Absence, SealDigest: m.SealDigest, GroupingDigest: m.GroupingDigest, GlobalPartition: m.GlobalPartition, Partition: doc.Math.Partition, Relations: doc.Input.Dispositions, Facets: doc.Input.Occurrences.Facets, Members: make([]RetainedWorkspaceMemberContext, 0, len(doc.Input.Nodes))}
	found := false
	for _, node := range doc.Input.Nodes {
		if err = ctx.Err(); err != nil {
			return err
		}
		member := retainedMemberWithCorrespondence(collection, node, correspondence)
		shared.Members = append(shared.Members, member)
		if node.ID == m.Root.NodeID {
			if found || !reflect.DeepEqual(member.Unit, m.RootUnit) {
				return ErrSelectedConsumerV3
			}
			found = true
		}
	}
	raw, err = json.Marshal(shared)
	if err != nil || !found || len(raw) != m.SharedContext.Bytes || cat.NativeDigestV3(raw) != "sha256:"+m.SharedContext.ID {
		return ErrSelectedConsumerV3
	}
	stored, err := readInventoryDescriptionReference(ctx, root, RetainedWorkspaceSharedPrefixV3, m.SharedContext, custody)
	if err != nil || !bytes.Equal(raw, stored) {
		return ErrSelectedConsumerV3
	}
	return verifyRetainedWorkspaceReferencesV3(ctx, root, m, b, custody)
}
