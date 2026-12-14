package programc

import (
	"reflect"
	"sort"
	"testing"

	"lsp-trace/internal/graphkernel"
)

// A nonempty directed input may induce a zero-weight subgraph during Leiden
// refinement. Keep isolated nodes in the universe; removing them changes the case.
func TestDirectedZeroMassRefinement(t *testing.T) {
	ids := []string{"a", "b", "c", "d", "e", "f"}
	p := Projection{NodeIdentities: ids, NodeIDs: map[string]int64{}, PairWeights: map[Pair]float64{}}
	for i, id := range ids {
		p.NodeIDs[id] = int64(i)
	}
	want := map[graphkernel.Arc]int{}
	for _, edge := range []Pair{{0, 5}, {1, 0}, {2, 0}, {3, 0}} {
		p.PairWeights[edge]++
		p.Occurrences = append(p.Occurrences, Occurrence{From: edge.From, To: edge.To, Weight: 1})
		want[graphkernel.Arc{From: ids[edge.From], To: ids[edge.To], Weight: 1}]++
	}
	var arcs []graphkernel.Arc
	m, failure := partitionMathWitness(p, 1, &arcs)
	got := map[graphkernel.Arc]int{}
	for _, edge := range arcs {
		got[edge]++
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("directed evidence differs: got %v want %v", got, want)
	}
	if failure != nil {
		t.Fatalf("partition of valid directed input failed: %v", failure)
	}
	var members []string
	for _, c := range m.Communities {
		members = append(members, c.Members...)
	}
	sort.Strings(members)
	if m.Outcome != "COMPLETE" || !reflect.DeepEqual(members, ids) {
		t.Fatalf("partition does not cover input exactly once: %s %v", m.Outcome, members)
	}
}
