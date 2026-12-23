package programc

// Source-neutral candidate math only. No private V5 input, admission receipt or
// evaluation count caps. The seal-aware adapter lives above this package.
import (
	"context"
	"errors"
	"lsp-trace/internal/graphkernel"
	"math"
	"math/big"
	"sort"
)

const RetainedWorkspaceNumericPolicy = "RAW_SITE_DR_UNIT_EXACT_RATIONAL_PAIRS_TO_EXACT_F64;DIRECTED;LEIDEN_RESOLUTION_1;PCG_1;NO_AGGREGATE_POLICY_CAP_V1;" + NumericalPolicyID

type RetainedWorkspaceUnit struct{ Identity, From, To string }
type RetainedWorkspacePair struct{ From, To, Numerator, Denominator string }
type RetainedWorkspaceMath struct {
	Pairs     []RetainedWorkspacePair
	Graph     []graphkernel.Arc
	Partition PartitionMathPrivate
}

// StructuralParameters is explicit even when bounds are zero (unbounded).
type StructuralParameters struct {
	Seed                     uint64
	Resolution               float64
	MaxNodes, MaxOccurrences int
}

func PartitionRetainedWorkspaceCandidate(ctx context.Context, nodes []string, units []RetainedWorkspaceUnit) (RetainedWorkspaceMath, error) {
	m, _, err := ComputeStructuralCandidate(ctx, nodes, units, StructuralParameters{Seed: 1, Resolution: 1}, nil)
	return m, err
}
func ComputeStructuralCandidate(ctx context.Context, nodes []string, units []RetainedWorkspaceUnit, parameters StructuralParameters, boundary *BoundaryRequest) (RetainedWorkspaceMath, *BoundaryArtifact, error) {
	var out RetainedWorkspaceMath
	if ctx == nil {
		return out, nil, errors.New("context required")
	}
	if math.IsNaN(parameters.Resolution) || math.IsInf(parameters.Resolution, 0) || parameters.Resolution <= 0 || parameters.MaxNodes < 0 || parameters.MaxOccurrences < 0 {
		return out, nil, errors.New("invalid structural parameters")
	}
	if parameters.MaxNodes > 0 && len(nodes) > parameters.MaxNodes || parameters.MaxOccurrences > 0 && len(units) > parameters.MaxOccurrences {
		return out, nil, errors.New("structural computation bounds exceeded")
	}
	p := Projection{NodeIDs: map[string]int64{}, PairWeights: map[Pair]float64{}}
	for i, id := range nodes {
		if id == "" || i > 0 && nodes[i-1] >= id {
			return out, nil, errors.New("noncanonical endpoint universe")
		}
		p.NodeIdentities = append(p.NodeIdentities, id)
		p.NodeIDs[id] = int64(i)
	}
	sums := map[Pair]*big.Rat{}
	seen := map[string]bool{}
	for _, d := range units {
		if err := ctx.Err(); err != nil {
			return out, nil, err
		}
		a, ok1 := p.NodeIDs[d.From]
		b, ok2 := p.NodeIDs[d.To]
		if !ok1 || !ok2 || d.Identity == "" || seen[d.Identity] {
			return out, nil, errors.New("candidate endpoint or occurrence identity")
		}
		seen[d.Identity] = true
		pair := Pair{From: a, To: b}
		if sums[pair] == nil {
			sums[pair] = new(big.Rat)
		}
		sums[pair].Add(sums[pair], big.NewRat(1, 1))
		p.Occurrences = append(p.Occurrences, Occurrence{Identity: d.Identity, From: a, To: b, Weight: 1})
	}
	keys := make([]Pair, 0, len(sums))
	for k := range sums {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].From != keys[j].From {
			return keys[i].From < keys[j].From
		}
		return keys[i].To < keys[j].To
	})
	for _, k := range keys {
		w := sums[k]
		f, exact := w.Float64()
		if !exact || math.IsInf(f, 0) || math.IsNaN(f) || f <= 0 {
			return out, nil, errors.New("exact pair mass is not representable by the numerical kernel")
		}
		p.PairWeights[k] = f
		out.Pairs = append(out.Pairs, RetainedWorkspacePair{p.NodeIdentities[k.From], p.NodeIdentities[k.To], w.Num().String(), w.Denom().String()})
	}
	if err := ctx.Err(); err != nil {
		return out, nil, err
	}
	var failure *Failure
	out.Partition, failure = partitionMathWitnessAtResolution(p, parameters.Seed, parameters.Resolution, &out.Graph)
	if failure != nil {
		return RetainedWorkspaceMath{}, nil, failure
	}
	if err := ctx.Err(); err != nil {
		return RetainedWorkspaceMath{}, nil, err
	}
	var detail *BoundaryArtifact
	if boundary != nil && len(nodes) > 0 {
		o := Outcome{Outcome: out.Partition.Outcome, Seed: parameters.Seed, Resolution: parameters.Resolution, Algorithm: out.Partition.Algorithm, LogicalDigest: out.Partition.LogicalDigest, Communities: out.Partition.Communities, Projection: p}
		v, err := ComputeBoundary(o, *boundary)
		if err != nil {
			return RetainedWorkspaceMath{}, nil, err
		}
		detail = &v
	}
	return out, detail, nil
}
