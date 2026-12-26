package inventory

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"testing"

	ac "lsp-trace/internal/acquisition"
	"lsp-trace/internal/graph"
	"lsp-trace/internal/lsp"
)

func relationshipFixture() (ac.MixedExecutionResult, map[string]json.RawMessage) {
	a := graph.Node{ID: "a", Item: graph.Item{Name: "Same", Kind: 12, URI: "file:///work/a.go", Range: graph.Range{End: graph.Position{Line: 4}}, SelectionRange: graph.Range{}}}
	b := a
	b.ID = "b"
	b.URI = "file:///work/b.go"
	site := graph.Range{Start: graph.Position{Line: 2}, End: graph.Position{Line: 2, Character: 3}}
	outside := lsp.CallHierarchyItem{Name: "Outside", Kind: 12, URI: "file:///outside.go", Range: lsp.Range{}, SelectionRange: lsp.Range{}}
	incoming := []lsp.CallHierarchyIncomingCall{{From: outside, FromRanges: []lsp.Range{{Start: lsp.Position{Line: 7}, End: lsp.Position{Line: 7, Character: 4}}, {Start: lsp.Position{Line: 7}, End: lsp.Position{Line: 7, Character: 4}}}}}
	empty := []lsp.CallHierarchyOutgoingCall{}
	event := ac.OperationEvent{Scheduled: ac.ScheduledOperation{NodeID: "a", TargetID: "t", Method: "callHierarchy/incomingCalls"}, Result: ac.OperationResult{Binding: ac.OperationBinding{ExecutionID: "exec", UseID: "use1", Disposition: ac.OperationIssued}, Outcome: "SUCCESS", CaptureComplete: true, Value: ac.OperationValue{Incoming: &incoming}}}
	event.Scheduled.Params, _ = json.Marshal(struct {
		Item lsp.CallHierarchyItem `json:"item"`
	}{lsp.CallHierarchyItem{Name: a.Name, URI: a.URI}})
	reused := event
	reused.Result.Binding.UseID = "use2"
	reused.Result.Binding.Disposition = ac.OperationReused
	reused.Scheduled.TargetID = "t2"
	out := ac.OperationEvent{Scheduled: ac.ScheduledOperation{NodeID: "a", TargetID: "t", Method: "callHierarchy/outgoingCalls"}, Result: ac.OperationResult{Binding: ac.OperationBinding{ExecutionID: "empty", UseID: "use3"}, Outcome: "SUCCESS", CaptureComplete: true, Value: ac.OperationValue{Outgoing: &empty}}}
	raw, _ := json.Marshal(incoming)
	return ac.MixedExecutionResult{Graph: graph.Result{Nodes: []graph.Node{b, a}, Edges: []graph.Edge{{RelationID: "r1", CallerNodeID: "b", CalleeNodeID: "a", CallSites: []graph.Range{site}}, {RelationID: "r2", CallerNodeID: "b", CalleeNodeID: "a", CallSites: []graph.Range{site}}, {RelationID: "self", CallerNodeID: "a", CalleeNodeID: "a", CallSites: []graph.Range{}}}}, Operations: []ac.OperationEvent{event, reused, out}, Targets: []ac.TargetResult{{Requested: ac.Target{ID: "t"}, Incoming: ac.DirectionResult{Expansions: []ac.Expansion{{NodeID: "a", Status: ac.Partial, Reason: "outside capture"}}}}}}, map[string]json.RawMessage{"exec": raw, "empty": json.RawMessage("[]")}
}

// This guard deliberately reads the public JSON shape so it also runs against
// the pre-repair implementation, where consumer attribution was singular.
func TestRelationshipReuseEntryIdentity(t *testing.T) {
	p, raw := relationshipFixture()
	q := RelationsRequest{NodeIDs: []string{"a"}, Direction: "incoming", Kind: "observations", Page: PageRequest{Size: 100}}
	v, _, err := relationsView(context.Background(), "revision", p, nil, raw, "utf-16", q)
	if err != nil {
		t.Fatal(err)
	}
	data, _ := json.Marshal(v.Rows)
	var rows []struct {
		Observation struct{ Consumers []struct{ UseID string } }
	}
	if err := json.Unmarshal(data, &rows); err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || len(rows[0].Observation.Consumers) != 2 {
		t.Fatalf("R1 execution-entry identity: want one row with two consumers, got %s", data)
	}
	if rows[0].Observation.Consumers[0].UseID != "use1" || rows[0].Observation.Consumers[1].UseID != "use2" {
		t.Fatalf("R1 execution-entry identity: wrong consumers %s", data)
	}
	t.Log("R1 execution-entry identity: pass")
}

func TestRelationshipReuseSelectionAndPaging(t *testing.T) {
	p, raw := relationshipFixture()
	// One execution consumed by two selected graph identities. Neither identity
	// is proof that the provider item binds to a graph node.
	p.Operations[1].Scheduled.NodeID = "b"
	p.Targets = nil
	q := RelationsRequest{NodeIDs: []string{"a", "b"}, Direction: "incoming", Kind: "observations", Page: PageRequest{Size: 100}}
	read := func(q RelationsRequest) (*RelationsView, *PageInfo) {
		t.Helper()
		v, page, err := relationsView(context.Background(), "revision", p, nil, raw, "utf-16", q)
		if err != nil {
			t.Fatal(err)
		}
		return v, page
	}
	v, page := read(q)
	if page.Total != 1 || v.Summary.MatchingRows != 1 || len(v.Rows) != 1 {
		t.Fatal("unique global denominator", v, page)
	}
	o := v.Rows[0].Observation
	want := []RelationshipConsumer{
		{UseID: "use1", OperationOrdinal: 0, TargetID: "t", Method: "callHierarchy/incomingCalls", Disposition: "ISSUED", State: "OBSERVED_NONEMPTY", Query: v.Selected[0]},
		{UseID: "use2", OperationOrdinal: 1, TargetID: "t2", Method: "callHierarchy/incomingCalls", Disposition: "REUSED", State: "OBSERVED_NONEMPTY", Query: v.Selected[1]},
	}
	if !reflect.DeepEqual(o.Consumers, want) || o.Query.NodeID != "" || o.Query.SourceBinding != "UNKNOWN" || o.Endpoint.NodeID != "" || o.RelationBinding != "UNKNOWN" {
		t.Fatal("exact consumers and unknown binding", o)
	}
	for _, s := range v.Summary.Directions {
		if s.OperationUses != 1 || s.UniqueExecutions != 1 || s.ObservationEntries != 1 || s.State != "OBSERVED_NONEMPTY" {
			t.Fatal("per-node denominator", s)
		}
	}
	q.NodeIDs = []string{"b"} // ISSUED use is outside the selection.
	v, page = read(q)
	if page.Total != 1 || !reflect.DeepEqual(v.Rows[0].Observation.Consumers, want[1:]) {
		t.Fatal("REUSED-only selected consumer lost", v)
	}
	q.NodeIDs = []string{"a"}
	v, _ = read(q)
	if !reflect.DeepEqual(v.Rows[0].Observation.Consumers, want[:1]) {
		t.Fatal("unselected attribution leaked", v)
	}

	other := p.Operations[0]
	other.Result.Binding.ExecutionID = "exec2"
	other.Result.Binding.UseID = "use4"
	p.Operations = append(p.Operations, other)
	raw["exec2"] = append(json.RawMessage(nil), raw["exec"]...)
	v, page = read(q)
	if page.Total != 2 || len(v.Rows) != 2 || v.Rows[0].Observation.ExecutionID != "exec" || v.Rows[1].Observation.ExecutionID != "exec2" {
		t.Fatal("two identical payload executions must produce two entries", v, page)
	}
	p.Operations = p.Operations[:3]

	// Equal JSON from distinct executions never coalesces; equal entries and
	// sites within an execution keep their original ordinals, including zero sites.
	entries := p.Operations[0].Result.Value.Incoming
	duplicate := (*entries)[0]
	zero := duplicate
	zero.FromRanges = []lsp.Range{}
	*entries = append(*entries, duplicate, zero)
	raw["exec"], _ = json.Marshal(*entries)
	var originals []json.RawMessage
	if err := json.Unmarshal(raw["exec"], &originals); err != nil {
		t.Fatal(err)
	}
	other = p.Operations[0]
	other.Result.Binding.ExecutionID = "exec2"
	other.Result.Binding.UseID = "use4"
	p.Operations = append(p.Operations, other)
	raw["exec2"] = append(json.RawMessage(nil), raw["exec"]...)
	q.NodeIDs = []string{"b", "a", "b"}
	full, _ := read(q)
	if len(full.Rows) != 6 || full.Summary.MatchingRows != 6 {
		t.Fatal("distinct executions/entries merged", full)
	}
	if s := full.Summary.Directions[0]; s.OperationUses != 2 || s.UniqueExecutions != 2 || s.ObservationEntries != 6 {
		t.Fatal("node a summary", s)
	}
	if s := full.Summary.Directions[1]; s.OperationUses != 1 || s.UniqueExecutions != 1 || s.ObservationEntries != 3 {
		t.Fatal("node b summary", s)
	}
	var got []RelationshipRow
	q.Page.Size = 1
	for {
		v, page = read(q)
		if page.Total != 6 || !reflect.DeepEqual(v.Summary, full.Summary) {
			t.Fatal("page-local denominator", v, page)
		}
		got = append(got, v.Rows...)
		if page.Next == "" {
			break
		}
		q.Page.After = page.Next
		q.NodeIDs = []string{"a", "b"}
		q.Page.Size = 2 // cursor is not tied to page size.
	}
	if !reflect.DeepEqual(got, full.Rows) {
		t.Fatal("paging changed attribution or repeated rows", got)
	}
	for i, row := range got {
		o := row.Observation
		id, consumers := "exec", 2
		if i >= 3 {
			id, consumers = "exec2", 1
		}
		if !reflect.DeepEqual(o.RawEntry, originals[i%3]) {
			t.Fatal("original raw entry changed", o)
		}
		if o.ExecutionID != id || o.EntryOrdinal != i%3 || len(o.Consumers) != consumers {
			t.Fatal("execution-entry identity", o)
		}
		if i%3 == 2 {
			if o.Sites == nil || len(o.Sites) != 0 {
				t.Fatal("zero-site entry lost", o)
			}
		} else if len(o.Sites) != 2 || o.Sites[0].Ordinal != 0 || o.Sites[1].Ordinal != 1 || o.Sites[0].Range != o.Sites[1].Range {
			t.Fatal("duplicate sites lost", o)
		}
	}
	if !reflect.DeepEqual(got[0].Observation.RawEntry, got[3].Observation.RawEntry) {
		t.Fatal("fixture requires identical execution payloads")
	}
}

func TestRelationshipOutgoingReuseQuery(t *testing.T) {
	p, raw := relationshipFixture()
	incoming := (*p.Operations[0].Result.Value.Incoming)[0]
	calls := []lsp.CallHierarchyOutgoingCall{{To: incoming.From, FromRanges: incoming.FromRanges}}
	p.Operations = p.Operations[:2]
	for i := range p.Operations {
		p.Operations[i].Scheduled.Method = "callHierarchy/outgoingCalls"
		p.Operations[i].Result.Value = ac.OperationValue{Outgoing: &calls}
	}
	raw["exec"], _ = json.Marshal(calls)
	v, page, err := relationsView(context.Background(), "revision", p, nil, raw, "utf-16", RelationsRequest{NodeIDs: []string{"a"}, Direction: "outgoing", Kind: "observations"})
	if err != nil || page.Total != 1 {
		t.Fatal(v, page, err)
	}
	o := v.Rows[0].Observation
	if o.Query.URI != "file:///work/a.go" || o.Query.NodeID != "" || o.Sites[0].URI != o.Query.URI || len(o.Consumers) != 2 || o.Consumers[1].Method != "callHierarchy/outgoingCalls" {
		t.Fatal("retained query and caller sites", o)
	}
}

func TestRelationshipDiscovery(t *testing.T) {
	p, _ := relationshipFixture()
	q := DiscoveryRequest{Name: "Same", Page: PageRequest{Size: 10}}
	v, page, err := discoveryView(context.Background(), "run-revision", p, nil, "/work", "utf-16", q)
	if err != nil || v.Matches != 2 || !v.Ambiguous || len(v.Candidates) != 2 || page.Total != 2 {
		t.Fatalf("P1 ambiguity: %+v %v", v, err)
	}
	q.File = "a.go"
	v, _, err = discoveryView(context.Background(), "run-revision", p, nil, "/work", "utf-16", q)
	if err != nil || v.Matches != 1 || v.Ambiguous || v.Candidates[0].NodeID != "a" {
		t.Fatalf("P1 file disambiguation: %+v %v", v, err)
	}
	q.Position = &graph.Position{Line: 1}
	v, _, err = discoveryView(context.Background(), "run-revision", p, nil, "/work", "utf-16", q)
	if err != nil || v.Matches != 1 {
		t.Fatalf("P1 location: %+v %v", v, err)
	}
	q.Name = "absent"
	v, _, err = discoveryView(context.Background(), "run-revision", p, nil, "/work", "utf-16", q)
	if err != nil || v.Matches != 0 || v.Candidates == nil {
		t.Fatalf("P1 no matches: %+v %v", v, err)
	}
}

func TestRelationshipRowsAndObservations(t *testing.T) {
	p, raw := relationshipFixture()
	q := RelationsRequest{NodeIDs: []string{"a"}, Direction: "both", Kind: "graph", Page: PageRequest{Size: 20}}
	v, _, err := relationsView(context.Background(), "revision", p, nil, raw, "utf-16", q)
	if err != nil || len(v.Rows) != 3 {
		t.Fatalf("P2 relation multiset: %+v %v", v, err)
	}
	for _, r := range v.Rows {
		if r.Graph == nil || r.Graph.Caller.Name != "Same" || r.Graph.Callee.URI == "" || r.Graph.RelationID == "" {
			t.Fatal("P2 not self contained", r)
		}
		if want := map[string]int{"r1": 0, "r2": 1, "self": 2}[r.Graph.RelationID]; r.Graph.OccurrenceOrdinal != want {
			t.Fatal("P2 retained occurrence ordinal", r.Graph)
		}
	}
	if v.Rows[0].Graph.RelationID == v.Rows[1].Graph.RelationID {
		t.Fatal("P2 distinct relation identity lost")
	}
	q.Direction = "outgoing"
	v, _, err = relationsView(context.Background(), "revision", p, nil, raw, "utf-16", q)
	if err != nil || len(v.Rows) != 1 || v.Rows[0].Graph.RelationID != "self" {
		t.Fatal("P2 outgoing self loop", v, err)
	}
	q.Direction = "incoming"
	q.Kind = "observations"
	v, _, err = relationsView(context.Background(), "revision", p, nil, raw, "utf-16", q)
	if err != nil || len(v.Rows) != 1 {
		t.Fatalf("P3 provider observations: %+v %v", v, err)
	}
	for i, r := range v.Rows {
		o := r.Observation
		if r.Graph != nil || o == nil || o.EntryOrdinal != 0 || o.ExecutionID != "exec" || o.Endpoint.NodeID != "" || o.Endpoint.URI != "file:///outside.go" || o.Endpoint.SourceBinding != "UNKNOWN" || len(o.Sites) != 2 || o.Sites[1].Ordinal != 1 || !json.Valid(o.RawEntry) {
			t.Fatalf("P3 exact unbound observation %d: %+v", i, o)
		}
	}
	s := v.Summary.Directions[0]
	if s.OperationUses != 2 || s.UniqueExecutions != 1 || s.ObservationEntries != 1 || s.State != "PARTIAL" || s.ObservedNonemptyUses != 2 {
		t.Fatalf("P4 denominators/partial %+v", s)
	}
	q.Direction = "outgoing"
	v, _, err = relationsView(context.Background(), "revision", p, nil, raw, "utf-16", q)
	if err != nil || v.Summary.Directions[0].State != "SUCCESSFUL_EMPTY" || len(v.Rows) != 0 {
		t.Fatal("P4 successful empty", v, err)
	}
	p.Operations[2].Result.Outcome = "FAILED"
	p.Operations[2].Result.Value = ac.OperationValue{}
	v, _, err = relationsView(context.Background(), "revision", p, nil, raw, "utf-16", q)
	if err != nil || v.Summary.Directions[0].State != "UNAVAILABLE" {
		t.Fatal("P4 unavailable", v, err)
	}
	p.Operations = p.Operations[:2]
	v, _, err = relationsView(context.Background(), "revision", p, nil, raw, "utf-16", q)
	if err != nil || v.Summary.Directions[0].State != "UNKNOWN" {
		t.Fatal("P4 unknown", v, err)
	}
}

func TestRelationshipObservationEntryOrdinals(t *testing.T) {
	p, raw := relationshipFixture()
	entries := p.Operations[0].Result.Value.Incoming
	duplicate := (*entries)[0]
	zeroSites := duplicate
	zeroSites.FromRanges = []lsp.Range{}
	*entries = append(*entries, duplicate, zeroSites)
	raw["exec"], _ = json.Marshal(*entries)
	v, page, err := relationsView(context.Background(), "revision", p, nil, raw, "utf-16", RelationsRequest{NodeIDs: []string{"a"}, Direction: "incoming", Kind: "observations", Page: PageRequest{Size: 20}})
	if err != nil || page.Total != 3 || len(v.Rows) != 3 {
		t.Fatal("P3 repeated entries lost", v, err)
	}
	for i, row := range v.Rows {
		o := row.Observation
		if o.EntryOrdinal != i || len(o.Consumers) != 2 || o.Consumers[0].OperationOrdinal != 0 || o.Consumers[1].OperationOrdinal != 1 {
			t.Fatal("P3 entry/use ordinal", o)
		}
		wantSites := 2
		if i%3 == 2 {
			wantSites = 0
		}
		if o.Sites == nil || len(o.Sites) != wantSites {
			t.Fatal("P3 zero-site entry or duplicate sites lost", o)
		}
	}
}

func TestRelationshipPagingAndClosedSelection(t *testing.T) {
	p, raw := relationshipFixture()
	q := RelationsRequest{NodeIDs: []string{"b", "a", "a"}, Direction: "both", Kind: "graph", Page: PageRequest{Size: 1}}
	var ids []string
	first := ""
	for {
		v, page, err := relationsView(context.Background(), "revision", p, nil, raw, "utf-16", q)
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range v.Rows {
			ids = append(ids, r.Graph.RelationID)
		}
		if first == "" {
			first = page.Next
		}
		if page.Next == "" {
			break
		}
		q.Page.After = page.Next
		q.NodeIDs = []string{"a", "b"}
	}
	if !reflect.DeepEqual(ids, []string{"r1", "r2", "self"}) {
		t.Fatal("P5 enumeration", ids)
	}
	for _, change := range []func(*RelationsRequest){func(q *RelationsRequest) { q.NodeIDs = []string{"a"} }, func(q *RelationsRequest) { q.Direction = "incoming" }, func(q *RelationsRequest) { q.Kind = "observations" }} {
		bad := q
		bad.Page.After = first
		change(&bad)
		if _, _, err := relationsView(context.Background(), "revision", p, nil, raw, "utf-16", bad); !errors.Is(err, ErrStale) {
			t.Fatal("P5 cross selection cursor", err)
		}
	}
	q.Page.After = first
	if _, _, err := relationsView(context.Background(), "changed-revision", p, nil, raw, "utf-16", q); !errors.Is(err, ErrStale) {
		t.Fatal("P5 stale", err)
	}
	for _, bad := range []RelationsRequest{{}, {NodeIDs: []string{"absent"}, Direction: "both", Kind: "graph"}, {NodeIDs: []string{"a"}, Direction: "invalid", Kind: "graph"}, {NodeIDs: []string{"a"}, Direction: "both", Kind: "sql"}} {
		if _, _, err := relationsView(context.Background(), "revision", p, nil, raw, "utf-16", bad); !errors.Is(err, ErrInvalid) {
			t.Fatal("P5 invalid accepted", bad, err)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, _, err := relationsView(ctx, "revision", p, nil, raw, "utf-16", q); !errors.Is(err, context.Canceled) {
		t.Fatal("P6 cancellation", err)
	}
}
