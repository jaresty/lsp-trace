package refactoring

import (
	"context"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"reflect"
	"runtime"
	"sort"
	"testing"
)

// Err injects real context cancellation synchronously at an observable progress
// frontier. No clock, goroutine scheduling, or production-only test hook is used.
// A missing checkpoint also fails the guard (the injection never fires).
type progressCancellation struct {
	context.Context
	cancel context.CancelFunc
	when   func(int) bool
	calls  int
	fired  bool
}

func (c *progressCancellation) Err() error {
	c.calls++
	if !c.fired && c.when(c.calls) {
		c.fired = true
		c.cancel()
	}
	return c.Context.Err()
}

func comparisonFixture() Report {
	r := Report{CensusStatus: "completed", Scope: "CROSS_COMMUNITY", Candidates: []Candidate{
		candidate("a", "OBSERVED_NONEMPTY", "x", "y"),
		candidate("b", "OBSERVED_NONEMPTY", "x", "y", "z", "w"),
		candidate("c", "OBSERVED_NONEMPTY", "z", "w"),
		candidate("d", "OBSERVED_NONEMPTY", "q", "r"),
		candidate("e", "OBSERVED_NONEMPTY", "q", "r"),
		candidate("unknown", "ABSENT"),
	}}
	for i := range r.Candidates {
		r.Candidates[i].Community = fmt.Sprint(i)
	}
	r.Candidates[2].Community = r.Candidates[0].Community // preserved in-family unscored gap
	for i := 0; i < 64; i++ {
		c := candidate(fmt.Sprintf("isolate%02d", i), "OBSERVED_EMPTY")
		c.Community = c.Symbol.ID
		r.Candidates = append(r.Candidates, c)
	}
	return r
}

func TestComparisonCancellationProgress(t *testing.T) {
	for _, phase := range []string{"pairs", "left-neighbors", "right-neighbors", "family-indices", "final-return"} {
		t.Run(phase, func(t *testing.T) {
			r := comparisonFixture()
			if phase == "left-neighbors" || phase == "right-neighbors" {
				r.Candidates = []Candidate{candidate("a", "OBSERVED_EMPTY"), candidate("b", "OBSERVED_EMPTY")}
				target := 0
				if phase == "right-neighbors" {
					target = 1
				}
				r.Candidates[target].State = "OBSERVED_NONEMPTY"
				for i := 0; i < 1024; i++ {
					r.Candidates[target].Neighbors = append(r.Candidates[target].Neighbors, Symbol{ID: fmt.Sprintf("n%04d", i)})
				}
				r.Scope = "ALL_ELIGIBLE_PAIRS"
			}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			c := &progressCancellation{Context: ctx, cancel: cancel, when: func(calls int) bool {
				switch phase {
				case "pairs":
					return len(r.Pairs) > 0
				case "left-neighbors", "right-neighbors":
					return calls >= 20 && len(r.Pairs) == 0
				case "family-indices":
					for _, family := range r.Families {
						if len(family.PairIndices) > 0 {
							return true
						}
					}
					return false
				case "final-return":
					return r.PairCount > 0 && r.EligibleCount > 0
				default:
					panic("unknown phase")
				}
			}}
			if ctx.Err() != nil {
				t.Fatal("fixture was precanceled")
			}
			err := compare(c, &r)
			if !c.fired || !errors.Is(ctx.Err(), context.Canceled) || !errors.Is(err, context.Canceled) {
				t.Fatalf("mid-comparison cancellation not returned: fired=%t checks=%d err=%v", c.fired, c.calls, err)
			}
			t.Logf("canceled during %s: checkpoints=%d pairs=%d families=%d", phase, c.calls, len(r.Pairs), len(r.Families))
		})
	}
}

func TestFamilyAccountingContent(t *testing.T) {
	r := comparisonFixture()
	reversed := comparisonFixture()
	for i, j := 0, len(reversed.Candidates)-1; i < j; i, j = i+1, j-1 {
		reversed.Candidates[i], reversed.Candidates[j] = reversed.Candidates[j], reversed.Candidates[i]
	}
	if err := compare(context.Background(), &r); err != nil {
		t.Fatal(err)
	}
	if err := compare(context.Background(), &reversed); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(r, reversed) {
		t.Fatal("candidate permutation changed deterministic report")
	}
	n := len(r.Candidates)
	if len(r.Pairs) != n*(n-1)/2 || r.PairCount != len(r.Pairs) || r.EligibleCount != n {
		t.Fatal("uncapped pair accounting changed")
	}
	index := 0
	for i, a := range r.Candidates {
		for _, b := range r.Candidates[i+1:] {
			p := r.Pairs[index]
			if p.Left.ID != a.Symbol.ID || p.Right.ID != b.Symbol.ID {
				t.Fatal("pair identity/order changed", index)
			}
			index++
		}
	}
	membership := map[string]string{"a": "a", "b": "a", "c": "a", "d": "d", "e": "d"}
	expected := map[string]*Family{}
	for _, c := range r.Candidates {
		id := c.Symbol.ID
		group, ok := membership[id]
		if !ok {
			group = id
			membership[id] = id
		}
		if expected[group] == nil {
			expected[group] = &Family{Members: []string{}, PairIndices: []int{}, QualifyingPairs: []int{}, GapPairs: []int{}, Qualification: "Connected component, not a clique or semantic abstraction; every within-family pair, including below-rule and unassessed gaps, is preserved."}
		}
		expected[group].Members = append(expected[group].Members, id)
	}
	for i, p := range r.Pairs {
		qualifies := p.Left.ID == "a" && p.Right.ID == "b" || p.Left.ID == "b" && p.Right.ID == "c" || p.Left.ID == "d" && p.Right.ID == "e"
		if p.Admitted != qualifies {
			t.Fatal("pair admission changed", i)
		}
		if p.Left.ID == "a" && p.Right.ID == "c" && (p.State != "NOT_COMPARED" || p.Score != nil) {
			t.Fatal("same-community gap became scored")
		}
		left, right := membership[p.Left.ID], membership[p.Right.ID]
		if left != right {
			continue
		}
		f := expected[left]
		f.PairIndices = append(f.PairIndices, i)
		if qualifies {
			f.QualifyingPairs = append(f.QualifyingPairs, i)
		} else {
			f.GapPairs = append(f.GapPairs, i)
		}
	}
	keys := []string{}
	for key := range expected {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	if len(r.Families) != len(keys) {
		t.Fatal("component/isolate count changed")
	}
	for i, key := range keys {
		if !reflect.DeepEqual(r.Families[i], *expected[key]) {
			t.Fatalf("family accounting/content differs for %s: got %+v want %+v", key, r.Families[i], *expected[key])
		}
	}
}

// A deliberately bounded structural regression guard, not a timing assertion or
// proof about aliases/helpers: compare must directly traverse the produced pair
// list once, outside all component/member loops, for family accounting.
func TestFamilyAccountingSinglePairPass(t *testing.T) {
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("test source location unavailable")
	}
	fset := token.NewFileSet()
	fileAST, err := parser.ParseFile(fset, filepath.Join(filepath.Dir(file), "comparisons.go"), nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	var body *ast.BlockStmt
	for _, decl := range fileAST.Decls {
		if fn, ok := decl.(*ast.FuncDecl); ok && fn.Name.Name == "compare" {
			body = fn.Body
		}
	}
	if body == nil {
		t.Fatal("compare implementation missing")
	}
	scans := 0
	loops := 0
	stack := []bool{}
	ast.Inspect(body, func(n ast.Node) bool {
		if n == nil {
			last := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			if last {
				loops--
			}
			return true
		}
		isLoop := false
		switch n := n.(type) {
		case *ast.RangeStmt:
			if selected, ok := n.X.(*ast.SelectorExpr); ok && selected.Sel.Name == "Pairs" {
				scans++
				if loops != 0 {
					t.Errorf("full pair scan nested inside another loop at %s", fset.Position(n.Pos()))
				}
			}
			isLoop = true
		case *ast.ForStmt:
			isLoop = true
		}
		stack = append(stack, isLoop)
		if isLoop {
			loops++
		}
		return true
	})
	if scans != 1 {
		t.Fatalf("want one direct family-accounting pair pass, got %d", scans)
	}
}
