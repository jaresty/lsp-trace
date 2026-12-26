package inventory

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"testing"

	ac "lsp-trace/internal/acquisition"
	"lsp-trace/internal/graph"
)

func TestRelationshipDirectionStates(t *testing.T) {
	for _, tc := range []struct {
		name, want string
		change     func(*ac.MixedExecutionResult)
	}{
		{"empty", "SUCCESSFUL_EMPTY", func(*ac.MixedExecutionResult) {}},
		{"absent typed result", "UNKNOWN", func(p *ac.MixedExecutionResult) { p.Operations[2].Result.Value = ac.OperationValue{} }},
		{"capture partial", "PARTIAL", func(p *ac.MixedExecutionResult) { p.Operations[2].Result.CaptureComplete = false }},
		{"failed", "UNAVAILABLE", func(p *ac.MixedExecutionResult) { p.Operations[2].Result.Outcome = "FAILED" }},
		{"frontier", "FRONTIER", func(p *ac.MixedExecutionResult) { p.Targets[0].Outgoing.FrontierIDs = []string{"a"} }},
		{"expansion failed", "UNAVAILABLE", func(p *ac.MixedExecutionResult) {
			p.Operations = p.Operations[:2]
			p.Targets[0].Outgoing.Expansions = []ac.Expansion{{NodeID: "a", Status: ac.Failed}}
		}},
		{"contradictory consumers", "PARTIAL", func(p *ac.MixedExecutionResult) {
			failed := p.Operations[2]
			failed.Result.Outcome = "FAILED"
			failed.Result.Binding.UseID = "failed-use"
			p.Operations = append(p.Operations, failed)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p, raw := relationshipFixture()
			tc.change(&p)
			v, _, err := relationsView(context.Background(), "revision", p, nil, raw, "utf-16", RelationsRequest{NodeIDs: []string{"a"}, Direction: "outgoing", Kind: "observations"})
			if err != nil || v.Summary.Directions[0].State != tc.want {
				t.Fatalf("P4 state want=%s got=%+v err=%v", tc.want, v, err)
			}
		})
	}
}

func TestRelationshipConsumerUsesAndObservationPages(t *testing.T) {
	p, raw := relationshipFixture()
	p.LocalUses = []ac.LocalUseEvent{{Use: ac.LocalOperationUse{NodeID: "a", TargetID: "t3", ExecutionID: "exec", Direction: ac.IncomingDirection}, Binding: ac.OperationBinding{ExecutionID: "exec", UseID: "local-use", Disposition: ac.OperationReused}}}
	q := RelationsRequest{NodeIDs: []string{"a"}, Direction: "incoming", Kind: "observations", Page: PageRequest{Size: 1}}
	var uses []string
	for {
		v, page, err := relationsView(context.Background(), "revision", p, nil, raw, "utf-16", q)
		if err != nil {
			t.Fatal(err)
		}
		s := v.Summary.Directions[0]
		if s.OperationUses != 2 || s.LocalUses != 1 || s.UniqueExecutions != 1 || s.ObservationEntries != 1 || len(s.Uses) != 3 {
			t.Fatalf("P4 consumers vs executions %+v", s)
		}
		for _, r := range v.Rows {
			for _, c := range r.Observation.Consumers {
				uses = append(uses, c.UseID)
			}
		}
		if page.Next == "" {
			break
		}
		q.Page.After = page.Next
	}
	if !reflect.DeepEqual(uses, []string{"use1", "use2"}) {
		t.Fatal("P3/P5 observation multiset", uses)
	}
	// A nonempty typed result without exact raw entries must never be reconstructed.
	delete(raw, "exec")
	q.Page.After = ""
	if _, _, err := relationsView(context.Background(), "revision", p, nil, raw, "utf-16", q); !errors.Is(err, ErrInvalid) {
		t.Fatal("P3 raw evidence reconstructed", err)
	}
}

func TestRelationshipDiscoveryCursorAndInvalidSelection(t *testing.T) {
	p, raw := relationshipFixture()
	q := DiscoveryRequest{Name: "Same", Page: PageRequest{Size: 1}}
	v, page, err := discoveryView(context.Background(), "revision", p, nil, "/work", "utf-16", q)
	if err != nil || len(v.Candidates) != 1 || !v.Ambiguous {
		t.Fatal("P1 page-local ambiguity", v, err)
	}
	q.Page.After = page.Next
	next, _, err := discoveryView(context.Background(), "revision", p, nil, "/work", "utf-16", q)
	if err != nil || next.Candidates[0].NodeID == v.Candidates[0].NodeID {
		t.Fatal("P5 discovery enumeration", next, err)
	}
	q.File = "a.go"
	if _, _, err := discoveryView(context.Background(), "revision", p, nil, "/work", "utf-16", q); !errors.Is(err, ErrStale) {
		t.Fatal("P5 changed discovery cursor", err)
	}
	if _, _, err := relationsView(context.Background(), "revision", p, nil, raw, "utf-16", RelationsRequest{NodeIDs: []string{"a"}, Kind: "graph", Direction: "both", Page: PageRequest{After: page.Next}}); !errors.Is(err, ErrStale) {
		t.Fatal("P5 cross mode cursor", err)
	}
	for _, bad := range []DiscoveryRequest{{Position: &graph.Position{}}, {Page: PageRequest{Size: -1}}} {
		if _, _, err := discoveryView(context.Background(), "revision", p, nil, "/work", "utf-16", bad); !errors.Is(err, ErrInvalid) {
			t.Fatal("P5 invalid discovery", err)
		}
	}
	if _, _, err := discoveryView(context.Background(), "another-run", p, nil, "/work", "utf-16", DiscoveryRequest{Page: PageRequest{After: page.Next}}); !errors.Is(err, ErrStale) {
		t.Fatal("P5 different run cursor", err)
	}
}

func TestRelationshipUnsupportedCarrierAndCancellation(t *testing.T) {
	o := &Owner{state: snapshot{Run: "r", Status: "ready"}}
	for _, q := range []Selection{{Discovery: &DiscoveryRequest{}}, {Relations: &RelationsRequest{NodeIDs: []string{"cannot-resolve"}, Kind: "graph", Direction: "both"}}} {
		v, err := o.ReadContext(context.Background(), "r", q)
		if err != nil {
			t.Fatal(err)
		}
		if v.Discovery != nil && (v.Discovery.Availability != "UNAVAILABLE" || v.Discovery.Reason == "") {
			t.Fatal("P6 unsupported discovery", v)
		}
		if v.Relations != nil && (v.Relations.Availability != "UNAVAILABLE" || v.Relations.Reason == "") {
			t.Fatal("P6 unsupported relations", v)
		}
		if v.Page.Total != 0 || v.ReferenceValidation != "" {
			t.Fatal("P6 forged availability", v)
		}
	}
	if _, err := o.ReadContext(nil, "r", Selection{Discovery: &DiscoveryRequest{}}); !errors.Is(err, ErrInvalid) {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := o.ReadContext(ctx, "r", Selection{Discovery: &DiscoveryRequest{}}); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	// Mixed modes must fail even for an otherwise unsupported carrier.
	if _, err := o.Read("r", Selection{Discovery: &DiscoveryRequest{}, Structure: true}); !errors.Is(err, ErrInvalid) {
		t.Fatal("P5 mixed unsupported", err)
	}
	if _, _, _, err := relationshipPage(PageRequest{After: "invalid"}, "revision", "discovery", json.RawMessage(`{}`), 0); !errors.Is(err, ErrInvalid) {
		t.Fatal("P5 malformed cursor", err)
	}
}
