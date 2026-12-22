package censusacquisition

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"lsp-trace/internal/programc"
	sg "lsp-trace/internal/structuralgrouping"
)

const RetainedWorkspaceGroupingVersion = "lsp-trace.retained-workspace-mixed-grouping.v1"
const RetainedWorkspaceGroupingVersionV2 = "lsp-trace.retained-workspace-mixed-grouping.v2"

type RetainedWorkspaceGroupingDocument struct {
	Status, Completeness, Absence                                   string
	Authority                                                       int
	Accepted                                                        bool
	Version, PolicyStatus, ClaimCeiling, InputDigest, NumericPolicy string
	Input                                                           MixedGroupingInput
	Math                                                            programc.RetainedWorkspaceMath
	Shared                                                          *sg.Document `json:",omitempty"`
}

// An opaque candidate evaluation result, never a qualified admission receipt.
type RetainedWorkspaceGrouping struct {
	raw    []byte
	digest string
}

func (g RetainedWorkspaceGrouping) Bytes() []byte  { return bytes.Clone(g.raw) }
func (g RetainedWorkspaceGrouping) Digest() string { return g.digest }
func (g RetainedWorkspaceGrouping) Document() RetainedWorkspaceGroupingDocument {
	var d RetainedWorkspaceGroupingDocument
	_ = json.Unmarshal(g.raw, &d)
	return d
}

// GroupRetainedWorkspaceMixed joins all batches before exactly one candidate
// partition. Public policy admission remains disabled and historically frozen.
func GroupRetainedWorkspaceMixed(ctx context.Context, seal MixedSeal) (RetainedWorkspaceGrouping, error) {
	return GroupRetainedWorkspaceMixedForVersion(ctx, seal, RetainedWorkspaceGroupingVersion)
}

// GroupRetainedWorkspaceMixedForVersion makes projection policy an explicit
// derivative choice. Existing callers and historical V1 bytes stay on V1.
func GroupRetainedWorkspaceMixedForVersion(ctx context.Context, seal MixedSeal, version string) (RetainedWorkspaceGrouping, error) {
	inputVersion := MixedGroupingInputVersion
	switch version {
	case RetainedWorkspaceGroupingVersion:
	case RetainedWorkspaceGroupingVersionV2:
		inputVersion = MixedGroupingInputVersionV2
	default:
		return RetainedWorkspaceGrouping{}, errors.New("unknown retained grouping version")
	}
	in, err := ProjectMixedGroupingInputForVersion(ctx, seal, inputVersion)
	if err != nil {
		return RetainedWorkspaceGrouping{}, err
	}
	math, err := PartitionGroupingInput(ctx, in)
	if err != nil {
		return RetainedWorkspaceGrouping{}, err
	}
	rawInput, err := json.Marshal(in)
	if err != nil {
		return RetainedWorkspaceGrouping{}, err
	}
	d := RetainedWorkspaceGroupingDocument{Status: "PROVISIONAL", Completeness: "UNKNOWN", Absence: "PROHIBITED", Version: version, PolicyStatus: "CANDIDATE_UNQUALIFIED", ClaimCeiling: "PROVISIONAL;AUTHORITY_0;ACCEPTED_FALSE;COMPLETENESS_UNKNOWN;ABSENCE_PROHIBITED;ANALYZED_VERSION_UNVERIFIED;NO_PUBLIC_ADMISSION", InputDigest: rawDigest(rawInput), NumericPolicy: programc.RetainedWorkspaceNumericPolicy, Input: in, Math: math}
	raw, err := json.Marshal(d)
	if err != nil {
		return RetainedWorkspaceGrouping{}, err
	}
	return RetainedWorkspaceGrouping{raw, rawDigest(raw)}, nil
}

// PartitionGroupingInput is the common exact-unit-to-Leiden projection. It does
// not confer custody, policy qualification or semantic feature acceptance.
func PartitionGroupingInput(ctx context.Context, in MixedGroupingInput) (programc.RetainedWorkspaceMath, error) {
	// Historical formats explicitly retain their fixed seed and resolution.
	return sg.Partition(ctx, in, sg.Parameters{Seed: 1, Resolution: 1})
}

// Opening checks exact replay, including the root/source/policy joins, raw
// ordinal disposition, mass, fixed seed and partition. A resealed tamper fails.
func OpenRetainedWorkspaceGrouping(ctx context.Context, seal MixedSeal, raw []byte, digest string) (RetainedWorkspaceGrouping, error) {
	if rawDigest(raw) != digest {
		return RetainedWorkspaceGrouping{}, errors.New("retained grouping digest mismatch")
	}
	var header struct{ Version string }
	if err := json.Unmarshal(raw, &header); err != nil {
		return RetainedWorkspaceGrouping{}, err
	}
	var expected RetainedWorkspaceGrouping
	var err error
	if header.Version == RetainedWorkspaceGroupingVersionV3 {
		var d RetainedWorkspaceGroupingDocument
		if err = json.Unmarshal(raw, &d); err != nil {
			return RetainedWorkspaceGrouping{}, err
		}
		if d.Shared == nil {
			return RetainedWorkspaceGrouping{}, errors.New("missing shared grouping result")
		}
		expected, err = SharedRetainedGrouping(ctx, seal, d.Shared.Parameters)
	} else {
		expected, err = GroupRetainedWorkspaceMixedForVersion(ctx, seal, header.Version)
	}
	if err != nil {
		return RetainedWorkspaceGrouping{}, err
	}
	if !bytes.Equal(expected.raw, raw) {
		return RetainedWorkspaceGrouping{}, errors.New("retained grouping replay mismatch")
	}
	return expected, nil
}
