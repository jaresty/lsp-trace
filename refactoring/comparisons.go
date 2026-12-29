package refactoring

import (
	"context"
	"gonum.org/v1/gonum/graph/simple"
	"gonum.org/v1/gonum/graph/topo"
	"sort"
)

func known(state string) bool { return state == "OBSERVED_EMPTY" || state == "OBSERVED_NONEMPTY" }
func compare(ctx context.Context, r *Report) error {
	check := ctx.Err
	if err := check(); err != nil {
		return err
	}
	sort.Slice(r.Candidates, func(i, j int) bool { return r.Candidates[i].Symbol.ID < r.Candidates[j].Symbol.ID })
	if err := check(); err != nil {
		return err
	}
	r.Pairs = []Pair{}
	r.Families = []Family{}
	g := simple.NewUndirectedGraph()
	for i, c := range r.Candidates {
		if err := check(); err != nil {
			return err
		}
		if c.Symbol.ID == "" || i > 0 && r.Candidates[i-1].Symbol.ID == c.Symbol.ID {
			return ErrInvalid
		}
		g.AddNode(simple.Node(i))
	}
	for i, a := range r.Candidates {
		if err := check(); err != nil {
			return err
		}
		for j := i + 1; j < len(r.Candidates); j++ {
			if err := check(); err != nil {
				return err
			}
			b := r.Candidates[j]
			p := Pair{Left: a.Symbol, Right: b.Symbol, LeftState: a.State, RightState: b.State, State: "UNASSESSED", Shared: []Symbol{}}
			switch {
			case r.Scope == "CROSS_COMMUNITY" && a.Community == b.Community:
				p.State = "NOT_COMPARED"
			case r.CensusStatus != "" && r.CensusStatus != "ready":
				p.State = "UNASSESSED"
			case known(a.State) && known(b.State):
				left := map[string]Symbol{}
				union := map[string]bool{}
				for _, n := range a.Neighbors {
					if err := check(); err != nil {
						return err
					}
					left[n.ID] = n
					union[n.ID] = true
				}
				shared := map[string]bool{}
				for _, n := range b.Neighbors {
					if err := check(); err != nil {
						return err
					}
					union[n.ID] = true
					if x, ok := left[n.ID]; ok && !shared[n.ID] {
						p.Shared = append(p.Shared, x)
						shared[n.ID] = true
					}
				}
				if err := check(); err != nil {
					return err
				}
				sort.Slice(p.Shared, func(i, j int) bool { return p.Shared[i].ID < p.Shared[j].ID })
				if err := check(); err != nil {
					return err
				}
				count, total := len(p.Shared), len(union)
				p.SharedCount, p.UnionCount = &count, &total
				if total == 0 {
					p.State = "OBSERVED_EMPTY_UNION"
				} else {
					score := float64(count) / float64(total)
					p.Score = &score
					p.State = "BELOW_RULE"
					p.Admitted = count >= 2 && score >= 0.5
					if p.Admitted {
						p.State = "ADMITTED"
						g.SetEdge(g.NewEdge(simple.Node(i), simple.Node(j)))
					}
				}
			}
			r.Pairs = append(r.Pairs, p)
		}
	}
	if err := check(); err != nil {
		return err
	}
	components := topo.ConnectedComponents(g)
	if err := check(); err != nil {
		return err
	}
	for _, component := range components {
		if err := check(); err != nil {
			return err
		}
		f := Family{Members: []string{}, PairIndices: []int{}, QualifyingPairs: []int{}, GapPairs: []int{}, Qualification: "Connected component, not a clique or semantic abstraction; every within-family pair, including below-rule and unassessed gaps, is preserved."}
		for _, n := range component {
			if err := check(); err != nil {
				return err
			}
			id := r.Candidates[int(n.ID())].Symbol.ID
			f.Members = append(f.Members, id)
		}
		if err := check(); err != nil {
			return err
		}
		sort.Strings(f.Members)
		if err := check(); err != nil {
			return err
		}
		r.Families = append(r.Families, f)
	}
	if err := check(); err != nil {
		return err
	}
	sort.Slice(r.Families, func(i, j int) bool { return r.Families[i].Members[0] < r.Families[j].Members[0] })
	if err := check(); err != nil {
		return err
	}
	// Build membership after canonical ordering so indices remain stable.
	membership := make(map[string]int, len(r.Candidates))
	for i, family := range r.Families {
		if err := check(); err != nil {
			return err
		}
		for _, id := range family.Members {
			if err := check(); err != nil {
				return err
			}
			membership[id] = i
		}
	}
	// One pass across all produced pairs, not one scan per component.
	for i, p := range r.Pairs {
		if err := check(); err != nil {
			return err
		}
		left, right := membership[p.Left.ID], membership[p.Right.ID]
		if left != right {
			continue
		}
		f := &r.Families[left]
		f.PairIndices = append(f.PairIndices, i)
		if p.Admitted {
			f.QualifyingPairs = append(f.QualifyingPairs, i)
		} else {
			f.GapPairs = append(f.GapPairs, i)
		}
	}
	r.EligibleCount, r.PairCount = len(r.Candidates), len(r.Pairs)
	return check()
}
