package refactoring

import (
	"context"
	"encoding/json"
	"os"
	"testing"
)

func checkTriageSelectedConsistency(t *testing.T) {
	source, _ := triageFixture(t)
	raw, e := os.ReadFile(source)
	if e != nil {
		t.Fatal(e)
	}
	var base Report
	if e = json.Unmarshal(raw, &base); e != nil {
		t.Fatal(e)
	}
	neighbors := []Symbol{{ID: "neighbor-one"}, {ID: "neighbor-two"}}
	for i := 0; i < 2; i++ {
		base.Candidates[i].State = "OBSERVED_NONEMPTY"
		base.Candidates[i].Neighbors = neighbors
		base.Candidates[i].ObservedNeighborCount = 2
	}
	count, union, score := 2, 2, 1.0
	p := &base.Pairs[0]
	p.LeftState = "OBSERVED_NONEMPTY"
	p.RightState = "OBSERVED_NONEMPTY"
	p.State = "ADMITTED"
	p.Admitted = true
	p.Shared = neighbors
	p.SharedCount = &count
	p.UnionCount = &union
	p.Score = &score
	encode := func(r Report) []byte {
		t.Helper()
		sealReport(&r)
		raw, e := json.Marshal(r)
		if e != nil {
			t.Fatal(e)
		}
		return raw
	}
	valid := encode(base)
	if _, _, _, _, e := triageSelection(context.Background(), valid, []int{0}); e != nil {
		t.Fatal("valid reported comparison", e)
	}
	for _, name := range []string{"shared member", "union", "threshold", "state", "duplicate neighbor"} {
		t.Run(name, func(t *testing.T) {
			var r Report
			if e := json.Unmarshal(valid, &r); e != nil {
				t.Fatal(e)
			}
			switch name {
			case "shared member":
				r.Pairs[0].Shared[0].ID = "unreported"
			case "union":
				n, s := 3, 2.0/3
				r.Pairs[0].UnionCount = &n
				r.Pairs[0].Score = &s
			case "threshold":
				r.Pairs[0].Admitted = false
				r.Pairs[0].State = "BELOW_RULE"
			case "state":
				r.Pairs[0].State = "UNASSESSED"
				r.Pairs[0].Admitted = false
				r.Pairs[0].Shared = nil
				r.Pairs[0].SharedCount = nil
				r.Pairs[0].UnionCount = nil
				r.Pairs[0].Score = nil
			case "duplicate neighbor":
				r.Candidates[0].Neighbors = append(r.Candidates[0].Neighbors, r.Candidates[0].Neighbors[0])
			}
			if _, _, _, _, e := triageSelection(context.Background(), encode(r), []int{0}); e == nil {
				t.Fatal("contradictory selected pair admitted")
			}
		})
	}
}
