package refactoring

import (
	"context"
	"encoding/json"
	ac "lsp-trace/internal/acquisition"
	"lsp-trace/internal/acquisition/provider"
	"lsp-trace/internal/graph"
	"lsp-trace/internal/lsp"
	"lsp-trace/internal/sourceobject"
	sg "lsp-trace/internal/structuralgrouping"
	wa "lsp-trace/internal/workspaceacquisition"
	"reflect"
	"testing"
)

func observationFixture(direction, state string, duplicateEntry bool) (sg.MixedGroupingInput, ac.MixedExecutionResult, []provider.ReferenceObservationView, provider.RetainedRecord) {
	item := func(name string) lsp.CallHierarchyItem {
		return lsp.CallHierarchyItem{Name: name, Kind: 12, URI: "file:///" + name + ".go", Range: lsp.Range{End: lsp.Position{Line: 1}}}
	}
	q, n := item("query"), item("neighbor")
	method := "callHierarchy/" + direction + "Calls"
	input := sg.MixedGroupingInput{}
	retained := provider.RetainedRecord{}
	for _, v := range []struct {
		id      string
		item    lsp.CallHierarchyItem
		role    string
		ordinal int
	}{{"query", q, "QUERY", -1}, {"neighbor", n, "RETURNED", 0}} {
		node := sg.NativeNode(v.item)
		id := sourceobject.Identity{Digest: "sha256:fixture", ByteLength: 1}
		input.Nodes = append(input.Nodes, sg.MixedGroupingNode{ID: v.id, Node: node, Source: wa.SourceIdentity{URI: node.URI, ContentSHA256: id.Digest}, Witnesses: []sg.MixedEndpointWitness{{ExecutionID: "call", Role: v.role, Ordinal: v.ordinal}}})
		retained.Sources = append(retained.Sources, provider.RetainedSource{URI: node.URI, Object: id})
	}
	params, _ := json.Marshal(struct {
		Item lsp.CallHierarchyItem `json:"item"`
	}{q})
	entry := map[string]any{"to": n, "fromRanges": []any{}}
	if direction == "incoming" {
		delete(entry, "to")
		entry["from"] = n
	}
	entries := []any{entry}
	if state == "OBSERVED_EMPTY" {
		entries = []any{}
	}
	if duplicateEntry {
		entries = append(entries, entry)
		input.Nodes[1].Witnesses = append(input.Nodes[1].Witnesses, sg.MixedEndpointWitness{ExecutionID: "call", Role: "RETURNED", Ordinal: 1})
	}
	raw, _ := json.Marshal(entries)
	event := ac.OperationEvent{Scheduled: ac.ScheduledOperation{Method: method, NodeID: sg.NativeNode(q).ID}, Result: ac.OperationResult{Binding: ac.OperationBinding{ExecutionID: "call", UseID: "use", Disposition: ac.OperationIssued}, Outcome: "SUCCESS", CaptureComplete: true}}
	o := provider.ReferenceObservationView{ID: "call", Method: method, Params: params, Result: raw}
	switch state {
	case "PARTIAL":
		event.Result.CaptureComplete = false
	case "FAILED":
		event.Result.Outcome = "ERROR"
		o.Error = "fixture"
		o.Result = nil
	case "UNAVAILABLE":
		o.Result = []byte("null")
	}
	resultID := sourceobject.Identity{Digest: "sha256:result", ByteLength: uint64(len(o.Result))}
	retained.Observations = []provider.RetainedObservation{{ID: "call", Result: &resultID}}
	return input, ac.MixedExecutionResult{Operations: []ac.OperationEvent{event}}, []provider.ReferenceObservationView{o}, retained
}
func TestObservationStatesAndDirection(t *testing.T) {
	for _, state := range []string{"OBSERVED_EMPTY", "OBSERVED_NONEMPTY", "PARTIAL", "FAILED", "UNAVAILABLE"} {
		t.Run(state, func(t *testing.T) {
			in, ex, obs, retained := observationFixture("outgoing", state, false)
			cs, _, err := observe(context.Background(), "outgoing", in, ex, obs, retained)
			if err != nil {
				t.Fatal(err)
			}
			if cs[1].Symbol.ID != "query" || cs[1].State != state {
				t.Fatalf("state lost: %+v", cs)
			}
			incoming, _, err := observe(context.Background(), "incoming", in, ex, obs, retained)
			if err != nil {
				t.Fatal(err)
			}
			if incoming[1].State != "ABSENT" || len(incoming[1].Neighbors) != 0 {
				t.Fatal("incoming invented by reversal")
			}
		})
	}
}
func TestDuplicateEntriesAndContradictoryObservations(t *testing.T) {
	in, ex, obs, retained := observationFixture("incoming", "OBSERVED_NONEMPTY", true)
	cs, _, err := observe(context.Background(), "incoming", in, ex, obs, retained)
	if err != nil {
		t.Fatal(err)
	}
	if len(cs[1].Neighbors) != 1 || !reflect.DeepEqual(cs[1].Evidence[0].EntryOrdinals, []int{0, 1}) {
		t.Fatal("duplicate entry inflated set or lost evidence")
	}
	if _, _, err = observe(context.Background(), "incoming", in, ex, append(obs, obs[0]), retained); err == nil {
		t.Fatal("duplicate observation admitted")
	}
	second := obs[0]
	second.ID = "empty"
	second.Result = []byte("[]")
	obs = append(obs, second)
	op := ex.Operations[0]
	op.Result.Binding.ExecutionID = "empty"
	ex.Operations = append(ex.Operations, op)
	in.Nodes[0].Witnesses = append(in.Nodes[0].Witnesses, sg.MixedEndpointWitness{ExecutionID: "empty", Role: "QUERY", Ordinal: -1})
	b := retained.Observations[0]
	b.ID = "empty"
	retained.Observations = append(retained.Observations, b)
	cs, _, err = observe(context.Background(), "incoming", in, ex, obs, retained)
	if err != nil {
		t.Fatal(err)
	}
	if cs[1].State != "CONTRADICTORY" {
		t.Fatal("contradictory complete sets silently merged", cs[1].State)
	}
}
func TestMissingReturnedSourceIsPartial(t *testing.T) {
	in, ex, obs, retained := observationFixture("outgoing", "OBSERVED_NONEMPTY", false)
	in.Nodes[1].Witnesses = nil
	cs, _, err := observe(context.Background(), "outgoing", in, ex, obs, retained)
	if err != nil {
		t.Fatal(err)
	}
	if cs[1].State != "PARTIAL" {
		t.Fatal("unbound returned endpoint treated as complete empty")
	}
	// Graph edges are not an observation source, even when they would fill the gap.
	ex.Graph.Edges = []graph.Edge{{CallerNodeID: in.Nodes[0].Node.ID, CalleeNodeID: in.Nodes[1].Node.ID}}
	cs, _, err = observe(context.Background(), "outgoing", in, ex, nil, retained)
	if err != nil {
		t.Fatal(err)
	}
	if len(cs[1].Neighbors) != 0 {
		t.Fatal("graph edge substituted for observation")
	}
}
