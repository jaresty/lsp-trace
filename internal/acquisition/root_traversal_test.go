package acquisition

import (
	"context"
	"encoding/json"
	"errors"
	"lsp-trace/internal/lsp"
	"reflect"
	"strings"
	"testing"
)

func TestIndependentRootsAndHistoricalReplay(t *testing.T) {
	for _, tc := range []struct {
		name                     string
		policy                   RootTraversalPolicy
		down, up                 int
		outFail, cancel, missing bool
		budget                   int
		wantOut, wantIn          int
	}{
		{name: "historical-absent", down: 1, up: 1, wantOut: 1},
		{name: "independent", policy: IndependentRootsV1, down: 1, up: 1, wantOut: 1, wantIn: 1},
		{name: "outgoing-unavailable", policy: IndependentRootsV1, down: 1, up: 1, outFail: true, wantOut: 1, wantIn: 1},
		{name: "down-zero", policy: IndependentRootsV1, up: 1, wantIn: 1},
		{name: "up-zero", policy: IndependentRootsV1, down: 1, wantOut: 1},
		{name: "both-zero", policy: IndependentRootsV1},
		{name: "whole-context-cancel", policy: IndependentRootsV1, down: 1, up: 1, cancel: true, wantOut: 1},
		{name: "shared-budget", policy: IndependentRootsV1, down: 1, up: 1, budget: 3, wantOut: 1},
		{name: "unresolved", policy: IndependentRootsV1, down: 1, up: 1, missing: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := item("a", 0)
			f := fixture()
			if !tc.missing {
				f.add(a)
			}
			if tc.outFail {
				f.errors["out:a"] = errors.New("unavailable outgoing")
			}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			if tc.cancel {
				f.hook = func(_ context.Context, key string) error {
					if key == "out:a" {
						cancel()
					}
					return nil
				}
			}
			q := request(a)
			q.RootTraversalPolicy = tc.policy
			q.Root.DownDepth = tc.down
			q.Root.UpDepth = tc.up
			if tc.budget > 0 {
				q.Limits.MaxRequests = new(tc.budget)
			}
			probe := func(context.Context, AcquisitionContext, Supply, string, lsp.Position, int, int) (DefinitionObservation, error) {
				return DefinitionObservation{}, errors.New("location unavailable")
			}
			got, n, err := AcquireNativeReplay(ctx, f, q, probe, nil)
			if err != nil {
				t.Fatal(err)
			}
			counts := map[string]int{}
			for _, call := range f.calls {
				counts[call]++
			}
			if counts["out:a"] != tc.wantOut || counts["in:a"] != tc.wantIn {
				t.Fatalf("independent root calls=%v want outgoing=%d incoming=%d", f.calls, tc.wantOut, tc.wantIn)
			}
			if tc.missing && len(got.Graph.Nodes) != 0 {
				t.Fatal("invented unresolved root")
			}
			if got.Usage.Requests > 100 || (tc.budget > 0 && got.Usage.Requests > tc.budget) {
				t.Fatal("shared budget exceeded")
			}
			nativeEquivalent(t, got, n)
			cache, path := n.Interruptions()
			ledger, err := CaptureSemanticLedger(ReplayInput{Request: got.Request, Policy: got.Policy, Records: got.Requests, CacheStops: append([]CacheQueryStop{}, cache...), PathStop: path}, nil, nil)
			if err != nil {
				t.Fatal(err)
			}
			semanticEquivalent(t, got, ledger)
			raw, err := json.Marshal(ledger.Intent)
			if err != nil {
				t.Fatal(err)
			}
			reopened := ledger
			if err := decodeSemanticJSON(raw, &reopened.Intent); err != nil {
				t.Fatal(err)
			}
			semanticEquivalent(t, got, reopened)
			if tc.policy == "" && strings.Contains(string(raw), "root_traversal_policy") {
				t.Fatal("historical absence changed bytes")
			}
			if tc.name == "independent" {
				reopened.Intent.Request.RootTraversalPolicy = ""
				if _, err := ReplaySemanticLedger(reopened); err == nil {
					t.Fatal("new observations reinterpreted as historical slice")
				}
			}
			t.Logf("policy=%q methods=%v", tc.policy, f.calls)
		})
	}
}

func TestIndependentRootsMultipleTargets(t *testing.T) {
	a, b := item("a", 0), item("b", 2)
	f := fixture()
	f.add(a)
	f.add(b)
	q := request(a, b)
	q.RootTraversalPolicy = IndependentRootsV1
	probe := func(context.Context, AcquisitionContext, Supply, string, lsp.Position, int, int) (DefinitionObservation, error) {
		return DefinitionObservation{}, errors.New("location unavailable")
	}
	got, n, err := AcquireNativeReplay(context.Background(), f, q, probe, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, target := range got.Targets {
		if !reflect.DeepEqual(target.Incoming.StartIDs, []string{target.Resolution.Identity.ID}) {
			t.Fatalf("not rooted independently: %+v", target)
		}
	}
	for _, key := range []string{"out:a", "in:a", "out:b", "in:b"} {
		count := 0
		for _, call := range f.calls {
			if call == key {
				count++
			}
		}
		if count != 1 {
			t.Fatalf("%s count=%d", key, count)
		}
	}
	prepares := 0
	for _, r := range got.Requests {
		if r.Method == "textDocument/prepareCallHierarchy" {
			prepares++
		}
	}
	if prepares != 2 {
		t.Fatalf("duplicate root prepares: %d", prepares)
	}
	nativeEquivalent(t, got, n)
}

func TestIndependentRootsDoNotStartIncomingAtOutgoingFrontier(t *testing.T) {
	a, b, c := item("a", 0), item("b", 2), item("c", 4)
	f := fixture()
	f.add(a)
	f.outgoing["a"] = []lsp.CallHierarchyOutgoingCall{{To: b, FromRanges: []lsp.Range{a.SelectionRange}}}
	f.incoming["a"] = []lsp.CallHierarchyIncomingCall{{From: c, FromRanges: []lsp.Range{c.SelectionRange}}}
	q := request(a)
	q.RootTraversalPolicy = IndependentRootsV1
	q.Root.DownDepth = 1
	q.Root.UpDepth = 1
	got, n, err := AcquireNativeReplay(context.Background(), f, q, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	target := got.Targets[0]
	if len(target.Outgoing.FrontierIDs) != 1 || reflect.DeepEqual(target.Outgoing.FrontierIDs, target.Incoming.StartIDs) || !reflect.DeepEqual(target.Incoming.StartIDs, []string{target.Resolution.Identity.ID}) {
		t.Fatalf("dependent incoming root: %+v", target)
	}
	if len(got.Graph.Nodes) != 3 || len(got.Graph.Edges) != 2 {
		t.Fatalf("directional neighborhoods: %+v", got.Graph)
	}
	for _, call := range f.calls {
		if call == "in:b" {
			t.Fatal("incoming queried outgoing frontier instead of declared root")
		}
	}
	nativeEquivalent(t, got, n)
}

func TestRootTraversalPolicyStrict(t *testing.T) {
	for _, raw := range []string{`null`, `""`, `"UNKNOWN"`, `"TRACE_INDEPENDENT_ROOTS_V1"`, `1`} {
		var p RootTraversalPolicy
		if err := json.Unmarshal([]byte(raw), &p); err == nil {
			t.Fatalf("invalid policy accepted: %s", raw)
		}
	}
	q := request(item("a", 0))
	q.RootTraversalPolicy = IndependentRootsV1
	q.Mode = Incoming
	if err := ValidateRequest(q); err == nil {
		t.Fatal("policy with incompatible mode accepted")
	}
}
