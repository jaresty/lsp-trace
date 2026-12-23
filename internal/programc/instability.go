package programc

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"math/big"
	"reflect"
	"sort"

	"lsp-trace/internal/schema"
)

const InstabilityVersion = "lsp-trace.community-instability.v1"
const InstabilityVersionV2 = "lsp-trace.community-instability.v2"
const InstabilityVersionV3 = "lsp-trace.community-instability.v3"
const InstabilityPolicyVersion = "program-c-a-08-instability/v1"
const InstabilityClaimCeiling = "STABLE means only that the declared metrics met the declared thresholds for the exact bound graph, projection, implementation, parameters, seeds, and completed runs. It is label-independent, structural, and not a universal stability or semantic-community claim."
const InstabilityClaimCeilingV2 = "The outcome reports only whether the declared metrics met the declared thresholds for the exact bound graph, projection, implementation, parameters, seeds, and completed runs: STABLE means they met them, UNSTABLE means at least one completed comparison did not meet them, and INCOMPLETE means blocked comparisons prevented a complete determination. It is label-independent, structural, and not a universal stability or semantic-community claim."
const InstabilityClaimCeilingV3 = "The outcome reports only whether the declared metrics completed under the exact bound graph, projection, implementation, parameters, seeds, completed runs, and frozen matching resource policy. INCOMPLETE includes comparisons blocked by that policy. It is label-independent, structural, and not a universal stability or semantic-community claim."
const InstabilityStructuralCeiling = "Structural output does not establish feature identity, ownership, architecture, runtime execution, whole-source completeness, producer authentication, permission, production authority, or stability beyond the exact compared runs."

const instabilityMaxRuns = 300
const instabilityMaxPairs = 44850
const instabilityMaxMatchingWork = 1000000

type InstabilityPolicySpec struct {
	Version         string `json:"version"`
	Matching        string `json:"matching"`
	TieBreak        string `json:"tie_break"`
	PairOrder       string `json:"pair_order"`
	MissingNodes    string `json:"missing_nodes"`
	Arithmetic      string `json:"arithmetic"`
	MaxRuns         int    `json:"max_runs"`
	MaxPairs        int    `json:"max_pairs"`
	MaxMatchingWork int    `json:"max_matching_work"`
}

var InstabilityPolicy = InstabilityPolicySpec{
	Version:      InstabilityPolicyVersion,
	Matching:     "maximum-total-exact-jaccard-one-to-one-with-explicit-unmatched-sentinels/v1",
	TieBreak:     "lexicographic-left-member-set-then-right-member-set/v1",
	PairOrder:    "descending-score-then-left-member-set-then-right-member-set/v1",
	MissingNodes: "explicit-singleton-missing-side-bins/v1",
	Arithmetic:   "Go-binary64-log2-canonical-node-order/v1",
	MaxRuns:      instabilityMaxRuns, MaxPairs: instabilityMaxPairs, MaxMatchingWork: instabilityMaxMatchingWork,
}

func InstabilityPolicyBytes() []byte { return canonicalInstability(InstabilityPolicy) }
func InstabilityPolicyDigest() string {
	return instabilityHash(InstabilityVersion+":policy", InstabilityPolicy)
}

type InstabilityIdentity struct {
	AdmittedGraphSHA256       string `json:"admitted_graph_sha256"`
	ProjectionSHA256          string `json:"projection_sha256"`
	ProjectionPolicyID        string `json:"projection_policy_id"`
	AlgorithmName             string `json:"algorithm_name"`
	AlgorithmVersion          string `json:"algorithm_version"`
	ParametersCanonicalSHA256 string `json:"parameters_canonical_sha256"`
	ResourcePolicySHA256      string `json:"resource_policy_sha256"`
}

type InstabilityThresholds struct {
	NodeReassignmentRateMax       float64 `json:"node_reassignment_rate_max"`
	UnmatchedCommunityRateMax     float64 `json:"unmatched_community_rate_max"`
	VariationOfInformationBitsMax float64 `json:"variation_of_information_bits_max"`
	PairwiseJaccardMinimumMin     float64 `json:"pairwise_jaccard_minimum_min"`
}

var exactInstabilityThresholds = InstabilityThresholds{0.05, 0.05, 0.10, 0.80}

type InstabilityRun struct {
	RunID             string
	Seed              uint64
	Status            string // COMPLETE, FAILED, or INCOMPLETE.
	Community         Outcome
	CommunityArtifact []byte
	BoundaryArtifact  []byte
	BoundaryRequest   BoundaryRequest
}

type InstabilityRequest struct {
	Identity      InstabilityIdentity
	DeclaredSeeds []uint64
	Runs          []InstabilityRun
}

type InstabilityAccounting struct {
	DeclaredSeedCount  int `json:"declared_seed_count"`
	DeclaredRunCount   int `json:"declared_run_count"`
	CompletedRunCount  int `json:"completed_run_count"`
	FailedRunCount     int `json:"failed_run_count"`
	IncompleteRunCount int `json:"incomplete_run_count"`
	ExpectedPairCount  int `json:"expected_pair_count"`
	CompletedPairCount int `json:"completed_pair_count"`
	BlockedPairCount   int `json:"blocked_pair_count"`
}

type InstabilityPair struct {
	LeftRunID                             string  `json:"left_run_id"`
	RightRunID                            string  `json:"right_run_id"`
	LeftCommunityArtifactSHA256           string  `json:"left_community_artifact_sha256,omitempty"`
	RightCommunityArtifactSHA256          string  `json:"right_community_artifact_sha256,omitempty"`
	Outcome                               string  `json:"outcome"`
	NodeReassignmentNumerator             int     `json:"node_reassignment_numerator"`
	NodeReassignmentDenominator           int     `json:"node_reassignment_denominator"`
	UnmatchedCommunityNumerator           int     `json:"unmatched_community_numerator"`
	UnmatchedCommunityDenominator         int     `json:"unmatched_community_denominator"`
	VariationOfInformationBits            float64 `json:"variation_of_information_bits"`
	VariationOfInformationNodeDenominator int     `json:"variation_of_information_node_denominator"`
	PairwiseJaccardMinimum                float64 `json:"pairwise_jaccard_minimum"`
	PairwiseJaccardMedian                 float64 `json:"pairwise_jaccard_median"`
	PairwiseJaccardMean                   float64 `json:"pairwise_jaccard_mean"`
	MatchedPairDenominator                int     `json:"matched_pair_denominator"`
	Reason                                string  `json:"reason,omitempty"`
}

type InstabilityPairV3 struct {
	LeftRunID                             string   `json:"left_run_id"`
	RightRunID                            string   `json:"right_run_id"`
	LeftCommunityArtifactSHA256           string   `json:"left_community_artifact_sha256,omitempty"`
	RightCommunityArtifactSHA256          string   `json:"right_community_artifact_sha256,omitempty"`
	Outcome                               string   `json:"outcome"`
	GuardKind                             string   `json:"guard_kind,omitempty"`
	MatchingSmallerCommunityCount         int      `json:"matching_smaller_community_count,omitempty"`
	MatchingLargerCommunityCount          int      `json:"matching_larger_community_count,omitempty"`
	MatchingStateCount                    *uint64  `json:"matching_state_count,omitempty"`
	MatchingWork                          *uint64  `json:"matching_work,omitempty"`
	MatchingWorkLimit                     int      `json:"matching_work_limit,omitempty"`
	NodeReassignmentNumerator             *int     `json:"node_reassignment_numerator,omitempty"`
	NodeReassignmentDenominator           *int     `json:"node_reassignment_denominator,omitempty"`
	UnmatchedCommunityNumerator           *int     `json:"unmatched_community_numerator,omitempty"`
	UnmatchedCommunityDenominator         *int     `json:"unmatched_community_denominator,omitempty"`
	VariationOfInformationBits            *float64 `json:"variation_of_information_bits,omitempty"`
	VariationOfInformationNodeDenominator *int     `json:"variation_of_information_node_denominator,omitempty"`
	PairwiseJaccardMinimum                *float64 `json:"pairwise_jaccard_minimum,omitempty"`
	PairwiseJaccardMedian                 *float64 `json:"pairwise_jaccard_median,omitempty"`
	PairwiseJaccardMean                   *float64 `json:"pairwise_jaccard_mean,omitempty"`
	MatchedPairDenominator                *int     `json:"matched_pair_denominator,omitempty"`
	Reason                                string   `json:"reason,omitempty"`
}

type InstabilityAccountingV3 struct {
	DeclaredSeedCount                int `json:"declared_seed_count"`
	DeclaredRunCount                 int `json:"declared_run_count"`
	CompletedRunCount                int `json:"completed_run_count"`
	FailedRunCount                   int `json:"failed_run_count"`
	IncompleteRunCount               int `json:"incomplete_run_count"`
	ExpectedPairCount                int `json:"expected_pair_count"`
	CompletedPairCount               int `json:"completed_pair_count"`
	BlockedIncompleteRunPairCount    int `json:"blocked_incomplete_run_pair_count"`
	BlockedFailedRunPairCount        int `json:"blocked_failed_run_pair_count"`
	BlockedMatchingResourcePairCount int `json:"blocked_matching_resource_pair_count"`
}

type InstabilityArtifactV3 struct {
	SchemaVersion          string                  `json:"schema_version"`
	ComparisonIdentity     InstabilityIdentity     `json:"comparison_identity"`
	Outcome                string                  `json:"outcome"`
	Thresholds             InstabilityThresholds   `json:"thresholds"`
	PolicyVersion          string                  `json:"policy_version"`
	Policy                 InstabilityPolicySpec   `json:"policy"`
	PolicySHA256           string                  `json:"policy_sha256"`
	RunAccounting          InstabilityAccountingV3 `json:"run_accounting"`
	PairwiseComparisons    []InstabilityPairV3     `json:"pairwise_comparisons"`
	ClaimCeiling           string                  `json:"claim_ceiling"`
	StructuralClaimCeiling string                  `json:"structural_claim_ceiling"`
}

type InstabilityArtifact struct {
	SchemaVersion          string                `json:"schema_version"`
	ComparisonIdentity     InstabilityIdentity   `json:"comparison_identity"`
	Outcome                string                `json:"outcome"`
	Thresholds             InstabilityThresholds `json:"thresholds"`
	PolicyVersion          string                `json:"policy_version"`
	Policy                 InstabilityPolicySpec `json:"policy"`
	PolicySHA256           string                `json:"policy_sha256"`
	RunAccounting          InstabilityAccounting `json:"run_accounting"`
	PairwiseComparisons    []InstabilityPair     `json:"pairwise_comparisons"`
	ClaimCeiling           string                `json:"claim_ceiling"`
	StructuralClaimCeiling string                `json:"structural_claim_ceiling"`
}

func canonicalInstability(v any) []byte {
	b, _ := json.Marshal(v)
	var x any
	d := json.NewDecoder(bytes.NewReader(b))
	d.UseNumber()
	_ = d.Decode(&x)
	b, _ = json.Marshal(x)
	return b
}
func instabilityHash(domain string, v any) string {
	b := canonicalInstability(v)
	s := sha256.Sum256(append(append([]byte(domain), 0), b...))
	return "sha256:" + hex.EncodeToString(s[:])
}
func rawSHA(raw []byte) string { s := sha256.Sum256(raw); return "sha256:" + hex.EncodeToString(s[:]) }

// ComputeInstabilityV5 constructs the exact three-replay-per-seed A-08 campaign
// from admitted Graph Provenance V5 bytes. It does not infer semantic labels.
func ComputeInstabilityV5(input []byte, declaredSeeds []uint64, algorithmVersion, parametersSHA256, resourcePolicySHA256 string) (InstabilityArtifact, error) {
	return computeInstabilityFromGraphProvenanceV5(input, declaredSeeds, algorithmVersion, parametersSHA256, resourcePolicySHA256, "v1", ComputeInstability)
}

// ComputeInstabilityV2FromGraphProvenanceV5 constructs the v2 instability artifact
// from admitted Graph Provenance V5 bytes. It does not infer semantic labels.
func ComputeInstabilityV2FromGraphProvenanceV5(input []byte, declaredSeeds []uint64, algorithmVersion, parametersSHA256, resourcePolicySHA256 string) (InstabilityArtifact, error) {
	return computeInstabilityFromGraphProvenanceV5(input, declaredSeeds, algorithmVersion, parametersSHA256, resourcePolicySHA256, "v2", ComputeInstabilityV2)
}

func computeInstabilityFromGraphProvenanceV5(input []byte, declaredSeeds []uint64, algorithmVersion, parametersSHA256, resourcePolicySHA256, schemaVersion string, compute func(InstabilityRequest) (InstabilityArtifact, error)) (InstabilityArtifact, error) {
	if algorithmVersion != AlgorithmVersion {
		return InstabilityArtifact{}, fmt.Errorf("algorithm_version must identify the current upstream numerical policy: %s", AlgorithmVersion)
	}
	seeds := append([]uint64(nil), declaredSeeds...)
	sort.Slice(seeds, func(i, j int) bool { return seeds[i] < seeds[j] })
	r := InstabilityRequest{DeclaredSeeds: seeds}
	for _, seed := range seeds {
		for replay := 0; replay < 3; replay++ {
			o, failure := Compute(input, seed)
			if failure != nil {
				return InstabilityArtifact{}, failure
			}
			if len(r.Runs) == 0 {
				r.Identity = InstabilityIdentity{AdmittedGraphSHA256: o.Source.InputSHA256, ProjectionSHA256: ProfileDigest, ProjectionPolicyID: ProfileID, AlgorithmName: o.Algorithm, AlgorithmVersion: algorithmVersion, ParametersCanonicalSHA256: parametersSHA256, ResourcePolicySHA256: resourcePolicySHA256}
			}
			communityBytes, err := BuildCommunityArtifact(o, r.Identity)
			if err != nil {
				return InstabilityArtifact{}, err
			}
			boundaryRequest := BoundaryRequest{PageRankTopK: 1, HubTopK: 1}
			boundary, err := ComputeBoundary(o, boundaryRequest)
			if err != nil {
				return InstabilityArtifact{}, err
			}
			boundaryBytes, err := json.Marshal(boundary)
			if err != nil {
				return InstabilityArtifact{}, err
			}
			r.Runs = append(r.Runs, InstabilityRun{RunID: fmt.Sprintf("seed-%020d-replay-%d", seed, replay+1), Seed: seed, Status: "COMPLETE", Community: o, CommunityArtifact: communityBytes, BoundaryArtifact: boundaryBytes, BoundaryRequest: boundaryRequest})
		}
	}
	a, err := compute(r)
	if err != nil {
		return InstabilityArtifact{}, err
	}
	raw, err := json.Marshal(a)
	if err != nil {
		return InstabilityArtifact{}, err
	}
	if _, err = schema.ValidateFor(raw, schema.FamilyCommunityInstability, schemaVersion); err != nil {
		return InstabilityArtifact{}, err
	}
	return a, nil
}

func ComputeInstability(r InstabilityRequest) (InstabilityArtifact, error) {
	return computeInstability(r, InstabilityVersion, InstabilityClaimCeiling, comparePartitions)
}

func ComputeInstabilityV2(r InstabilityRequest) (InstabilityArtifact, error) {
	return computeInstability(r, InstabilityVersionV2, InstabilityClaimCeilingV2, comparePartitionsCanonical)
}

func ComputeInstabilityV3(r InstabilityRequest) (InstabilityArtifactV3, error) {
	a := InstabilityArtifactV3{SchemaVersion: InstabilityVersionV3, ComparisonIdentity: r.Identity, Outcome: "STABLE", Thresholds: exactInstabilityThresholds, PolicyVersion: InstabilityPolicyVersion, Policy: InstabilityPolicy, PolicySHA256: InstabilityPolicyDigest(), PairwiseComparisons: []InstabilityPairV3{}, ClaimCeiling: InstabilityClaimCeilingV3, StructuralClaimCeiling: InstabilityStructuralCeiling}
	if err := validateInstabilityRequest(r); err != nil {
		return InstabilityArtifactV3{}, err
	}
	runs := append([]InstabilityRun(nil), r.Runs...)
	sort.Slice(runs, func(i, j int) bool { return runs[i].RunID < runs[j].RunID })
	a.RunAccounting.DeclaredSeedCount = len(r.DeclaredSeeds)
	a.RunAccounting.DeclaredRunCount = len(runs)
	a.RunAccounting.ExpectedPairCount = len(runs) * (len(runs) - 1) / 2
	for _, run := range runs {
		switch run.Status {
		case "COMPLETE":
			a.RunAccounting.CompletedRunCount++
		case "FAILED":
			a.RunAccounting.FailedRunCount++
		case "INCOMPLETE":
			a.RunAccounting.IncompleteRunCount++
		}
	}
	for i := 0; i < len(runs); i++ {
		for j := i + 1; j < len(runs); j++ {
			p := InstabilityPairV3{LeftRunID: runs[i].RunID, RightRunID: runs[j].RunID}
			if runs[i].Status == "FAILED" || runs[j].Status == "FAILED" {
				p.Outcome, p.Reason = "BLOCKED_FAILED_RUN", "incident run failed"
				a.RunAccounting.BlockedFailedRunPairCount++
			} else if runs[i].Status == "INCOMPLETE" || runs[j].Status == "INCOMPLETE" {
				p.Outcome, p.Reason = "BLOCKED_INCOMPLETE_RUN", "incident run incomplete"
				a.RunAccounting.BlockedIncompleteRunPairCount++
			} else {
				var err error
				p, err = comparePartitionsV3(runs[i], runs[j])
				if err != nil {
					return InstabilityArtifactV3{}, err
				}
				if p.Outcome == "BLOCKED_MATCHING_RESOURCE" {
					a.RunAccounting.BlockedMatchingResourcePairCount++
				} else {
					a.RunAccounting.CompletedPairCount++
					if p.Outcome == "UNSTABLE" {
						a.Outcome = "UNSTABLE"
					}
				}
			}
			a.PairwiseComparisons = append(a.PairwiseComparisons, p)
		}
	}
	if a.RunAccounting.BlockedIncompleteRunPairCount+a.RunAccounting.BlockedFailedRunPairCount+a.RunAccounting.BlockedMatchingResourcePairCount > 0 {
		a.Outcome = "INCOMPLETE"
	}
	return a, nil
}

func computeInstability(r InstabilityRequest, schemaVersion, claimCeiling string, compare func(InstabilityRun, InstabilityRun) (InstabilityPair, error)) (InstabilityArtifact, error) {
	a := InstabilityArtifact{SchemaVersion: schemaVersion, ComparisonIdentity: r.Identity, Outcome: "STABLE", Thresholds: exactInstabilityThresholds, PolicyVersion: InstabilityPolicyVersion, Policy: InstabilityPolicy, PolicySHA256: InstabilityPolicyDigest(), PairwiseComparisons: []InstabilityPair{}, ClaimCeiling: claimCeiling, StructuralClaimCeiling: InstabilityStructuralCeiling}
	if err := validateInstabilityRequest(r); err != nil {
		return InstabilityArtifact{}, err
	}
	runs := append([]InstabilityRun(nil), r.Runs...)
	sort.Slice(runs, func(i, j int) bool { return runs[i].RunID < runs[j].RunID })
	a.RunAccounting.DeclaredSeedCount = len(r.DeclaredSeeds)
	a.RunAccounting.DeclaredRunCount = len(runs)
	a.RunAccounting.ExpectedPairCount = len(runs) * (len(runs) - 1) / 2
	for _, run := range runs {
		switch run.Status {
		case "COMPLETE":
			a.RunAccounting.CompletedRunCount++
		case "FAILED":
			a.RunAccounting.FailedRunCount++
		case "INCOMPLETE":
			a.RunAccounting.IncompleteRunCount++
		}
	}
	for i := 0; i < len(runs); i++ {
		for j := i + 1; j < len(runs); j++ {
			p := InstabilityPair{LeftRunID: runs[i].RunID, RightRunID: runs[j].RunID}
			if runs[i].Status != "COMPLETE" || runs[j].Status != "COMPLETE" {
				p.Outcome = "BLOCKED_INCOMPLETE_RUN"
				p.Reason = "incident run incomplete"
				if runs[i].Status == "FAILED" || runs[j].Status == "FAILED" {
					p.Outcome = "BLOCKED_FAILED_RUN"
					p.Reason = "incident run failed"
				}
				a.RunAccounting.BlockedPairCount++
				a.PairwiseComparisons = append(a.PairwiseComparisons, p)
				continue
			}
			var err error
			p, err = compare(runs[i], runs[j])
			if err != nil {
				return InstabilityArtifact{}, err
			}
			a.RunAccounting.CompletedPairCount++
			if p.Outcome == "UNSTABLE" {
				a.Outcome = "UNSTABLE"
			}
			a.PairwiseComparisons = append(a.PairwiseComparisons, p)
		}
	}
	if a.RunAccounting.BlockedPairCount > 0 {
		a.Outcome = "INCOMPLETE"
	}
	return a, nil
}

func validateInstabilityRequest(r InstabilityRequest) error {
	if len(r.DeclaredSeeds) < 2 || len(r.DeclaredSeeds) > 100 {
		return fmt.Errorf("declared seed count outside policy")
	}
	seeds := map[uint64]bool{}
	for _, s := range r.DeclaredSeeds {
		if seeds[s] {
			return fmt.Errorf("duplicate seed")
		}
		seeds[s] = true
	}
	if len(r.Runs) < 6 || len(r.Runs) > instabilityMaxRuns || len(r.Runs)*(len(r.Runs)-1)/2 > instabilityMaxPairs {
		return fmt.Errorf("run inventory outside policy")
	}
	ids := map[string]bool{}
	counts := map[uint64]int{}
	var campaignSource *SourceBinding
	for _, run := range r.Runs {
		if run.RunID == "" || ids[run.RunID] {
			return fmt.Errorf("invalid run id")
		}
		ids[run.RunID] = true
		if !seeds[run.Seed] {
			return fmt.Errorf("foreign seed")
		}
		counts[run.Seed]++
		if counts[run.Seed] > 3 {
			return fmt.Errorf("runs per seed exceeds policy")
		}
		if run.Status != "COMPLETE" && run.Status != "FAILED" && run.Status != "INCOMPLETE" {
			return fmt.Errorf("invalid run status")
		}
		if run.Status == "COMPLETE" {
			if err := validateAcceptedRun(run, r.Identity); err != nil {
				return fmt.Errorf("run %s: %w", run.RunID, err)
			}
			if !reflect.DeepEqual(run.Community.Source, run.Community.Projection.Source) {
				return fmt.Errorf("run %s: outcome/projection source binding mismatch", run.RunID)
			}
			if campaignSource == nil {
				source := run.Community.Source
				campaignSource = &source
			} else if !reflect.DeepEqual(*campaignSource, run.Community.Source) {
				return fmt.Errorf("run %s: cross-run source binding mismatch", run.RunID)
			}
		}
	}
	for s := range seeds {
		if counts[s] != 3 {
			return fmt.Errorf("seed %d must declare exactly three runs", s)
		}
	}
	return nil
}

func validateAcceptedRun(run InstabilityRun, id InstabilityIdentity) error {
	o := run.Community
	recomputed, failure := Compute(o.Source.InputBytes(), run.Seed)
	if failure != nil {
		return fmt.Errorf("source input recomputation: %w", failure)
	}
	if !reflect.DeepEqual(recomputed, o) {
		return fmt.Errorf("source input semantic recomputation mismatch")
	}
	if o.Outcome != "COMPLETE" && o.Outcome != "EMPTY" {
		return fmt.Errorf("community outcome not complete")
	}
	if o.Seed != run.Seed || o.ProfileID != id.ProjectionPolicyID || o.ProfileDigest != id.ProjectionSHA256 || o.Algorithm != id.AlgorithmName {
		return fmt.Errorf("community identity mismatch")
	}
	if o.Source.InputSHA256 != id.AdmittedGraphSHA256 || o.Source.SessionID == "" || o.Source.Generation == 0 {
		return fmt.Errorf("source/session/generation mismatch")
	}
	if o.Source.Completeness.SourceGraphComplete != "UNKNOWN" {
		return fmt.Errorf("source_graph_complete must be UNKNOWN")
	}
	if o.Source.Completeness.Truncated || o.Source.DiagnosticsOmittedRecords > 0 || o.Source.DiagnosticsEvictedRecords > 0 {
		return fmt.Errorf("incomplete source")
	}
	if !validCanonicalCommunities(o.Communities, o.Projection.NodeIdentities) {
		return fmt.Errorf("noncanonical or incomplete partition")
	}
	if err := validateCommunityArtifact(run.CommunityArtifact, o, id); err != nil {
		return err
	}
	if len(run.BoundaryArtifact) == 0 {
		return fmt.Errorf("missing boundary artifact")
	}
	if err := ValidateBoundary(run.BoundaryArtifact, o, run.BoundaryRequest); err != nil {
		return fmt.Errorf("boundary artifact: %w", err)
	}
	return nil
}

type communityWireIdentity struct {
	GraphProvenanceV5SHA256   string `json:"graph_provenance_v5_sha256"`
	AdmittedGraphSHA256       string `json:"admitted_graph_sha256"`
	ProjectionSHA256          string `json:"projection_sha256"`
	ProjectionPolicyID        string `json:"projection_policy_id"`
	AlgorithmName             string `json:"algorithm_name"`
	AlgorithmVersion          string `json:"algorithm_version"`
	ParametersCanonicalSHA256 string `json:"parameters_canonical_sha256"`
	Seed                      uint64 `json:"seed"`
	ResourcePolicySHA256      string `json:"resource_policy_sha256"`
}
type communityWireCommunity struct {
	CommunityID   string   `json:"community_id"`
	MemberNodeIDs []string `json:"member_node_ids"`
}
type communityWireAccounting struct {
	AdmittedNodeCount    int `json:"admitted_node_count"`
	AccountedNodeCount   int `json:"accounted_node_count"`
	UnaccountedNodeCount int `json:"unaccounted_node_count"`
}
type communityWire struct {
	SchemaVersion string                   `json:"schema_version"`
	InputIdentity communityWireIdentity    `json:"input_identity"`
	Outcome       string                   `json:"outcome"`
	Communities   []communityWireCommunity `json:"communities"`
	Accounting    communityWireAccounting  `json:"accounting"`
	ClaimCeiling  string                   `json:"claim_ceiling"`
}

const communityWireCeiling = "Communities are structural observations under the exact bound Graph Provenance V5 input and projection. They do not establish feature, product, ownership, service, organizational, business-boundary, semantic-community, producer-authentication, permission, or production-authority claims."

func expectedCommunityWire(o Outcome, id InstabilityIdentity) communityWire {
	cs := make([]communityWireCommunity, len(o.Communities))
	for i, c := range o.Communities {
		members := append([]string(nil), c.Members...)
		cs[i] = communityWireCommunity{communityID(members), members}
	}
	return communityWire{"lsp-trace.community.v1", communityWireIdentity{o.Source.GraphV5SHA256, id.AdmittedGraphSHA256, id.ProjectionSHA256, id.ProjectionPolicyID, id.AlgorithmName, id.AlgorithmVersion, id.ParametersCanonicalSHA256, o.Seed, id.ResourcePolicySHA256}, o.Outcome, cs, communityWireAccounting{len(o.Projection.NodeIdentities), len(o.Projection.NodeIdentities), 0}, communityWireCeiling}
}

// BuildCommunityArtifact returns the canonical public v1 community artifact
// consumed by instability validation.
func BuildCommunityArtifact(o Outcome, id InstabilityIdentity) ([]byte, error) {
	raw, err := json.Marshal(expectedCommunityWire(o, id))
	if err != nil {
		return nil, err
	}
	if err := validateCommunityArtifact(raw, o, id); err != nil {
		return nil, err
	}
	return raw, nil
}

func validateCommunityArtifact(raw []byte, o Outcome, id InstabilityIdentity) error {
	if len(raw) == 0 {
		return fmt.Errorf("missing community artifact")
	}
	if _, err := schema.ValidateFor(raw, schema.FamilyCommunity, "v1"); err != nil {
		return err
	}
	var got communityWire
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if err := d.Decode(&got); err != nil {
		return err
	}
	gb, _ := json.Marshal(got)
	wb, _ := json.Marshal(expectedCommunityWire(o, id))
	if !bytes.Equal(gb, wb) {
		return fmt.Errorf("semantic community validation mismatch")
	}
	return nil
}

type matchedPair struct {
	l, r  []string
	score float64
}

func comparePartitions(l, r InstabilityRun) (InstabilityPair, error) {
	return comparePartitionsWithVI(l, r, variationInformation)
}

func comparePartitionsCanonical(l, r InstabilityRun) (InstabilityPair, error) {
	return comparePartitionsWithVI(l, r, variationInformationCanonical)
}

func matchingResourcePair(l, r InstabilityRun) (InstabilityPairV3, bool, error) {
	n, m := len(l.Community.Communities), len(r.Community.Communities)
	if n > m {
		n, m = m, n
	}
	blocked := InstabilityPairV3{
		LeftRunID: l.RunID, RightRunID: r.RunID,
		LeftCommunityArtifactSHA256: rawSHA(l.CommunityArtifact), RightCommunityArtifactSHA256: rawSHA(r.CommunityArtifact),
		Outcome: "BLOCKED_MATCHING_RESOURCE", MatchingSmallerCommunityCount: n, MatchingLargerCommunityCount: m,
		MatchingWorkLimit: instabilityMaxMatchingWork, Reason: "exact community matching exceeds frozen resource policy",
	}
	if m >= 63 {
		blocked.GuardKind = "MATCHING_STATE_WIDTH"
		return blocked, true, nil
	}
	states := uint64(1) << uint(m)
	if n != 0 && states > ^uint64(0)/uint64(n) {
		return InstabilityPairV3{}, false, fmt.Errorf("matching policy arithmetic overflow")
	}
	work := states * uint64(n)
	if work > uint64(instabilityMaxMatchingWork) {
		blocked.GuardKind = "MATCHING_WORK_LIMIT"
		blocked.MatchingStateCount = &states
		blocked.MatchingWork = &work
		return blocked, true, nil
	}
	return InstabilityPairV3{}, false, nil
}

func InstabilityRequiresV3(r InstabilityRequest) (bool, error) {
	for i := 0; i < len(r.Runs); i++ {
		if r.Runs[i].Status != "COMPLETE" {
			continue
		}
		for j := i + 1; j < len(r.Runs); j++ {
			if r.Runs[j].Status != "COMPLETE" {
				continue
			}
			_, blocked, err := matchingResourcePair(r.Runs[i], r.Runs[j])
			if err != nil {
				return false, err
			}
			if blocked {
				return true, nil
			}
		}
	}
	return false, nil
}

func comparePartitionsV3(l, r InstabilityRun) (InstabilityPairV3, error) {
	if blocked, ok, err := matchingResourcePair(l, r); err != nil {
		return InstabilityPairV3{}, err
	} else if ok {
		return blocked, nil
	}
	p, err := comparePartitionsCanonical(l, r)
	if err != nil {
		return InstabilityPairV3{}, err
	}
	return instabilityPairV3FromCompleted(p), nil
}

func instabilityPairV3FromCompleted(p InstabilityPair) InstabilityPairV3 {
	return InstabilityPairV3{
		LeftRunID: p.LeftRunID, RightRunID: p.RightRunID,
		LeftCommunityArtifactSHA256: p.LeftCommunityArtifactSHA256, RightCommunityArtifactSHA256: p.RightCommunityArtifactSHA256,
		Outcome:                   p.Outcome,
		NodeReassignmentNumerator: &p.NodeReassignmentNumerator, NodeReassignmentDenominator: &p.NodeReassignmentDenominator,
		UnmatchedCommunityNumerator: &p.UnmatchedCommunityNumerator, UnmatchedCommunityDenominator: &p.UnmatchedCommunityDenominator,
		VariationOfInformationBits: &p.VariationOfInformationBits, VariationOfInformationNodeDenominator: &p.VariationOfInformationNodeDenominator,
		PairwiseJaccardMinimum: &p.PairwiseJaccardMinimum, PairwiseJaccardMedian: &p.PairwiseJaccardMedian,
		PairwiseJaccardMean: &p.PairwiseJaccardMean, MatchedPairDenominator: &p.MatchedPairDenominator, Reason: p.Reason,
	}
}

func comparePartitionsWithVI(l, r InstabilityRun, variationInformationFor func([]Community, []Community) (float64, int)) (InstabilityPair, error) {
	p := InstabilityPair{LeftRunID: l.RunID, RightRunID: r.RunID, LeftCommunityArtifactSHA256: rawSHA(l.CommunityArtifact), RightCommunityArtifactSHA256: rawSHA(r.CommunityArtifact)}
	pairs, err := maximumMatching(l.Community.Communities, r.Community.Communities)
	if err != nil {
		return p, err
	}
	vals := make([]float64, len(pairs))
	unmatched := 0
	for i, x := range pairs {
		vals[i] = x.score
		if x.l == nil || x.r == nil {
			unmatched++
		}
	}
	sort.Slice(pairs, func(i, j int) bool {
		if pairs[i].score != pairs[j].score {
			return pairs[i].score > pairs[j].score
		}
		if c := compareStrings(pairs[i].l, pairs[j].l); c != 0 {
			return c < 0
		}
		return compareStrings(pairs[i].r, pairs[j].r) < 0
	})
	sort.Float64s(vals)
	p.MatchedPairDenominator = len(vals)
	if len(vals) > 0 {
		p.PairwiseJaccardMinimum = vals[0]
		p.PairwiseJaccardMedian = median(vals)
		for _, v := range vals {
			p.PairwiseJaccardMean += v
		}
		p.PairwiseJaccardMean /= float64(len(vals))
	}
	p.UnmatchedCommunityNumerator = unmatched
	p.UnmatchedCommunityDenominator = len(l.Community.Communities) + len(r.Community.Communities)
	p.NodeReassignmentNumerator, p.NodeReassignmentDenominator = nodeReassignment(pairs)
	p.VariationOfInformationBits, p.VariationOfInformationNodeDenominator = variationInformationFor(l.Community.Communities, r.Community.Communities)
	p.Outcome = "STABLE"
	if rate(p.NodeReassignmentNumerator, p.NodeReassignmentDenominator) > exactInstabilityThresholds.NodeReassignmentRateMax || rate(p.UnmatchedCommunityNumerator, p.UnmatchedCommunityDenominator) > exactInstabilityThresholds.UnmatchedCommunityRateMax || p.VariationOfInformationBits > exactInstabilityThresholds.VariationOfInformationBitsMax || p.PairwiseJaccardMinimum < exactInstabilityThresholds.PairwiseJaccardMinimumMin {
		p.Outcome = "UNSTABLE"
	}
	return p, nil
}
func rate(n, d int) float64 {
	if d == 0 {
		return 0
	}
	return float64(n) / float64(d)
}
func median(v []float64) float64 {
	n := len(v)
	if n == 0 {
		return 0
	}
	if n%2 == 1 {
		return v[n/2]
	}
	return (v[n/2-1] + v[n/2]) / 2
}
func jaccard(a, b []string) float64 {
	i, j, in := 0, 0, 0
	for i < len(a) && j < len(b) {
		if a[i] == b[j] {
			in++
			i++
			j++
		} else if a[i] < b[j] {
			i++
		} else {
			j++
		}
	}
	u := len(a) + len(b) - in
	if u == 0 {
		return 0
	}
	return float64(in) / float64(u)
}

func jaccardRat(a, b []string) *big.Rat {
	i, j, in := 0, 0, 0
	for i < len(a) && j < len(b) {
		if a[i] == b[j] {
			in++
			i++
			j++
		} else if a[i] < b[j] {
			i++
		} else {
			j++
		}
	}
	u := len(a) + len(b) - in
	if u == 0 {
		return new(big.Rat)
	}
	return new(big.Rat).SetFrac64(int64(in), int64(u))
}

func maximumMatching(a, b []Community) ([]matchedPair, error) {
	swap := false
	if len(a) > len(b) {
		a, b = b, a
		swap = true
	}
	n, m := len(a), len(b)
	if m >= 63 {
		return nil, fmt.Errorf("matching policy work limit")
	}
	states := 1 << m
	if states*n > instabilityMaxMatchingWork {
		return nil, fmt.Errorf("matching policy work limit")
	}
	type cell struct {
		ok     bool
		score  *big.Rat
		choice []int
	}
	dp := make([]cell, states)
	dp[0] = cell{ok: true, score: new(big.Rat), choice: []int{}}
	for i := 0; i < n; i++ {
		next := make([]cell, states)
		for mask, c := range dp {
			if !c.ok {
				continue
			}
			for j := 0; j < m; j++ {
				if mask&(1<<j) != 0 {
					continue
				}
				nm := mask | 1<<j
				nc := cell{true, new(big.Rat).Add(c.score, jaccardRat(a[i].Members, b[j].Members)), append(append([]int{}, c.choice...), j)}
				if !next[nm].ok || nc.score.Cmp(next[nm].score) > 0 || (nc.score.Cmp(next[nm].score) == 0 && lexInts(nc.choice, next[nm].choice)) {
					next[nm] = nc
				}
			}
		}
		dp = next
	}
	best := cell{}
	for _, c := range dp {
		if c.ok && (!best.ok || c.score.Cmp(best.score) > 0 || (c.score.Cmp(best.score) == 0 && lexInts(c.choice, best.choice))) {
			best = c
		}
	}
	used := map[int]bool{}
	out := make([]matchedPair, 0, m)
	for i, j := range best.choice {
		used[j] = true
		x := matchedPair{a[i].Members, b[j].Members, jaccard(a[i].Members, b[j].Members)}
		if swap {
			x.l, x.r = x.r, x.l
		}
		out = append(out, x)
	}
	for j := 0; j < m; j++ {
		if !used[j] {
			x := matchedPair{nil, b[j].Members, 0}
			if swap {
				x.l, x.r = x.r, x.l
			}
			out = append(out, x)
		}
	}
	return out, nil
}
func lexInts(a, b []int) bool {
	for i := range a {
		if a[i] != b[i] {
			return a[i] < b[i]
		}
	}
	return false
}
func communityMap(cs []Community) map[string][]string {
	m := map[string][]string{}
	for _, c := range cs {
		for _, id := range c.Members {
			m[id] = c.Members
		}
	}
	return m
}
func unionNodes(a, b map[string][]string) []string {
	m := map[string]bool{}
	for k := range a {
		m[k] = true
	}
	for k := range b {
		m[k] = true
	}
	v := make([]string, 0, len(m))
	for k := range m {
		v = append(v, k)
	}
	sort.Strings(v)
	return v
}
func nodeReassignment(pairs []matchedPair) (int, int) {
	type matchedSets struct{ left, right []string }
	byNode := map[string]matchedSets{}
	for _, pair := range pairs {
		sets := matchedSets{left: pair.l, right: pair.r}
		for _, id := range pair.l {
			byNode[id] = sets
		}
		for _, id := range pair.r {
			byNode[id] = sets
		}
	}
	n := 0
	for _, sets := range byNode {
		if compareStrings(sets.left, sets.right) != 0 {
			n++
		}
	}
	return n, len(byNode)
}
func variationInformation(a, b []Community) (float64, int) {
	return variationInformationWithEntropy(a, b, entropyMapOrder)
}

func variationInformationCanonical(a, b []Community) (float64, int) {
	return variationInformationWithEntropy(a, b, entropyCanonicalKeyOrder)
}

func entropyMapOrder(counts map[string]int, denominator int) float64 {
	entropy := 0.0
	for _, count := range counts {
		p := float64(count) / float64(denominator)
		entropy -= p * math.Log2(p)
	}
	return entropy
}

func entropyCanonicalKeyOrder(counts map[string]int, denominator int) float64 {
	keys := make([]string, 0, len(counts))
	for key := range counts {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	entropy := 0.0
	for _, key := range keys {
		p := float64(counts[key]) / float64(denominator)
		entropy -= p * math.Log2(p)
	}
	return entropy
}

func variationInformationWithEntropy(a, b []Community, entropy func(map[string]int, int) float64) (float64, int) {
	am, bm := communityMap(a), communityMap(b)
	nodes := unionNodes(am, bm)
	n := len(nodes)
	if n == 0 {
		return 0, 0
	}
	ac, bc, joint := map[string]int{}, map[string]int{}, map[string]int{}
	for _, id := range nodes {
		x, ok := am[id]
		if !ok {
			x = []string{id}
		}
		y, ok := bm[id]
		if !ok {
			y = []string{id}
		}
		xs, ys := string(canonicalInstability(x)), string(canonicalInstability(y))
		ac[xs]++
		bc[ys]++
		joint[xs+"\x00"+ys]++
	}
	mi := 0.0
	for key, c := range joint {
		_ = key
		p := float64(c) / float64(n) /* recover marginals by recounting nodes below */
		mi += p * 0
	}
	mi = 0
	for _, id := range nodes {
		x, ok := am[id]
		if !ok {
			x = []string{id}
		}
		y, ok := bm[id]
		if !ok {
			y = []string{id}
		}
		xs, ys := string(canonicalInstability(x)), string(canonicalInstability(y))
		c := joint[xs+"\x00"+ys]
		mi += math.Log2(float64(c*n)/float64(ac[xs]*bc[ys])) / float64(n)
	}
	v := entropy(ac, n) + entropy(bc, n) - 2*mi
	if v < 0 && v > -1e-12 {
		v = 0
	}
	return v, n
}

func ValidateInstability(raw []byte, r InstabilityRequest) error {
	return validateInstability(raw, r, "v1", ComputeInstability)
}

func ValidateInstabilityV2(raw []byte, r InstabilityRequest) error {
	return validateInstability(raw, r, "v2", ComputeInstabilityV2)
}

func decodeInstabilityV3(raw []byte) (InstabilityArtifactV3, error) {
	if _, err := schema.ValidateFor(raw, schema.FamilyCommunityInstability, "v3"); err != nil {
		return InstabilityArtifactV3{}, err
	}
	var got InstabilityArtifactV3
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if err := d.Decode(&got); err != nil {
		return InstabilityArtifactV3{}, err
	}
	if d.Decode(&struct{}{}) != io.EOF {
		return InstabilityArtifactV3{}, fmt.Errorf("trailing instability content")
	}
	return got, nil
}

func ValidateInstabilityV3MatchingResourceDisposition(raw []byte) error {
	got, err := decodeInstabilityV3(raw)
	if err != nil {
		return err
	}
	a := got.RunAccounting
	if got.Outcome != "INCOMPLETE" || a.DeclaredRunCount != a.CompletedRunCount+a.FailedRunCount+a.IncompleteRunCount || a.ExpectedPairCount != a.DeclaredRunCount*(a.DeclaredRunCount-1)/2 || a.ExpectedPairCount != a.CompletedPairCount+a.BlockedIncompleteRunPairCount+a.BlockedFailedRunPairCount+a.BlockedMatchingResourcePairCount || len(got.PairwiseComparisons) != a.ExpectedPairCount || a.BlockedMatchingResourcePairCount == 0 {
		return fmt.Errorf("invalid v3 matching-resource accounting")
	}
	counts := map[string]int{}
	seen := map[string]bool{}
	runIDs := map[string]bool{}
	for _, p := range got.PairwiseComparisons {
		runIDs[p.LeftRunID], runIDs[p.RightRunID] = true, true
		if p.LeftRunID >= p.RightRunID {
			return fmt.Errorf("noncanonical v3 pair order")
		}
		key := p.LeftRunID + "\x00" + p.RightRunID
		if seen[key] {
			return fmt.Errorf("duplicate v3 pair")
		}
		seen[key] = true
		counts[p.Outcome]++
		if p.Outcome != "BLOCKED_MATCHING_RESOURCE" {
			continue
		}
		if p.MatchingSmallerCommunityCount > p.MatchingLargerCommunityCount || p.MatchingWorkLimit != instabilityMaxMatchingWork {
			return fmt.Errorf("invalid v3 matching-resource dimensions")
		}
		switch p.GuardKind {
		case "MATCHING_STATE_WIDTH":
			if p.MatchingLargerCommunityCount < 63 || p.MatchingStateCount != nil || p.MatchingWork != nil {
				return fmt.Errorf("invalid v3 width guard")
			}
		case "MATCHING_WORK_LIMIT":
			if p.MatchingLargerCommunityCount >= 63 || p.MatchingStateCount == nil || p.MatchingWork == nil {
				return fmt.Errorf("invalid v3 work guard")
			}
			states := uint64(1) << uint(p.MatchingLargerCommunityCount)
			if p.MatchingSmallerCommunityCount != 0 && states > ^uint64(0)/uint64(p.MatchingSmallerCommunityCount) || *p.MatchingStateCount != states || *p.MatchingWork != states*uint64(p.MatchingSmallerCommunityCount) || *p.MatchingWork <= uint64(instabilityMaxMatchingWork) {
				return fmt.Errorf("invalid v3 matching work")
			}
		default:
			return fmt.Errorf("invalid v3 matching-resource guard")
		}
	}
	if len(runIDs) != a.DeclaredRunCount {
		return fmt.Errorf("v3 declared run identity mismatch")
	}
	orderedRunIDs := make([]string, 0, len(runIDs))
	for id := range runIDs {
		orderedRunIDs = append(orderedRunIDs, id)
	}
	sort.Strings(orderedRunIDs)
	pairIndex := 0
	for i := 0; i < len(orderedRunIDs); i++ {
		for j := i + 1; j < len(orderedRunIDs); j++ {
			if pairIndex >= len(got.PairwiseComparisons) || got.PairwiseComparisons[pairIndex].LeftRunID != orderedRunIDs[i] || got.PairwiseComparisons[pairIndex].RightRunID != orderedRunIDs[j] {
				return fmt.Errorf("v3 canonical pair sequence mismatch")
			}
			pairIndex++
		}
	}
	if pairIndex != len(got.PairwiseComparisons) || counts["STABLE"]+counts["UNSTABLE"] != a.CompletedPairCount || counts["BLOCKED_INCOMPLETE_RUN"] != a.BlockedIncompleteRunPairCount || counts["BLOCKED_FAILED_RUN"] != a.BlockedFailedRunPairCount || counts["BLOCKED_MATCHING_RESOURCE"] != a.BlockedMatchingResourcePairCount {
		return fmt.Errorf("v3 pair outcome accounting mismatch")
	}
	return nil
}

func ValidateInstabilityV3(raw []byte, r InstabilityRequest) error {
	got, err := decodeInstabilityV3(raw)
	if err != nil {
		return err
	}
	want, err := ComputeInstabilityV3(r)
	if err != nil {
		return err
	}
	if !bytes.Equal(canonicalInstability(got), canonicalInstability(want)) {
		return fmt.Errorf("instability validation mismatch")
	}
	return nil
}

func validateInstability(raw []byte, r InstabilityRequest, schemaVersion string, compute func(InstabilityRequest) (InstabilityArtifact, error)) error {
	if _, err := schema.ValidateFor(raw, schema.FamilyCommunityInstability, schemaVersion); err != nil {
		return err
	}
	var got InstabilityArtifact
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if err := d.Decode(&got); err != nil {
		return err
	}
	want, err := compute(r)
	if err != nil {
		return err
	}
	gb, _ := json.Marshal(got)
	wb, _ := json.Marshal(want)
	if !bytes.Equal(gb, wb) {
		return fmt.Errorf("semantic instability validation mismatch")
	}
	return nil
}
