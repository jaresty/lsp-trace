package censusacquisition

// This projection is retained evidence, not a policy qualification or a live
// source owner. Native tokens, not Graph.Edges, own occurrence multiplicity.
import (
	"context"
	"errors"

	"lsp-trace/internal/graph"
	"lsp-trace/internal/lsp"
	wa "lsp-trace/internal/workspaceacquisition"
)

const MixedGroupingInputVersion = "lsp-trace.retained-workspace-grouping-input.v1"
const MixedGroupingInputVersionV2 = "lsp-trace.retained-workspace-grouping-input.v2"
const MixedWeightPolicyV2 = "CANDIDATE_RAW_CALL_SITE_DR_NONIDENTITY_UNIT_V2"
const MixedIdentityOnlyDisposition = "IDENTITY_ONLY_EVIDENCE_NOT_WEIGHT"
const MixedEndpointPolicy = "EXACT_NODE_FIELDS_NAMESPACE_LANGUAGE_ENCODING_SUPPLIED_VERSION_BYTES_V1"
const MixedWeightPolicy = "CANDIDATE_RAW_CALL_SITE_DR_UNIT_V1"

type MixedEndpointWitness struct {
	ExecutionID, Role string
	Ordinal           int
}
type MixedGroupingNode struct {
	ID        string
	Node      graph.Node
	Source    wa.SourceIdentity
	Witnesses []MixedEndpointWitness
}
type MixedGroupingDisposition struct {
	Key                                MixedOccurrenceKey
	Kind, From, To, Disposition        string
	BindingExecutions                  []string
	WeightNumerator, WeightDenominator uint64
}
type MixedGroupingRoot struct {
	Projection          MixedRootProjection
	NodeID, Disposition string
}
type MixedGroupingInput struct {
	Version, SealDigest, EndpointPolicy, WeightPolicy, PolicyStatus string
	Authority                                                       int
	Accepted                                                        bool
	Completeness, Absence, SourceCeiling                            string
	Namespace                                                       wa.Namespace
	Nodes                                                           []MixedGroupingNode
	Roots                                                           []MixedGroupingRoot
	Occurrences                                                     MixedOccurrenceInput
	Dispositions                                                    []MixedGroupingDisposition
}

func mixedNativeNode(i lsp.CallHierarchyItem) graph.Node {
	return graph.NewNode(graph.Item{Name: i.Name, Kind: i.Kind, Detail: i.Detail, URI: i.URI, Range: graph.Range{Start: graph.Position(i.Range.Start), End: graph.Position(i.Range.End)}, SelectionRange: graph.Range{Start: graph.Position(i.SelectionRange.Start), End: graph.Position(i.SelectionRange.End)}})
}

// ProjectMixedGroupingInput validates the immutable seal before every projection.
// It never accepts detached caller-authored graph rows, opens a source file, or
// obtains a session capability. Missing independent bindings remain ledger gaps.
func ProjectMixedGroupingInput(ctx context.Context, seal MixedSeal) (MixedGroupingInput, error) {
	return ProjectMixedGroupingInputForVersion(ctx, seal, MixedGroupingInputVersion)
}

// ProjectMixedGroupingInputForVersion derives a new projection from the same
// immutable evidence. It never upgrades the seal's historical traversal policy.
func ProjectMixedGroupingInputForVersion(ctx context.Context, seal MixedSeal, version string) (MixedGroupingInput, error) {
	weight := MixedWeightPolicy
	switch version {
	case MixedGroupingInputVersion:
	case MixedGroupingInputVersionV2:
		weight = MixedWeightPolicyV2
	default:
		return MixedGroupingInput{}, errors.New("unknown mixed grouping input version")
	}
	out := MixedGroupingInput{Version: version, SealDigest: seal.Digest(), EndpointPolicy: MixedEndpointPolicy, WeightPolicy: weight, PolicyStatus: "CANDIDATE_UNQUALIFIED", Completeness: "UNKNOWN", Absence: "PROHIBITED", SourceCeiling: "ANALYZED_VERSION_UNVERIFIED"}
	occ, err := ConsumeMixedOccurrences(ctx, seal)
	if err != nil {
		return out, err
	}
	c, err := decodeMixed(seal.raw)
	if err != nil {
		return out, err
	}
	facts, err := nativeGroupingFacts(c)
	if err != nil {
		return out, err
	}
	return projectGroupingFacts(ctx, facts, occ, out)
}

func uniqueMixedStrings(in []string) []string {
	out := in[:0]
	for _, s := range in {
		if len(out) == 0 || out[len(out)-1] != s {
			out = append(out, s)
		}
	}
	return out
}
