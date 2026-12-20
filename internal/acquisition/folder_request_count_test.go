package acquisition

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"testing"
	"time"

	syntax "lsp-trace/internal/adr0011methodsyntax"
	"lsp-trace/internal/graph"
	"lsp-trace/internal/lsp"
)

func emptyCountProbe(_ context.Context, _ AcquisitionContext, _ Supply, method string, _ lsp.Position, _, _ int) (DefinitionObservation, error) {
	raw := []byte(`[]`)
	locations, failure := syntax.ParseRaw(method, raw, 1000)
	if failure != nil {
		return DefinitionObservation{}, fmt.Errorf("parse: %v", failure)
	}
	pair, err := json.Marshal(struct{ ResultBase64 []byte }{raw})
	return DefinitionObservation{Pair: pair, Locations: locations}, err
}

// Decode the actual wire distinction between an absent budget and an elected
// numeric budget. The guard also runs against the pre-change integer schema.
func requestBudget(t *testing.T, q Request, budget *int) Request {
	t.Helper()
	raw, err := json.Marshal(q)
	if err != nil {
		t.Fatal(err)
	}
	var wire map[string]json.RawMessage
	if err = json.Unmarshal(raw, &wire); err != nil {
		t.Fatal(err)
	}
	var limits map[string]json.RawMessage
	if err = json.Unmarshal(wire["limits"], &limits); err != nil {
		t.Fatal(err)
	}
	delete(limits, "max_requests")
	if budget != nil {
		limits["max_requests"], err = json.Marshal(*budget)
		if err != nil {
			t.Fatal(err)
		}
	}
	wire["limits"], err = json.Marshal(limits)
	if err != nil {
		t.Fatal(err)
	}
	raw, err = json.Marshal(wire)
	if err != nil {
		t.Fatal(err)
	}
	var result Request
	if err = json.Unmarshal(raw, &result); err != nil {
		t.Fatal(err)
	}
	return result
}

func countFixture(t *testing.T) (*supplyClient, Request) {
	f := &supplyClient{fakeClient: fixture()}
	root := item("root", 0)
	f.add(root)
	for i := 1; i <= 520; i++ {
		child := item(fmt.Sprintf("child%d", i), uint32(i))
		f.edge(root, child)
	}
	q := request(root)
	q.Root.DownDepth, q.Root.UpDepth = 3, 3
	q.Limits.MaxNodes = 600
	q.Limits.MaxEvidenceBytes, q.Limits.MaxResponseBytes = 32<<20, 1<<20
	q.Limits.Timeout = 30 * time.Second
	return f, requestBudget(t, q, nil)
}

func roundtripCountResult(t *testing.T, r Result) Result {
	t.Helper()
	raw, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	var decoded Result
	if err = json.Unmarshal(raw, &decoded); err != nil {
		t.Fatal(err)
	}
	var wire struct {
		Graph json.RawMessage `json:"graph"`
	}
	if err = json.Unmarshal(raw, &wire); err != nil {
		t.Fatal(err)
	}
	decoded.Graph, err = graph.DecodeNativeV3(wire.Graph)
	if err != nil {
		t.Fatal(err)
	}
	return decoded
}

func TestSharedRequestBudgetAbsent(t *testing.T) {
	for _, mixed := range []bool{false, true} {
		t.Run(fmt.Sprint(mixed), func(t *testing.T) {
			f, q := countFixture(t)
			var r Result
			var err error
			if mixed {
				r, err = AcquireMixed(context.Background(), f, q, emptyCountProbe)
			} else {
				r, err = Acquire(context.Background(), f, q)
			}
			if err != nil {
				t.Fatal(err)
			}
			if r.Usage.Requests <= 1000 {
				t.Fatalf("shared attempts=%d; want >1000", r.Usage.Requests)
			}
			if err = ValidateResult(r); err != nil {
				t.Fatal(err)
			}
			decoded := roundtripCountResult(t, r)
			if err = ValidateResult(decoded); err != nil {
				t.Fatalf("roundtrip replay: %v", err)
			}
			bad := decoded
			bad.Requests = append([]RequestRecord(nil), decoded.Requests...)
			bad.Requests[0].ID = "forged"
			if ValidateResult(bad) == nil {
				t.Fatal("malformed request identity accepted")
			}
			bad = decoded
			bad.Requests = append([]RequestRecord(nil), decoded.Requests...)
			bad.Requests[0].EvidenceBytes++
			if ValidateResult(bad) == nil {
				t.Fatal("malformed evidence accepted")
			}
			bad = decoded
			bad.Graph.Nodes = append([]graph.Node(nil), decoded.Graph.Nodes...)
			bad.Graph.Nodes[0].ID = "forged-digest"
			if ValidateResult(bad) == nil {
				t.Fatal("malformed node digest accepted")
			}
			t.Logf("shared attempts=%d; roundtrip replay valid", r.Usage.Requests)
		})
	}
}

func TestSharedRequestBudgetExplicit(t *testing.T) {
	for _, n := range []int{0, 2, 1000} {
		t.Run(fmt.Sprint(n), func(t *testing.T) {
			f, q := countFixture(t)
			q = requestBudget(t, q, &n)
			r, err := AcquireMixed(context.Background(), f, q, emptyCountProbe)
			if err != nil {
				t.Fatal(err)
			}
			if r.Usage.Requests != n {
				t.Fatalf("elected=%d attempts=%d", n, r.Usage.Requests)
			}
			if err = ValidateResult(r); err != nil {
				t.Fatal(err)
			}
			decoded := roundtripCountResult(t, r)
			if err = ValidateResult(decoded); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestSharedRequestCancellation(t *testing.T) {
	f, q := countFixture(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	r, err := AcquireMixed(ctx, f, q, emptyCountProbe)
	if err != nil {
		t.Fatal(err)
	}
	if r.Usage.Requests != 0 || len(f.calls) != 0 {
		t.Fatal("canceled acquisition performed effects")
	}
	if err = ValidateResult(r); err != nil {
		t.Fatal(err)
	}
}

func TestSharedRequestBudgetSnapshot(t *testing.T) {
	f, q := countFixture(t)
	q = requestBudget(t, q, new(2))
	f.hook = func(context.Context, string) error { *q.Limits.MaxRequests = 10000; return nil }
	r, err := AcquireMixed(context.Background(), f, q, emptyCountProbe)
	if err != nil {
		t.Fatal(err)
	}
	if *q.Limits.MaxRequests != 10000 || r.Usage.Requests != 2 || *r.Request.Limits.MaxRequests != 2 {
		t.Fatal("mutable budget changed execution")
	}
}

func TestSharedRequestCountBeforeEffect(t *testing.T) {
	for _, canceled := range []bool{false, true} {
		t.Run(fmt.Sprint(canceled), func(t *testing.T) {
			f, q := countFixture(t)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			if canceled {
				cancel()
			}
			c := newRunner(ctx, f, q)
			c.result.Usage.Requests = math.MaxInt
			called := false
			_, rec := c.invoke("root", "test", "", nil, func(context.Context) (any, error) { called = true; return nil, nil })
			want := "REQUEST_COUNT_OVERFLOW"
			if canceled {
				want = context.Canceled.Error()
			}
			if called || rec.Attempted || rec.Reason != want || c.result.Usage.Requests != math.MaxInt || c.result.Usage.EvidenceBytes != 0 {
				t.Fatalf("effect=%t reason=%s requests=%d evidence=%d", called, rec.Reason, c.result.Usage.Requests, c.result.Usage.EvidenceBytes)
			}
		})
	}
}
