package acquisition

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"lsp-trace/internal/graph"
	"testing"
)

func eqRunner() *runner {
	r := &runner{ctx: context.Background()}
	r.result.Request.Mode = Slice
	r.result.Request.Context.ID = "synthetic"
	r.result.Request.Limits.MaxPathWork = 1000
	for _, id := range []string{"s", "a", "b", "t", "u", "z"} {
		r.result.Graph.Nodes = append(r.result.Graph.Nodes, graph.Node{ID: id})
	}
	// Reordered, branching shortest paths; two equal comparator keys have distinct occurrence pointers.
	for _, e := range [][3]string{{"s", "b", "sb"}, {"b", "t", "bt"}, {"a", "u", "au"}, {"s", "a", "sa"}, {"a", "t", "at"}, {"s", "a", "sa"}, {"b", "u", "bu"}} {
		r.result.Graph.Edges = append(r.result.Graph.Edges, graph.Edge{CallerNodeID: e[0], CalleeNodeID: e[1], RelationID: e[2], CallSites: []graph.Range{{}}})
	}
	for i, id := range []string{"s", "t", "u"} {
		r.result.Targets = append(r.result.Targets, TargetResult{Requested: Target{ID: fmt.Sprint(i)}, Admission: Admitted, Resolution: Resolution{Identity: &graph.Node{ID: id}}})
	}
	return r
}
func eqSnapshot(r *runner, e error) []byte {
	cs := []Connection{}
	for _, v := range r.result.Targets {
		cs = append(cs, v.Connection)
	}
	b, _ := json.Marshal(struct {
		Connections []Connection
		Work        int
		Error       string
		Recording   *PathInterruption
	}{cs, r.result.Usage.PathWork, fmt.Sprint(e), func() *PathInterruption {
		if r.recording != nil {
			return r.recording.path
		}
		return nil
	}()})
	return b
}
func TestOwnedConnectEquivalence(t *testing.T) {
	for _, name := range []string{"two-targets", "reverse-order", "incoming", "incoming-positive", "boundary", "boundary-cancel", "unreachable", "nonadmitted-root", "nonadmitted-target", "missing", "zero-hop", "same-target", "empty", "budget-zero", "budget-partial", "cancel-before", "cancel-during", "changed-graph"} {
		t.Run(name, func(t *testing.T) {
			setup := func() *runner {
				r := eqRunner()
				switch name {
				case "reverse-order":
					for i, j := 0, len(r.result.Graph.Edges)-1; i < j; i, j = i+1, j-1 {
						r.result.Graph.Edges[i], r.result.Graph.Edges[j] = r.result.Graph.Edges[j], r.result.Graph.Edges[i]
					}
				case "incoming":
					r.result.Request.Mode = Incoming
				case "incoming-positive":
					r.result.Request.Mode = Incoming
					for i := range r.result.Graph.Edges {
						e := &r.result.Graph.Edges[i]
						e.CallerNodeID, e.CalleeNodeID = e.CalleeNodeID, e.CallerNodeID
					}
				case "boundary", "boundary-cancel":
					r.boundary = ownedNoDispatchBoundary{t}
					r.result.Request.Limits.MaxPathWork = 0
					if name == "boundary-cancel" {
						r.ctx = &eqCancel{Context: context.Background(), at: 6}
						r.recording = &interruptionRecording{}
					}
				case "unreachable":
					r.result.Targets[1].Resolution.Identity.ID = "z"
				case "nonadmitted-root":
					r.result.Targets[0].Admission = ""
				case "nonadmitted-target":
					r.result.Targets[1].Admission = ""
				case "missing":
					r.result.Targets[1].Resolution.Identity.ID = "missing"
				case "zero-hop":
					r.result.Targets[1].Resolution.Identity.ID = "s"
				case "same-target":
					r.result.Targets[2].Resolution.Identity.ID = "t"
				case "empty":
					r.result.Graph.Nodes = nil
					r.result.Graph.Edges = nil
				case "budget-zero":
					r.result.Request.Limits.MaxPathWork = 0
				case "budget-partial":
					r.result.Request.Limits.MaxPathWork = 7
				case "cancel-before":
					ctx, cancel := context.WithCancel(context.Background())
					cancel()
					r.ctx = ctx
				case "cancel-during":
					r.ctx = &eqCancel{Context: context.Background(), at: 6}
					r.recording = &interruptionRecording{}
				case "changed-graph":
					r.result.Graph.Edges = nil
				}
				return r
			}
			a, b := setup(), setup()
			oracleConstructions = 0
			ae := a.oracleConnect()
			bc := oracleConstructions
			be := b.connect()
			if !bytes.Equal(eqSnapshot(a, ae), eqSnapshot(b, be)) {
				t.Fatalf("P3 output/work mismatch\nbaseline=%s\ncandidate=%s", eqSnapshot(a, ae), eqSnapshot(b, be))
			}
			if name == "incoming-positive" || name == "boundary" {
				for _, target := range b.result.Targets[1:] {
					if target.Connection.Status != "FOUND" {
						t.Fatalf("positive %s fixture: %+v", name, target.Connection)
					}
				}
				if name == "boundary" && b.result.Usage.PathWork != 23 {
					t.Fatalf("boundary work=%d; want 23 despite MaxPathWork=0", b.result.Usage.PathWork)
				}
			}
			if name == "two-targets" {
				if bc != 4 || b.result.Usage.PathWork != 23 {
					t.Fatalf("baseline constructions=%d candidate PathWork=%d; want 4,23", bc, b.result.Usage.PathWork)
				}
				for _, v := range b.result.Targets[1:] {
					if v.Connection.Status != "FOUND" {
						t.Fatalf("fixture not completed: %+v", v.Connection)
					}
				}
				t.Logf("byte-identical frozen connections/path/witness/errors; PathWork=%d", b.result.Usage.PathWork)
				t.Logf("P3 baseline bytes: %s", eqSnapshot(a, ae))
				t.Logf("P3 candidate bytes: %s", eqSnapshot(b, be))
			}
			if (name == "nonadmitted-root" || name == "missing" || name == "empty") && bc != 0 {
				t.Fatalf("oracle premature construction %d", bc)
			}
			if name == "changed-graph" {
				if b.result.Targets[1].Connection.Status != "NOT_FOUND_IN_RETAINED_GRAPH" {
					t.Fatal("stale graph reuse")
				}
			}
		})
	}
}

// Err-call threshold is deterministic; this does not simulate wall-time deadline equivalence.
type eqCancel struct {
	context.Context
	n, at int
}

func (c *eqCancel) Err() error {
	c.n++
	if c.n >= c.at {
		return context.Canceled
	}
	return nil
}

// connect must never dispatch native operations, even with an execution boundary.
type ownedNoDispatchBoundary struct{ t *testing.T }

func (b ownedNoDispatchBoundary) Reserve(context.Context, ScheduledOperation) (OperationAdmission, error) {
	b.t.Fatal("connect dispatched a native operation")
	return OperationAdmission{}, nil
}

func TestOwnedSeparateConnect(t *testing.T) {
	r := eqRunner()
	if err := r.connect(); err != nil {
		t.Fatal(err)
	}
	r.result.Graph.Edges = nil
	if err := r.connect(); err != nil {
		t.Fatal(err)
	}
	if r.result.Targets[1].Connection.Status != "NOT_FOUND_IN_RETAINED_GRAPH" {
		t.Fatal("P2/P3 reused adjacency across connect")
	}
	other := eqRunner()
	if err := other.connect(); err != nil || other.result.Targets[1].Connection.Status != "FOUND" {
		t.Fatalf("separate runner reused the empty graph: %v", err)
	}
	if err := r.connect(); err != nil || r.result.Targets[1].Connection.Status != "NOT_FOUND_IN_RETAINED_GRAPH" {
		t.Fatalf("separate runner contaminated the first graph: %v", err)
	}
}
