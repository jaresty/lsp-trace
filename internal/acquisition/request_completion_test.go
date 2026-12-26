package acquisition

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"testing"

	"lsp-trace/internal/lsp"
)

func completionRequest(a lsp.CallHierarchyItem, rest ...lsp.CallHierarchyItem) Request {
	q := request(a, rest...)
	q.RootTraversalPolicy = IndependentRootsV1
	q.CompletionPolicy = RequestScopeV1
	q.Root.DownDepth = 1
	q.Root.UpDepth = 0
	return q
}
func completionAcquire(t *testing.T, f *fakeClient, q Request) Result {
	t.Helper()
	r, n, err := AcquireNativeReplay(context.Background(), f, q, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	native, err := ReplayNative(n)
	if err != nil {
		t.Fatal(err)
	}
	cache, path := n.Interruptions()
	in := ReplayInput{Request: q, Policy: r.Policy, Records: r.Requests, CacheStops: append([]CacheQueryStop{}, cache...), PathStop: path}
	records, err := ReplayRecords(in)
	if err != nil {
		t.Fatal(err)
	}
	ledger, err := CaptureSemanticLedger(in, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	semantic, err := ReplaySemanticLedger(ledger)
	if err != nil {
		t.Fatal(err)
	}
	for name, got := range map[string]*RequestCompletion{"native": native.Result.RequestCompletion, "records": records.Result.RequestCompletion, "semantic": semantic.RequestCompletion} {
		if !reflect.DeepEqual(r.RequestCompletion, got) {
			t.Fatalf("%s completion differs: producer=%+v replay=%+v", name, r.RequestCompletion, got)
		}
	}
	return r
}
func TestRequestCompletionDepthBoundaryIsComplete(t *testing.T) {
	a, b := item("a", 0), item("b", 2)
	f := fixtureForEdge(a, b)
	r := completionAcquire(t, f, completionRequest(a))
	c := r.RequestCompletion
	if c == nil || c.Status != CompletionComplete || len(c.DepthBoundaryIDs) != 1 || c.Targets[0].Incoming.Status != CompletionNotRequested {
		t.Fatalf("request completion: %+v", c)
	}
	if len(r.Targets[0].Incoming.Expansions) != 0 || len(r.Targets[0].Incoming.FrontierIDs) != 0 {
		t.Fatal("zero depth invented a frontier")
	}
	if r.AcquisitionComplete {
		t.Fatal("legacy depth accounting was silently upgraded")
	}
}
func TestRequestCompletionNodeCapDropsObservedCandidates(t *testing.T) {
	for _, tc := range []struct {
		name            string
		endpoints, cap  int
		duplicate, self bool
		omitted         int
	}{
		{"31-at-16", 31, 16, false, false, 16}, {"equal-cap-no-loss", 15, 16, false, false, 0}, {"duplicates-and-self", 15, 16, true, true, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := item("a", 0)
			f := fixture()
			f.add(a)
			for i := 0; i < tc.endpoints; i++ {
				b := item(fmt.Sprintf("b%02d", i), uint32(i+2))
				call := lsp.CallHierarchyOutgoingCall{To: b, FromRanges: []lsp.Range{a.SelectionRange}}
				f.outgoing[a.Name] = append(f.outgoing[a.Name], call)
				if tc.duplicate {
					f.outgoing[a.Name] = append(f.outgoing[a.Name], call)
				}
			}
			if tc.self {
				f.outgoing[a.Name] = append(f.outgoing[a.Name], lsp.CallHierarchyOutgoingCall{To: a, FromRanges: []lsp.Range{a.SelectionRange}})
			}
			q := completionRequest(a)
			q.Limits.MaxNodes = tc.cap
			r := completionAcquire(t, f, q)
			c := r.RequestCompletion
			counts := c.Targets[0].Outgoing.Observations[0].Candidates
			if c.Targets[0].Outgoing.Observations[0].CallsEvidence != SuccessNonempty {
				t.Fatal("node admission loss downgraded complete CALLS evidence")
			}
			if counts == nil || counts.Observed != tc.endpoints || counts.Admitted != tc.endpoints-tc.omitted || counts.OmittedMaxNodes != tc.omitted {
				t.Fatalf("wrong distinct denominator: %+v", counts)
			}
			want := CompletionComplete
			if tc.omitted > 0 {
				want = CompletionPartial
			}
			if c.Status != want {
				t.Fatalf("status=%s want=%s", c.Status, want)
			}
		})
	}
}
func TestRequestCompletionZeroDepthAndZeroCalls(t *testing.T) {
	for _, depth := range []int{0, 1} {
		t.Run(fmt.Sprint(depth), func(t *testing.T) {
			a := item("a", 0)
			f := fixture()
			f.add(a)
			q := completionRequest(a)
			q.Root.DownDepth = depth
			r := completionAcquire(t, f, q)
			if len(r.Graph.Nodes) != 1 || r.RequestCompletion.Status != CompletionComplete {
				t.Fatal("root-only completion lost")
			}
			want := CompletionComplete
			if depth == 0 {
				want = CompletionNotRequested
			}
			if r.RequestCompletion.Targets[0].Outgoing.Status != want {
				t.Fatal("not-requested confused with observed-empty")
			}
		})
	}
}
func TestRequestCompletionFailureAndPathAccounting(t *testing.T) {
	a, b := item("a", 0), item("b", 2)
	t.Run("missing", func(t *testing.T) {
		r := completionAcquire(t, fixture(), completionRequest(a))
		if r.RequestCompletion.Status != CompletionPartial || r.RequestCompletion.Targets[0].Outgoing.Status != CompletionPartial {
			t.Fatal("missing root is not successful empty")
		}
	})
	t.Run("call-failure", func(t *testing.T) {
		f := fixture()
		f.add(a)
		f.errors["out:a"] = errors.New("controlled unavailable")
		r := completionAcquire(t, f, completionRequest(a))
		if r.RequestCompletion.Status != CompletionPartial || r.RequestCompletion.Targets[0].Outgoing.Observations[0].Candidates != nil {
			t.Fatal("failed observation fabricated counts")
		}
	})
	for _, budget := range []int{0, 1000} {
		t.Run(fmt.Sprintf("path-%d", budget), func(t *testing.T) {
			f := fixtureForEdge(a, b)
			q := completionRequest(a, b)
			q.Limits.MaxPathWork = budget
			r := completionAcquire(t, f, q)
			want := CompletionComplete
			if budget == 0 {
				want = CompletionPartial
			}
			if r.RequestCompletion.Status != want || r.RequestCompletion.Targets[0].Outgoing.Status != CompletionComplete {
				t.Fatalf("post-path status: %+v", r.RequestCompletion)
			}
		})
	}
}
func TestRequestCompletionProducerReplayMismatch(t *testing.T) {
	a, b := item("a", 0), item("b", 2)
	for _, mutate := range []func(*RequestCompletion){
		func(c *RequestCompletion) { c.Status = CompletionPartial },
		func(c *RequestCompletion) { c.DepthBoundaryIDs = nil },
		func(c *RequestCompletion) { c.Targets[0].Outgoing.Observations[0].Candidates.Observed++ },
	} {
		r := completionAcquire(t, fixtureForEdge(a, b), completionRequest(a))
		mutate(r.RequestCompletion)
		if err := ValidateResult(r); err == nil {
			t.Fatal("producer completion mutation accepted")
		}
	}
}
func TestRequestCompletionPolicyStrict(t *testing.T) {
	for _, raw := range []string{`null`, `""`, `"UNKNOWN"`, `1`, `true`, `{}`, `[]`} {
		var p CompletionPolicy
		if json.Unmarshal([]byte(raw), &p) == nil {
			t.Fatalf("accepted %s", raw)
		}
	}
	a := item("a", 0)
	q := completionRequest(a)
	q.RootTraversalPolicy = ""
	if ValidateRequest(q) == nil {
		t.Fatal("unsupported policy combination accepted")
	}
	for _, root := range []RootTraversalPolicy{CensusFrontiersV1, IndependentRootsV1} {
		f := fixture()
		f.add(a)
		q := request(a)
		q.RootTraversalPolicy = root
		r := completionAcquire(t, f, q)
		if r.RequestCompletion != nil {
			t.Fatal("census evidence policy manufactured trace completion")
		}
	}
}
