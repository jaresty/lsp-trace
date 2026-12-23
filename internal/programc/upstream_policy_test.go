package programc

import (
	"math/rand/v2"
	"reflect"
	"sort"
	"strings"
	"testing"

	"gonum.org/v1/gonum/graph/community"
	"lsp-trace/internal/graphkernel"
)

func upstreamPolicyProjection(nodes []string, arcs []graphkernel.Arc) Projection {
	p := Projection{NodeIdentities: append([]string(nil), nodes...), NodeIDs: map[string]int64{}, PairWeights: map[Pair]float64{}}
	for i, id := range nodes {
		p.NodeIDs[id] = int64(i)
	}
	for _, a := range arcs {
		pair := Pair{p.NodeIDs[a.From], p.NodeIDs[a.To]}
		p.PairWeights[pair] += a.Weight
		p.Occurrences = append(p.Occurrences, Occurrence{From: pair.From, To: pair.To, Weight: a.Weight})
	}
	return p
}

func TestUpstreamBoundaryRejectsOldKernel(t *testing.T) {
	o := boundaryFixture()
	o.Algorithm = "gonum.org/v1/gonum/graph/community.Leiden"
	if _, err := ComputeBoundary(o, BoundaryRequest{PageRankTopK: 1, HubTopK: 1}); err == nil {
		t.Fatal("ASSERT_BOUNDARY_DOES_NOT_RELABEL_OLD_KERNEL")
	}
	o.Algorithm = AlgorithmID
	got, err := ComputeBoundary(o, BoundaryRequest{PageRankTopK: 1, HubTopK: 1})
	if err != nil {
		t.Fatal(err)
	}
	if got.Bindings.Algorithm != AlgorithmID || got.Bindings.AlgorithmVersion != AlgorithmVersion {
		t.Fatal("ASSERT_BOUNDARY_EXACT_NEW_POLICY")
	}
}

func TestUpstreamPolicyRejectsMislabelledNewInstability(t *testing.T) {
	for _, version := range []string{"gonum-v0.17.1", "caller-version", ""} {
		_, err := ComputeInstabilityV5(nil, []uint64{1, 2}, version, "", "")
		if err == nil || !strings.Contains(err.Error(), "algorithm_version must identify the current upstream numerical policy") {
			t.Fatalf("ASSERT_NO_NEW_RUN_WITH_OLD_POLICY: version=%q err=%v", version, err)
		}
	}
}

func TestUpstreamMultiplexTinyPositivePolicy(t *testing.T) {
	p := upstreamPolicyProjection([]string{"a", "b"}, []graphkernel.Arc{{From: "a", To: "b", Weight: 1e-16}, {From: "b", To: "a", Weight: 1e-16}})
	got, f := partitionMath(p, 1)
	if f != nil {
		t.Fatal(f)
	}
	if !reflect.DeepEqual(got.Communities, []Community{{Members: []string{"a"}}, {Members: []string{"b"}}}) {
		t.Fatalf("ASSERT_APPROVED_RAW_GAIN_TINY_SINGLETONS: %+v", got.Communities)
	}
	g, err := projectionGraph(p)
	if err != nil {
		t.Fatal(err)
	}
	old := community.Leiden(g, 1, rand.NewPCG(1, 1^0x9e3779b97f4a7c15)).Communities()
	if len(old) != 1 || len(old[0]) != 2 {
		t.Fatalf("ASSERT_TINY_DIRECT_CONTRAST: %+v", old)
	}
	const expected = "gonum.org/v1/gonum/graph/community.LeidenMultiplex@v0.17.1-0.20260426204603-69ca49f456a7;single-directed-unit-layer;all=false;raw-gain-tol-1e-14;policy-v1"
	if got.Algorithm != expected {
		t.Fatalf("ASSERT_VERSIONED_UPSTREAM_POLICY: %s", got.Algorithm)
	}
}

func TestUpstreamMultiplexSmallMatrix(t *testing.T) {
	for _, tc := range []struct {
		name  string
		nodes []string
		arcs  []graphkernel.Arc
	}{
		{"empty", nil, nil},
		{"isolates", []string{"a", "b", "c"}, nil},
		{"zero-only", []string{"a", "b"}, []graphkernel.Arc{{From: "a", To: "b", Weight: 0}}},
		{"positive-and-zero", []string{"a", "b", "c"}, []graphkernel.Arc{{From: "a", To: "b", Weight: 1}, {From: "b", To: "c", Weight: 0}}},
		{"refinement", []string{"a", "b", "c", "d", "e", "f"}, []graphkernel.Arc{{From: "a", To: "f", Weight: 1}, {From: "b", To: "a", Weight: 1}, {From: "c", To: "a", Weight: 1}, {From: "d", To: "a", Weight: 1}}},
		{"disconnected", []string{"a", "b", "c", "d", "e", "f"}, []graphkernel.Arc{{From: "a", To: "b", Weight: 1}, {From: "b", To: "c", Weight: 1}, {From: "c", To: "a", Weight: 1}, {From: "d", To: "e", Weight: 1}, {From: "e", To: "d", Weight: 1}}},
		{"fractional", []string{"a", "b", "c", "d"}, []graphkernel.Arc{{From: "a", To: "b", Weight: .25}, {From: "b", To: "a", Weight: .5}, {From: "c", To: "b", Weight: .125}}},
		{"selfloops", []string{"a", "b", "c"}, []graphkernel.Arc{{From: "a", To: "a", Weight: .5}, {From: "b", To: "b", Weight: 1}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, seed := range []uint64{1, 19} {
				for _, resolution := range []float64{1, 2} {
					p := upstreamPolicyProjection(tc.nodes, tc.arcs)
					before := CloneOutcome(Outcome{Projection: p})
					var witnessed []graphkernel.Arc
					got, f := partitionMathWitnessAtResolution(p, seed, resolution, &witnessed)
					if f != nil {
						t.Fatalf("ASSERT_UPSTREAM_SMALL_GRAPH_SUCCESS: %v", f)
					}
					// Independent construction checks the selected upstream parameters,
					// without claiming equivalence to direct Leiden on other weighted inputs.
					positive := []graphkernel.Arc{}
					for _, a := range tc.arcs {
						if a.Weight > 0 {
							positive = append(positive, a)
						}
					}
					if len(positive) > 0 {
						graph, err := graphkernel.NewDirectedWeighted(tc.nodes, positive)
						if err != nil {
							t.Fatal(err)
						}
						layers, err := community.NewDirectedLayers(graph)
						if err != nil {
							t.Fatal(err)
						}
						reference := community.LeidenMultiplex(layers, []float64{1}, []float64{resolution}, false, rand.NewPCG(seed, seed^0x9e3779b97f4a7c15))
						expected := []Community{}
						for _, group := range reference.Communities() {
							if len(group) == 0 {
								continue
							}
							members := []string{}
							for _, node := range group {
								members = append(members, tc.nodes[node.ID()])
							}
							sort.Strings(members)
							expected = append(expected, Community{Members: members})
						}
						sort.Slice(expected, func(i, j int) bool { return compareStrings(expected[i].Members, expected[j].Members) < 0 })
						if !reflect.DeepEqual(expected, got.Communities) {
							t.Fatalf("ASSERT_EXACT_UPSTREAM_PARAMETERS: seed=%d resolution=%g got=%v expected=%v", seed, resolution, got.Communities, expected)
						}
					}
					if !reflect.DeepEqual(before, CloneOutcome(Outcome{Projection: p})) {
						t.Fatal("ASSERT_INPUT_IMMUTABLE")
					}
					if !validCanonicalCommunities(got.Communities, tc.nodes) {
						t.Fatalf("ASSERT_EXACT_ONCE_NODE_COVERAGE: %+v", got.Communities)
					}
					expected := map[graphkernel.Arc]int{}
					for _, a := range tc.arcs {
						if a.Weight > 0 {
							expected[a]++
						}
					}
					observed := map[graphkernel.Arc]int{}
					for _, a := range witnessed {
						observed[a]++
					}
					if !reflect.DeepEqual(expected, observed) {
						t.Fatalf("ASSERT_NO_EPSILON_OR_EDGE_REWRITE: %v != %v", expected, observed)
					}
					if len(expected) == 0 && len(got.Communities) != len(tc.nodes) {
						t.Fatal("ASSERT_NO_WEIGHT_SINGLETONS")
					}
					reversed := append([]graphkernel.Arc(nil), tc.arcs...)
					for i, j := 0, len(reversed)-1; i < j; i, j = i+1, j-1 {
						reversed[i], reversed[j] = reversed[j], reversed[i]
					}
					for _, again := range []Projection{p, upstreamPolicyProjection(tc.nodes, reversed)} {
						next, f := partitionMathWitnessAtResolution(again, seed, resolution, nil)
						if f != nil || !reflect.DeepEqual(got, next) {
							t.Fatalf("ASSERT_REPEAT_PERMUTATION: %v %+v %+v", f, got, next)
						}
					}
				}
			}
		})
	}
}
