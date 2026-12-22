package censusacquisition

// This projection is retained evidence, not a policy qualification or a live
// source owner. Native tokens, not Graph.Edges, own occurrence multiplicity.
import (
	"context"
	"errors"

	"lsp-trace/internal/graph"
	"lsp-trace/internal/lsp"
	sg "lsp-trace/internal/structuralgrouping"
)

const MixedGroupingInputVersion = sg.MixedGroupingInputVersion
const MixedGroupingInputVersionV2 = sg.MixedGroupingInputVersionV2
const MixedWeightPolicyV2 = sg.MixedWeightPolicyV2
const MixedIdentityOnlyDisposition = sg.MixedIdentityOnlyDisposition
const MixedEndpointPolicy = sg.MixedEndpointPolicy
const MixedWeightPolicy = sg.MixedWeightPolicy

type MixedEndpointWitness = sg.MixedEndpointWitness
type MixedGroupingNode = sg.MixedGroupingNode
type MixedGroupingDisposition = sg.MixedGroupingDisposition
type MixedGroupingRoot = sg.MixedGroupingRoot
type MixedGroupingInput = sg.MixedGroupingInput

func mixedNativeNode(i lsp.CallHierarchyItem) graph.Node { return sg.NativeNode(i) }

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
