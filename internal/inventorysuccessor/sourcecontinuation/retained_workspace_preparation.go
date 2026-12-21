package sourcecontinuation

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"

	census "lsp-trace/internal/censusacquisition"
	"lsp-trace/internal/describerequest"
	dw "lsp-trace/internal/describeworker"
	"lsp-trace/internal/programc"
	cat "lsp-trace/internal/provisionalfeaturecatalog"
	"lsp-trace/internal/publication"
	rc "lsp-trace/internal/retainedcontext"
	tp "lsp-trace/internal/targetpacket"
)

// V1 is permanently bound to the original exact-name/kind source matcher.
const RetainedWorkspaceStageVersion = "lsp-trace.retained-workspace-preparation-source.v1"
const RetainedWorkspaceStageVersionV2 = "lsp-trace.retained-workspace-preparation-source.v2"
const retainedSealPrefix = "retained-workspace-seal-"
const retainedGroupingPrefix = "retained-workspace-grouping-"
const retainedStagePrefix = "retained-workspace-stage-"

type RetainedWorkspaceStage struct {
	Lead   string
	Root   census.MixedRootRef
	Source publication.StoredObject
	Status string
}
type retainedWorkspaceStageDocument struct {
	Version, Run, Lead, SealDigest, GroupingDigest, SourceCeiling string
	Seal, GlobalPartition                                         publication.StoredObject
	Root                                                          census.MixedRootRef
	DeadlineMS                                                    int
	Unit                                                          tp.PrivateSourceUnit
	Packet                                                        json.RawMessage
}
type RetainedWorkspaceMemberContext = rc.RetainedWorkspaceMemberContext
type RetainedWorkspacePacket struct {
	Version, PolicyStatus, SourceCeiling, Completeness, Absence string
	Authority                                                   int
	Accepted                                                    bool
	GlobalPartition                                             publication.StoredObject
	GroupingDigest, SealDigest                                  string
	Root                                                        census.MixedGroupingRoot
	Partition                                                   programc.PartitionMathPrivate
	Members                                                     []RetainedWorkspaceMemberContext
	Relations                                                   []census.MixedGroupingDisposition
	Facets                                                      []census.MixedFacet
}

// StageRetainedWorkspaceInputs retains one seal and one global partition. It
// does not serialize an owner, mint source admission, or schedule acquisition.
func StageRetainedWorkspaceInputs(ctx context.Context, root *publication.Root, run string, seal census.MixedSeal, g census.RetainedWorkspaceGrouping, deadlineMS int) ([]RetainedWorkspaceStage, error) {
	return StageRetainedWorkspaceInputsForVersion(ctx, root, run, seal, g, deadlineMS, RetainedWorkspaceStageVersionV2)
}

// StageRetainedWorkspaceInputsForVersion makes source interpretation explicit.
// Either version may derive from unchanged historical seal/grouping bytes; this
// is not a new capture or a claim about the provider's analyzed revision.
func StageRetainedWorkspaceInputsForVersion(ctx context.Context, root *publication.Root, run string, seal census.MixedSeal, g census.RetainedWorkspaceGrouping, deadlineMS int, version string) ([]RetainedWorkspaceStage, error) {
	if version == RetainedWorkspaceStageVersionV3 {
		return stageRetainedWorkspaceReferenceV3(ctx, root, run, seal, g, deadlineMS)
	}
	if ctx == nil || root == nil || !durableID(run) || deadlineMS <= 0 || !retainedStageVersion(version) {
		return nil, ErrSelectedConsumerV3
	}
	checked, err := census.OpenRetainedWorkspaceGrouping(ctx, seal, g.Bytes(), g.Digest())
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
	var out []RetainedWorkspaceStage
	for i, r := range doc.Input.Roots {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		lead := fmt.Sprintf("retained-root-%06d", i)
		v, err := buildRetainedStageVersion(ctx, run, lead, seal, checked, sr, gr, r.Projection.Root, deadlineMS, version)
		if err != nil {
			return nil, err
		}
		raw, err := json.Marshal(v)
		if err != nil {
			return nil, err
		}
		ref, err := publication.StoreObject(root, retainedStagePrefix, raw)
		if err != nil {
			return nil, err
		}
		status := "READY"
		if v.Unit.Body == "" {
			status = "SOURCE_CONTEXT_UNAVAILABLE"
		}
		out = append(out, RetainedWorkspaceStage{lead, r.Projection.Root, ref, status})
	}
	return out, ctx.Err()
}

func retainedStageVersion(version string) bool {
	return version == RetainedWorkspaceStageVersion || version == RetainedWorkspaceStageVersionV2
}

func buildRetainedStageVersion(ctx context.Context, run, lead string, seal census.MixedSeal, g census.RetainedWorkspaceGrouping, sr, gr publication.StoredObject, ref census.MixedRootRef, deadlineMS int, version string) (retainedWorkspaceStageDocument, error) {
	if !retainedStageVersion(version) {
		return retainedWorkspaceStageDocument{}, errors.New("unknown retained preparation stage version")
	}
	v := retainedWorkspaceStageDocument{Version: version, Run: run, Lead: lead, SealDigest: seal.Digest(), GroupingDigest: g.Digest(), SourceCeiling: "ANALYZED_VERSION_UNVERIFIED", Seal: sr, GlobalPartition: gr, Root: ref, DeadlineMS: deadlineMS}
	doc := g.Document()
	index := -1
	for i, r := range doc.Input.Roots {
		if r.Projection.Root == ref {
			if index >= 0 {
				return v, errors.New("duplicate original root")
			}
			index = i
		}
	}
	if index < 0 || lead != fmt.Sprintf("retained-root-%06d", index) {
		return v, errors.New("retained original root/lead mismatch")
	}
	var c census.MixedCollection
	if err := json.Unmarshal(seal.Bytes(), &c); err != nil {
		return v, err
	}
	var correspondence census.RetainedSelectedRootCorrespondence
	packetVersion := "lsp-trace.retained-workspace-describe-packet.v1"
	if version == RetainedWorkspaceStageVersionV2 {
		var err error
		correspondence, err = census.SelectedRootCorrespondence(ctx, seal, g)
		if err != nil {
			return v, err
		}
		packetVersion = "lsp-trace.retained-workspace-describe-packet.v2"
	}
	packet := RetainedWorkspacePacket{Version: packetVersion, PolicyStatus: "CANDIDATE_UNQUALIFIED", SourceCeiling: v.SourceCeiling, Completeness: "UNKNOWN", Absence: "PROHIBITED", GlobalPartition: gr, GroupingDigest: g.Digest(), SealDigest: seal.Digest(), Root: doc.Input.Roots[index], Partition: doc.Math.Partition, Relations: doc.Input.Dispositions, Facets: doc.Input.Occurrences.Facets}
	for _, n := range doc.Input.Nodes {
		if err := ctx.Err(); err != nil {
			return v, err
		}
		m := rc.RetainedInventoryMember(c, n, correspondence)
		packet.Members = append(packet.Members, m)
		if n.ID == packet.Root.NodeID {
			v.Unit = m.Unit
		}
	}
	raw, err := json.Marshal(packet)
	if err != nil {
		return v, err
	}
	v.Packet = raw
	// The old wire formatter consumes this data-only unit, not a capability. Its
	// ID binds the entire new packet, including the same global partition reference.
	v.Unit.ID = cat.NativeDigestV3(raw)
	return v, nil
}

// PrepareRetainedWorkspaceInput is a new reader. The historical staged reader
// is unchanged. Every join is recomputed from the sealed bytes before producing
// the ordinary Describe wire contract and retained semantic evidence.
func PrepareRetainedWorkspaceInput(ctx context.Context, root *publication.Root, ref publication.StoredObject, run, lead, actor string, pins dw.HostPinsV2, limits dw.SuppliedResponseLimits, b *CallerBudgetV3) (publication.StoredObject, uint64, error) {
	bad := func(e error) (publication.StoredObject, uint64, error) { return publication.StoredObject{}, 0, e }
	if ctx == nil || root == nil || b == nil || !ref.Valid() || !durableID(run) || !smallSelectedV3(lead) || !smallSelectedV3(actor) || !limits.Valid() {
		return bad(ErrSelectedConsumerV3)
	}
	if err := ctx.Err(); err != nil {
		return bad(err)
	}
	raw, err := publication.ReadObject(root, retainedStagePrefix, ref)
	if err != nil {
		return bad(err)
	}
	var v retainedWorkspaceStageDocument
	if durableStrict(raw, &v) == nil && v.Version == RetainedWorkspaceStageVersionV3 {
		return prepareRetainedReferenceStageV3(ctx, root, v, run, lead, actor, pins, limits, b, true)
	}
	if durableStrict(raw, &v) != nil || !retainedStageVersion(v.Version) || v.SourceCeiling != "ANALYZED_VERSION_UNVERIFIED" || v.Run != run || v.Lead != lead || !v.GlobalPartition.Valid() {
		return bad(errors.New("retained preparation version/root/global partition join"))
	}
	sealBytes, err := publication.ReadObject(root, retainedSealPrefix, v.Seal)
	if err != nil {
		return bad(err)
	}
	seal, err := census.OpenMixedSeal(ctx, sealBytes, v.SealDigest)
	if err != nil {
		return bad(err)
	}
	groupBytes, err := publication.ReadObject(root, retainedGroupingPrefix, v.GlobalPartition)
	if err != nil {
		return bad(err)
	}
	group, err := census.OpenRetainedWorkspaceGrouping(ctx, seal, groupBytes, v.GroupingDigest)
	if err != nil {
		return bad(err)
	}
	expected, err := buildRetainedStageVersion(ctx, run, lead, seal, group, v.Seal, v.GlobalPartition, v.Root, v.DeadlineMS, v.Version)
	if err != nil {
		return bad(err)
	}
	canonical, err := json.Marshal(expected)
	if err != nil {
		return bad(err)
	}
	if !bytes.Equal(raw, canonical) {
		return bad(errors.New("retained preparation packet/source/root replay mismatch"))
	}
	if expected.Unit.Body == "" {
		return bad(errors.New("retained root source context unavailable"))
	}
	q, err := describerequest.FormatMixedFolderRequest(expected.Unit, expected.Packet, expected.DeadlineMS, 1<<20)
	if err != nil {
		return bad(err)
	}
	return retainMixedSelection(ctx, root, run, lead, MixedFolderSelection{unit: expected.Unit, request: q, trace: expected.Packet}, actor, pins, limits, b)
}
