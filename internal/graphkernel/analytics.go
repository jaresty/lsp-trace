package graphkernel

import (
	network "gonum.org/v1/gonum/graph/network"
	math "math"
)

const (
	PageRankDamping      = 0.85
	AnalyticsTolerance   = 1e-12
	WeakProjectionPolicy = "DIRECTED_ARCS_COLLAPSED_TO_SIMPLE_UNDIRECTED_PAIRS; SELF_LOOPS_IGNORED; PARALLEL_AND_ANTIPARALLEL_ARCS_COLLAPSED"
)

type NodeScore struct {
	Node  string
	Score float64
}

func (g *DirectedWeighted) PageRank() []NodeScore {
	values := network.PageRank(g, PageRankDamping, AnalyticsTolerance)
	out := make([]NodeScore, len(g.identities))
	for i, node := range g.identities {
		out[i] = NodeScore{Node: node, Score: finite(values[int64(i)])}
	}
	return out
}

func finite(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	if v == 0 {
		return 0
	}
	return v
}
