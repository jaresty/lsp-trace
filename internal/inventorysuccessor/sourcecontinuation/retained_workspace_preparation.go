package sourcecontinuation

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"

	qt "lsp-trace/internal/adr0011querytarget"
	census "lsp-trace/internal/censusacquisition"
	"lsp-trace/internal/describerequest"
	dw "lsp-trace/internal/describeworker"
	"lsp-trace/internal/graph"
	"lsp-trace/internal/programc"
	cat "lsp-trace/internal/provisionalfeaturecatalog"
	"lsp-trace/internal/publication"
	rc "lsp-trace/internal/retainedcontext"
	"lsp-trace/internal/sourceposition"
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

// RetainedInventoryMember exposes the existing pure source-selection algorithm
// without staging, publication ownership, budgets or provider execution.
func RetainedInventoryMember(c census.MixedCollection, n census.MixedGroupingNode, correspondence census.RetainedSelectedRootCorrespondence) RetainedWorkspaceMemberContext {
	return retainedMemberWithCorrespondence(c, n, correspondence)
}

func retainedMember(c census.MixedCollection, n census.MixedGroupingNode) RetainedWorkspaceMemberContext {
	return retainedMemberWithCorrespondence(c, n, census.RetainedSelectedRootCorrespondence{})
}

func retainedMemberWithCorrespondence(c census.MixedCollection, n census.MixedGroupingNode, correspondence census.RetainedSelectedRootCorrespondence) RetainedWorkspaceMemberContext {
	out := RetainedWorkspaceMemberContext{NodeID: n.ID, Status: "DOCUMENT_SYMBOL_OR_SOURCE_UNAVAILABLE"}
	for _, s := range c.AllSources() {
		if s.Supply.URI != n.Node.URI || s.Language != n.Source.LanguageID || int64(s.Supply.DocumentVersion) != n.Source.Version || cat.NativeDigestV3(s.Supply.Content) != n.Source.ContentSHA256 || s.Encoding != c.Namespace.PositionEncoding {
			continue
		}
		for _, e := range c.Executions {
			if e.Query.Method != "textDocument/documentSymbol" || e.Query.Source != n.Source || e.Result.Outcome != "SUCCESS" || e.Pair == nil {
				continue
			}
			q := qt.Query{OccurrenceID: n.ID, URI: n.Node.URI, Encoding: s.Encoding, DocumentVersion: fmt.Sprint(n.Source.Version), SourceDigest: n.Source.ContentSHA256, SessionID: c.Namespace.SessionID, Generation: c.Namespace.Generation, Line: n.Node.SelectionRange.Start.Line, Character: n.Node.SelectionRange.Start.Character}
			sym, err := qt.SelectDocumentSymbolCandidateV1(q, e.Pair.Result)
			if err != nil {
				continue
			}
			sr := graph.Range{Start: graph.Position(sym.SelectionRange.Start), End: graph.Position(sym.SelectionRange.End)}
			if sr != n.Node.SelectionRange || (sym.SymbolName != n.Node.Name || sym.SymbolKind != n.Node.Kind) && !correspondence.Matches(n.ID, e.ID, sym) {
				continue
			}
			start, end, err := sourceposition.Offsets(s.Supply.Content, s.Encoding, sourceposition.Range{Start: sourceposition.Position(sym.DisplayRange.Start), End: sourceposition.Position(sym.DisplayRange.End)})
			if err != nil || end <= start {
				out.Status = "SOURCE_RANGE_UNAVAILABLE"
				continue
			}
			out.DocumentSymbolExecution = e.ID
			out.Unit = tp.PrivateSourceUnit{Version: tp.PrivateSourceVersion, InputID: n.ID, URI: n.Node.URI, SourceDigest: n.Source.ContentSHA256, Revision: n.Source.ContentSHA256, Privacy: "RETAINED_SUPPLIED_BYTES", Workspace: c.Discovery.Discovery.Workspace, SessionID: c.Namespace.SessionID, Generation: c.Namespace.Generation, DocumentVersion: q.DocumentVersion, PositionEncoding: s.Encoding, SymbolID: sym.SymbolID, DisplayRange: sym.DisplayRange, SelectionRange: sym.SelectionRange, Body: string(s.Supply.Content[start:end]), ClaimCeiling: tp.PrivateSourceCeiling}
			out.Status = "SERVER_REPORTED_DISPLAY_RANGE;ANALYZED_VERSION_UNVERIFIED"
			if sym.DisplayRange == sym.SelectionRange {
				out.Status = "IDENTIFIER_ONLY_DISPLAY;FULL_DEFINITION_CONTEXT_UNAVAILABLE"
			}
			return out
		}
	}
	return out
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
		m := retainedMemberWithCorrespondence(c, n, correspondence)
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
