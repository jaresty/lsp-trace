package retainedpath

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"math"
	"testing"
)

func ownedFixture() ([]string, []Edge) {
	return []string{"s", "a", "b", "t", "z"}, []Edge{
		{Caller: "s", Callee: "b", GroupID: "sb", OccurrenceIDs: []string{"b"}},
		{Caller: "b", Callee: "t", GroupID: "bt", OccurrenceIDs: []string{"bt"}},
		{Caller: "s", Callee: "a", GroupID: "sa", OccurrenceIDs: []string{"first"}},
		{Caller: "s", Callee: "a", GroupID: "sa", OccurrenceIDs: []string{"second"}},
		{Caller: "a", Callee: "t", GroupID: "at", OccurrenceIDs: []string{}},
	}
}

func ownedJSON(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func ownedBudget() *Budget { return &Budget{Context: context.Background(), Left: 100} }

// These compare the public mutable-input and ownership-transfer contracts. The
// independent, frozen pre-optimization algorithm lives in acquisition's tests.
func TestOwnedBoundaries(t *testing.T) {
	for _, name := range []string{"normal", "empty", "missing-start", "missing-end", "equal-missing", "zero-hop", "unreachable", "nil-occurrence", "empty-occurrence", "limit", "partial-limit", "overflow", "prior-reason", "cancel-before", "cancel-during"} {
		t.Run(name, func(t *testing.T) {
			n, e := ownedFixture()
			start, end := "s", "t"
			mk := ownedBudget
			switch name {
			case "empty":
				n, e = nil, nil
			case "missing-start":
				start = "missing"
			case "missing-end":
				end = "missing"
			case "equal-missing":
				start, end = "missing", "missing"
			case "zero-hop":
				end = "s"
			case "unreachable":
				end = "z"
			case "nil-occurrence":
				e[2].OccurrenceIDs = nil
			case "empty-occurrence":
				e[2].OccurrenceIDs = []string{}
			case "limit", "partial-limit":
				mk = func() *Budget {
					b := ownedBudget()
					b.Left = 0
					if name == "partial-limit" {
						b.Left = 4
					}
					return b
				}
			case "overflow":
				mk = func() *Budget { b := NewObservationBudget(context.Background()); b.Work = math.MaxInt; return b }
			case "prior-reason":
				mk = func() *Budget { b := ownedBudget(); b.Reason = "LIMIT"; return b }
			case "cancel-before":
				mk = func() *Budget {
					ctx, cancel := context.WithCancel(context.Background())
					cancel()
					return &Budget{Context: ctx, Left: 100}
				}
			case "cancel-during":
				mk = func() *Budget { return &Budget{Context: &ownedCancel{Context: context.Background(), at: 5}, Left: 100} }
			}
			a, b := mk(), mk()
			want, we := Search(n, e, start, end, a)
			g := NewOwnedPaths(n, e)
			got, ge := g.Search(start, end, b)
			if !bytes.Equal(ownedJSON(t, want), ownedJSON(t, got)) || fmt.Sprint(we) != fmt.Sprint(ge) || a.Work != b.Work || a.Left != b.Left || a.Reason != b.Reason {
				t.Fatalf("boundary mismatch want=%+v/%v/%+v got=%+v/%v/%+v", want, we, a, got, ge, b)
			}
			if we != nil && g.built {
				t.Fatal("construction before endpoint admission")
			}
			if we == nil && want.Status != "INCOMPLETE" {
				if x, y := Prove(e, start, end, want.Status, want.Path), g.Prove(start, end, got.Status, got.Path); fmt.Sprint(x) != fmt.Sprint(y) {
					t.Fatalf("proof mismatch %v/%v", x, y)
				}
			}
		})
	}
}

type ownedCancel struct {
	context.Context
	n, at int
}

func (c *ownedCancel) Err() error {
	c.n++
	if c.n >= c.at {
		return context.Canceled
	}
	return nil
}

type ownedObserve struct {
	context.Context
	observe func()
}

func (c *ownedObserve) Err() error { c.observe(); return context.Canceled }

func TestOwnedConstructionOrder(t *testing.T) {
	n, e := ownedFixture()
	g := NewOwnedPaths(n, e)
	if g.built {
		t.Fatal("eager construction")
	}
	// Invalid endpoints must precede both adjacency construction and budget use.
	if _, err := g.Search("missing", "missing", nil); err == nil || g.built {
		t.Fatal("endpoint admission ordering")
	}
	calls := 0
	ctx := &ownedObserve{Context: context.Background(), observe: func() {
		calls++
		if !g.built {
			t.Fatal("context observed before construction")
		}
	}}
	b := &Budget{Context: ctx, Left: 100, Reason: "LIMIT"}
	r, err := g.Search("s", "t", b)
	if err != nil || r.Reason != "CANCELLED" || calls != 1 || b.Work != 0 || b.Left != 100 {
		t.Fatalf("cancellation ordering: %+v %v budget=%+v calls=%d", r, err, b, calls)
	}
}

// No Search result is needed to prove a hand-authored witness. Repeated Prove
// calls must recheck it, not reuse a previous conclusion or a predecessor tree.
func TestOwnedIndependentProof(t *testing.T) {
	for _, beforeSearch := range []bool{true, false} {
		t.Run(fmt.Sprintf("before-search=%v", beforeSearch), func(t *testing.T) {
			n, e := ownedFixture()
			g := NewOwnedPaths(n, e)
			if !beforeSearch {
				if _, err := g.Search("s", "t", ownedBudget()); err != nil {
					t.Fatal(err)
				}
			}
			valid := Path{Nodes: []string{"s", "a", "t"}, GroupIDs: []string{"sa", "at"}, OccurrenceIDs: [][]string{{"first"}, {}}}
			if err := g.Prove("s", "t", "FOUND", valid); err != nil {
				t.Fatal(err)
			}
			if !g.built {
				t.Fatal("proof did not initialize adjacency")
			}
			for _, mutation := range []string{"group", "occurrence", "nil-empty", "endpoint", "shape", "end", "lexical", "status"} {
				t.Run(mutation, func(t *testing.T) {
					var p Path
					if err := json.Unmarshal(ownedJSON(t, valid), &p); err != nil {
						t.Fatal(err)
					}
					status := "FOUND"
					switch mutation {
					case "group":
						p.GroupIDs[0] = "altered"
					case "occurrence":
						p.OccurrenceIDs[0][0] = "altered"
					case "nil-empty":
						p.OccurrenceIDs[1] = nil
					case "endpoint":
						p.Nodes[1] = "bad"
					case "shape":
						p.Nodes = append(p.Nodes, "t")
					case "end":
						p.Nodes[2] = "bad"
					case "lexical":
						p = Path{[]string{"s", "b", "t"}, []string{"sb", "bt"}, [][]string{{"b"}, {"bt"}}}
					case "status":
						status = "NOT_FOUND_IN_RETAINED_GRAPH"
					}
					if err := g.Prove("s", "t", status, p); err == nil {
						t.Fatalf("accepted altered %s witness", mutation)
					}
				})
			}
			if err := g.Prove("s", "z", "FOUND", Path{}); err == nil {
				t.Fatal("accepted false reachability")
			}
			if err := g.Prove("s", "z", "NOT_FOUND_IN_RETAINED_GRAPH", Path{}); err != nil {
				t.Fatal(err)
			}
			if err := g.Prove("s", "t", "FOUND", valid); err != nil {
				t.Fatal(err)
			}
			r, err := g.Search("s", "t", ownedBudget())
			if err != nil || !bytes.Equal(ownedJSON(t, r.Path), ownedJSON(t, valid)) {
				t.Fatalf("search after proof: %+v %v", r, err)
			}
		})
	}
}

func TestOwnedOccurrenceIsolation(t *testing.T) {
	n, e := ownedFixture()
	g := NewOwnedPaths(n, e)
	r, err := g.Search("s", "t", ownedBudget())
	if err != nil {
		t.Fatal(err)
	}
	r.Path.OccurrenceIDs[0][0] = "tampered"
	if err := g.Prove("s", "t", r.Status, r.Path); err == nil {
		t.Fatal("result mutation corrupted private adjacency")
	}
	fresh, err := g.Search("s", "t", ownedBudget())
	if err != nil || fresh.Path.OccurrenceIDs[0][0] != "first" {
		t.Fatalf("result alias escaped: %+v %v", fresh, err)
	}
}

func TestOwnedNormalAPIsRemainFresh(t *testing.T) {
	n, e := ownedFixture()
	old, err := Search(n, e, "s", "t", ownedBudget())
	if err != nil {
		t.Fatal(err)
	}
	e[2].GroupID = "zz"
	e[2].OccurrenceIDs = []string{"changed"}
	changed, err := Search(n, e, "s", "t", ownedBudget())
	if err != nil || changed.Path.OccurrenceIDs[0][0] != "second" || bytes.Equal(ownedJSON(t, old), ownedJSON(t, changed)) {
		t.Fatalf("Search did not observe input mutation: %+v %v", changed, err)
	}
	if Prove(e, "s", "t", old.Status, old.Path) == nil {
		t.Fatal("Prove did not observe input mutation")
	}
	before := ownedJSON(t, e)
	out, _ := Indexes(e)
	if len(out["s"]) != 3 || !bytes.Equal(before, ownedJSON(t, e)) {
		t.Fatal("duplicate retention/input-order contract changed")
	}
}

func TestOwnedSeparateHandles(t *testing.T) {
	n, e := ownedFixture()
	a := NewOwnedPaths(n, e)
	b := NewOwnedPaths([]string{"s", "t"}, nil)
	for _, g := range []*OwnedPaths{a, b, a} {
		r, err := g.Search("s", "t", ownedBudget())
		want := "FOUND"
		if g == b {
			want = "NOT_FOUND_IN_RETAINED_GRAPH"
		}
		if err != nil || r.Status != want {
			t.Fatalf("handle isolation: %+v %v", r, err)
		}
	}
}
