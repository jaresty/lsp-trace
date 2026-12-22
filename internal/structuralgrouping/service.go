package structuralgrouping

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"lsp-trace/internal/programc"
)

// Parameters are reported exactly. Zero MaxNodes/MaxOccurrences means no
// additional computation cap; evidence acquisition bounds remain in Evidence.
type Parameters struct {
	Seed                     uint64
	Resolution               float64
	MaxNodes, MaxOccurrences int
	PageRankTopK, HubTopK    int
}
type Document struct {
	Version                                      string
	Status, Completeness, Absence, SourceCeiling string
	Authority                                    int
	Accepted                                     bool
	EvidenceKind, EvidenceSHA256                 string
	Evidence                                     []byte
	Parameters                                   Parameters
	Input                                        MixedGroupingInput
	Math                                         programc.RetainedWorkspaceMath
	Boundary                                     *BoundaryMeasurements
	BoundaryStatus                               string
}

const ResultVersion = "lsp-trace.structural-grouping-result.v1"

// BoundaryMeasurements copies kernel measurements without republishing its
// classic V5/profile bindings. Evidence, projection and parameters are bound by
// the enclosing Document; no native SourceIdentity or custody is invented.
type BoundaryMeasurements struct {
	Version, Outcome                              string
	Request                                       programc.BoundaryRequest
	Policy                                        programc.BoundaryPolicySpec
	RankPolicies                                  []string
	PageRank                                      programc.BoundaryPageRank
	Accounting                                    programc.BoundaryAccounting
	Communities                                   []programc.BoundaryCommunity
	HighCentralityCrossingNodes, HubCrossingNodes []programc.BoundaryNodeScore
	Bridges, ArticulationPoints                   []string
	CrossingWitnesses                             []programc.CrossingWitness
	ClaimCeiling                                  string
}

func boundaryMeasurements(b *programc.BoundaryArtifact) *BoundaryMeasurements {
	if b == nil {
		return nil
	}
	return &BoundaryMeasurements{Version: "lsp-trace.structural-boundary.v1", Outcome: b.Outcome, Request: b.Request, Policy: b.Policy, RankPolicies: b.RankPolicies, PageRank: b.PageRank, Accounting: b.Accounting, Communities: b.Communities, HighCentralityCrossingNodes: b.HighCentralityCrossingNodes, HubCrossingNodes: b.HubCrossingNodes, Bridges: b.Bridges, ArticulationPoints: b.ArticulationPoints, CrossingWitnesses: b.CrossingWitnesses, ClaimCeiling: b.ClaimCeiling}
}

// Result is immutable in-process. Rendering consumes a copy, not a mutable
// proposal or a second interpretation of the acquisition relation graph.
type Result struct{ raw []byte }

func (r Result) Bytes() []byte      { return bytes.Clone(r.raw) }
func (r Result) Document() Document { var d Document; _ = json.Unmarshal(r.raw, &d); return d }
func Digest(raw []byte) string      { return fmt.Sprintf("sha256:%x", sha256.Sum256(raw)) }

func units(in MixedGroupingInput) ([]string, []programc.RetainedWorkspaceUnit, error) {
	var nodes []string
	for _, n := range in.Nodes {
		nodes = append(nodes, n.ID)
	}
	var units []programc.RetainedWorkspaceUnit
	for _, d := range in.Dispositions {
		if d.Disposition != "INCLUDED_UNIT" {
			continue
		}
		if d.WeightNumerator != 1 || d.WeightDenominator != 1 {
			return nil, nil, errors.New("candidate unit policy mismatch")
		}
		key, err := json.Marshal(d.Key)
		if err != nil {
			return nil, nil, err
		}
		units = append(units, programc.RetainedWorkspaceUnit{Identity: string(key), From: d.From, To: d.To})
	}
	return nodes, units, nil
}
func calculate(ctx context.Context, in MixedGroupingInput, p Parameters) (programc.RetainedWorkspaceMath, *programc.BoundaryArtifact, error) {
	nodes, u, err := units(in)
	if err != nil {
		return programc.RetainedWorkspaceMath{}, nil, err
	}
	var boundary *programc.BoundaryRequest
	if p.PageRankTopK != 0 || p.HubTopK != 0 {
		if p.PageRankTopK < 1 || p.HubTopK < 1 {
			return programc.RetainedWorkspaceMath{}, nil, errors.New("positive boundary top-k required")
		}
		// A requested top-k is a selection maximum, not a requirement to invent nodes.
		if len(nodes) > 0 {
			boundary = &programc.BoundaryRequest{PageRankTopK: min(p.PageRankTopK, len(nodes)), HubTopK: min(p.HubTopK, len(nodes))}
		}
	}
	return programc.ComputeStructuralCandidate(ctx, nodes, u, programc.StructuralParameters{Seed: p.Seed, Resolution: p.Resolution, MaxNodes: p.MaxNodes, MaxOccurrences: p.MaxOccurrences}, boundary)
}
func Partition(ctx context.Context, in MixedGroupingInput, p Parameters) (programc.RetainedWorkspaceMath, error) {
	m, _, err := calculate(ctx, in, p)
	return m, err
}
func Compute(ctx context.Context, in MixedGroupingInput, kind string, evidence []byte, p Parameters) (Result, error) {
	if ctx == nil {
		return Result{}, errors.New("context required")
	}
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	if in.Version != InputVersion || in.WeightPolicy != MixedWeightPolicyV2 || in.Authority != 0 || in.Accepted || in.Completeness != "UNKNOWN" || in.Absence != "PROHIBITED" || in.SourceCeiling != "ANALYZED_VERSION_UNVERIFIED" || kind == "" || len(evidence) == 0 {
		return Result{}, errors.New("structural result requires bounded provisional input and original evidence")
	}
	m, b, err := calculate(ctx, in, p)
	if err != nil {
		return Result{}, err
	}
	status := "NOT_REQUESTED"
	if p.PageRankTopK > 0 {
		status = "NO_ELIGIBLE_ENDPOINTS"
		if b != nil {
			status = "COMPUTED"
		}
	}
	d := Document{Version: ResultVersion, Status: "PROVISIONAL", Completeness: "UNKNOWN", Absence: "PROHIBITED", SourceCeiling: "ANALYZED_VERSION_UNVERIFIED", EvidenceKind: kind, EvidenceSHA256: Digest(evidence), Evidence: bytes.Clone(evidence), Parameters: p, Input: in, Math: m, Boundary: boundaryMeasurements(b), BoundaryStatus: status}
	raw, err := json.Marshal(d)
	return Result{raw: raw}, err
}
