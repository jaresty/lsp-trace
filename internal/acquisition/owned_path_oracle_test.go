package acquisition

// Frozen pre-optimization oracle from a52e0704542c2523718be099d51eec8996ac1611.
// Keep these algorithms independent of candidate Indexes/Search/Prove helpers.
// Only identifiers, type qualification, a keyed empty Path literal (for vet),
// and a test-only construction count differ.
// Budget.Tick and PathInput are shared unchanged contracts, not independent oracles.
import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"lsp-trace/internal/retainedpath"
	"sort"
)

var oracleConstructions int

// Indexes constructs new adjacency slices without reordering the input edges.
func oracleIndexes(edges []retainedpath.Edge) (retainedpath.Adjacency, retainedpath.Adjacency) {
	oracleConstructions++
	out, in := retainedpath.Adjacency{}, retainedpath.Adjacency{}
	for _, edge := range edges {
		out[edge.Caller] = append(out[edge.Caller], edge)
		in[edge.Callee] = append(in[edge.Callee], edge)
	}
	for _, es := range out {
		sort.Slice(es, func(i, j int) bool {
			if es[i].Callee != es[j].Callee {
				return es[i].Callee < es[j].Callee
			}
			return es[i].GroupID < es[j].GroupID
		})
	}
	for _, es := range in {
		sort.Slice(es, func(i, j int) bool {
			if es[i].Caller != es[j].Caller {
				return es[i].Caller < es[j].Caller
			}
			return es[i].GroupID < es[j].GroupID
		})
	}
	return out, in
}

func oracleEmptyPath() retainedpath.Path {
	return retainedpath.Path{Nodes: []string{}, GroupIDs: []string{}, OccurrenceIDs: [][]string{}}
}

// Search consumes a caller-owned shared work budget. Missing endpoints are
// admission errors, including equal missing IDs. The caller admits graph
// consistency and resource ceilings before calling. Edges preserve caller to
// callee orientation. A zero-hop path consumes one node tick. Exhaustion or
// cancellation clears the witness rather than publishing a partial path.
func oracleSearch(nodes []string, edges []retainedpath.Edge, start, end string, b *retainedpath.Budget) (retainedpath.Result, error) {
	for _, id := range []string{start, end} {
		found := false
		for _, n := range nodes {
			if n == id {
				found = true
				break
			}
		}
		if !found {
			return retainedpath.Result{}, fmt.Errorf("missing exact node ID %q", id)
		}
	}
	e := retainedpath.Result{Status: "COMPLETE", Path: oracleEmptyPath()}
	out, _ := oracleIndexes(edges)
	if b.Context.Err() != nil {
		b.Reason = "CANCELLED"
	}
	if b.Reason != "" {
		e.Status = "INCOMPLETE"
		e.Reason = b.Reason
		return e, nil
	}
	oracleShortest(&e, out, start, end, b)
	if b.Reason != "" {
		e.Status = "INCOMPLETE"
		e.Reason = b.Reason
		e.Path = oracleEmptyPath()
	}
	return e, nil
}

func oracleShortest(e *retainedpath.Result, out retainedpath.Adjacency, start, end string, b *retainedpath.Budget) {
	queue := []string{start}
	seen := map[string]bool{start: true}
	prev := map[string]retainedpath.Edge{}
	found := false
	for head := 0; head < len(queue); head++ {
		if !b.Tick() {
			return
		}
		v := queue[head]
		if v == end {
			found = true
			break
		}
		for _, edge := range out[v] {
			if !b.Tick() {
				return
			}
			if !seen[edge.Callee] {
				seen[edge.Callee] = true
				prev[edge.Callee] = edge
				queue = append(queue, edge.Callee)
			}
		}
	}
	if !found {
		e.Status = "NOT_FOUND_IN_RETAINED_GRAPH"
		return
	}
	e.Status = "FOUND"
	nodes := []string{end}
	edges := []retainedpath.Edge{}
	for v := end; v != start; {
		edge := prev[v]
		edges = append(edges, edge)
		v = edge.Caller
		nodes = append(nodes, v)
	}
	for i := len(nodes) - 1; i >= 0; i-- {
		e.Path.Nodes = append(e.Path.Nodes, nodes[i])
	}
	for i := len(edges) - 1; i >= 0; i-- {
		e.Path.GroupIDs = append(e.Path.GroupIDs, edges[i].GroupID)
		e.Path.OccurrenceIDs = append(e.Path.OccurrenceIDs, edges[i].OccurrenceIDs)
	}
}

// Prove independently checks shortestness using reverse distances, not the
// producer's predecessor BFS. Only completed queries are proof candidates;
// callers separately validate endpoint admission, empty non-found payloads,
// resource accounting, and deterministic replay. Nil and empty witness slices
// remain distinct, matching the historical JSON comparison.
func oracleProve(edges []retainedpath.Edge, start, end, status string, path retainedpath.Path) error {
	out, in := oracleIndexes(edges)
	dist := map[string]int{end: 0}
	q := []string{end}
	for h := 0; h < len(q); h++ {
		for _, edge := range in[q[h]] {
			if _, ok := dist[edge.Caller]; !ok {
				dist[edge.Caller] = dist[q[h]] + 1
				q = append(q, edge.Caller)
			}
		}
	}
	n, ok := dist[start]
	if !ok {
		if status != "NOT_FOUND_IN_RETAINED_GRAPH" {
			return errors.New("false path reachability")
		}
		return nil
	}
	if status != "FOUND" || len(path.Nodes) != n+1 || len(path.GroupIDs) != n || len(path.OccurrenceIDs) != n {
		return errors.New("path not shortest")
	}
	v := start
	for i := 0; i < n; i++ {
		if path.Nodes[i] != v {
			return errors.New("path endpoint mismatch")
		}
		matched := false
		for _, edge := range out[v] {
			if d, ok := dist[edge.Callee]; ok && d == n-i-1 {
				got, _ := json.Marshal(path.OccurrenceIDs[i])
				want, _ := json.Marshal(edge.OccurrenceIDs)
				if path.GroupIDs[i] != edge.GroupID || !bytes.Equal(got, want) {
					return errors.New("path lexical tie/witness mismatch")
				}
				v = edge.Callee
				matched = true
				break
			}
		}
		if !matched {
			return errors.New("path continuity mismatch")
		}
	}
	if path.Nodes[n] != end || v != end {
		return errors.New("path end mismatch")
	}
	return nil
}

func (c *runner) oracleConnect() error {
	nodes, edges := PathInput(c.result.Graph, c.result.Request.Context.ID)
	budget := &retainedpath.Budget{Context: c.ctx, Left: c.result.Request.Limits.MaxPathWork}
	if c.boundary != nil {
		budget = retainedpath.NewObservationBudget(c.ctx)
	}
	root := c.result.Targets[0]
	for i := 1; i < len(c.result.Targets); i++ {
		t := &c.result.Targets[i]
		if root.Admission != Admitted || t.Admission != Admitted {
			continue
		}
		from, to := root.Resolution.Identity.ID, t.Resolution.Identity.ID
		if c.result.Request.Mode == Incoming {
			from, to = to, from
		}
		before := budget.Work
		result, err := oracleSearch(nodes, edges, from, to, budget)
		if err != nil {
			return err
		}
		if c.recording != nil && !c.recording.acquisitionStopped && c.recording.path == nil && result.Reason == "CANCELLED" {
			c.recording.path = &PathInterruption{TargetID: t.Requested.ID, Work: budget.Work - before}
		}
		t.Connection = Connection{From: from, To: to, Direction: "CALLER_TO_CALLEE", Status: result.Status, Reason: result.Reason, Path: result.Path, Work: budget.Work - before}
		if result.Status != "INCOMPLETE" {
			if err := oracleProve(edges, from, to, result.Status, result.Path); err != nil {
				return err
			}
		}
	}
	c.result.Usage.PathWork = budget.Work
	if budget.Reason == "OVERFLOW" {
		return errors.New("path work counter overflow")
	}
	return nil
}
