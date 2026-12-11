package programc

import (
	"lsp-trace/internal/acquisition"
	"lsp-trace/internal/graph"
	rg "lsp-trace/internal/referencegrouping"
	"reflect"
	"testing"
)

func TestMixedFolderPartitionOnlyRootOccurrences(t *testing.T) {
	root := func(id, request string) acquisition.TargetResult {
		return acquisition.TargetResult{Admission: acquisition.Admitted, Resolution: acquisition.Resolution{Identity: &graph.Node{ID: id}}, Outgoing: acquisition.DirectionResult{Expansions: []acquisition.Expansion{{NodeID: id, Methods: []acquisition.MethodOutcome{{RequestID: request}}}}}}
	}
	w := FolderMixedWitness{Partition: PartitionMathPrivate{Seed: 1}, Source: acquisition.Result{Targets: []acquisition.TargetResult{root("a", "q1"), root("x", "q2")}}}
	row := func(from, to, id string) rg.PairContribution {
		return rg.PairContribution{Kind: "CALLS", From: from, To: to, OccurrenceIdentity: id, Weight: rg.Rational{Numerator: 1, Denominator: 1}}
	}
	w.Contributions = []rg.PairContribution{row("a", "b", "one"), row("x", "y", "two")}
	w.Predecessors = []FolderOccurrencePredecessor{{RequestIDs: []string{"q1"}}, {RequestIDs: []string{"q2"}}}
	for i, members := range [][]string{{"a", "b"}, {"x", "y"}} {
		got, e := w.RootPartition(i)
		if e != nil {
			t.Fatal(e)
		}
		p, _, err := groupingNumericalProjectionPrivate(members, []rg.PairContribution{w.Contributions[i]})
		if err != nil {
			t.Fatal(err)
		}
		want, failure := partitionMathWitness(p, 1, nil)
		if failure != nil {
			t.Fatal(failure)
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("root %d: communities %v want %v", i, got.Communities, members)
		}
	}
}
