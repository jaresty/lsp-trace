package refactoring

import (
	"context"
	"testing"
)

func candidate(id, state string, neighbors ...string) Candidate {
	c := Candidate{Symbol: Symbol{ID: id, NativeID: id, Name: id}, State: state, Neighbors: []Symbol{}}
	for _, n := range neighbors {
		c.Neighbors = append(c.Neighbors, Symbol{ID: n, NativeID: n, Name: n})
	}
	return c
}
func TestJaccardChainIsolateAndGaps(t *testing.T) {
	r := Report{CensusStatus: "completed", Scope: "ALL_ELIGIBLE_PAIRS", Candidates: []Candidate{
		candidate("a", "OBSERVED_NONEMPTY", "x", "y"), candidate("b", "OBSERVED_NONEMPTY", "x", "y", "z", "w"), candidate("c", "OBSERVED_NONEMPTY", "z", "w"), candidate("isolate", "OBSERVED_EMPTY"),
	}}
	if err := compare(context.Background(), &r); err != nil {
		t.Fatal(err)
	}
	if len(r.Pairs) != 6 {
		t.Fatalf("all six pairs required, got %d", len(r.Pairs))
	}
	if len(r.Families) != 2 || len(r.Families[0].Members) != 3 || len(r.Families[0].GapPairs) != 1 || len(r.Families[1].Members) != 1 {
		t.Fatalf("chain/gap/isolate lost: %+v", r.Families)
	}
	if r.Pairs[0].Score == nil || *r.Pairs[0].Score != 0.5 || !r.Pairs[0].Admitted {
		t.Fatal("inclusive threshold or score lost")
	}
	if r.Pairs[1].Admitted {
		t.Fatal("component mistaken for clique")
	}
}
func TestUnknownNotEmptyAndSameCommunity(t *testing.T) {
	r := Report{CensusStatus: "completed", Scope: "CROSS_COMMUNITY", Candidates: []Candidate{candidate("a", "OBSERVED_NONEMPTY", "x", "y"), candidate("b", "OBSERVED_NONEMPTY", "x", "y"), candidate("c", "OBSERVED_NONEMPTY", "x", "y"), candidate("missing", "ABSENT"), candidate("empty", "OBSERVED_EMPTY")}}
	r.Candidates[0].Community = "one"
	r.Candidates[1].Community = "one"
	r.Candidates[2].Community = "two"
	r.Candidates[3].Community = "three"
	r.Candidates[4].Community = "four"
	if err := compare(context.Background(), &r); err != nil {
		t.Fatal(err)
	}
	if len(r.Pairs) != 10 || r.Pairs[0].State != "NOT_COMPARED" || r.Pairs[0].Score != nil {
		t.Fatal("same-community must remain unassessed")
	}
	if len(r.Families) != 3 || len(r.Families[0].GapPairs) != 1 {
		t.Fatal("same-community gap missing inside chain")
	}
	for _, p := range r.Pairs {
		if p.Left.ID == "missing" || p.Right.ID == "missing" {
			if p.Score != nil || p.UnionCount != nil || p.State != "UNASSESSED" {
				t.Fatal("unknown coerced to empty")
			}
		}
	}
}
func TestSharedNeighborMinimum(t *testing.T) {
	r := Report{CensusStatus: "completed", Scope: "ALL_ELIGIBLE_PAIRS", Candidates: []Candidate{candidate("a", "OBSERVED_NONEMPTY", "x"), candidate("b", "OBSERVED_NONEMPTY", "x")}}
	if err := compare(context.Background(), &r); err != nil {
		t.Fatal(err)
	}
	if len(r.Pairs) != 1 || r.Pairs[0].Admitted {
		t.Fatal("one shared neighbor must not admit family edge")
	}
}
