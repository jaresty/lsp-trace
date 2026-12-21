package censusacquisition

import (
	"context"
	"encoding/json"
	ac "lsp-trace/internal/acquisition"
	"lsp-trace/internal/graph"
	"lsp-trace/internal/lsp"
	wa "lsp-trace/internal/workspaceacquisition"
	"os"
	"reflect"
	"testing"
)

// The checked-in native fixture is opened through the strict native wrapper;
// its ordinary facts are then projected through the source-facing pure entry.
// No native frame, seal, or custody claim is fabricated for this comparison.
func TestNativeAndPureGroupingProjectionAgreement(t *testing.T) {
	raw, err := os.ReadFile("../../cmd/lsp-trace/testdata/inventory-grouped-native.json")
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	seal, err := OpenMixedSeal(ctx, raw, rawDigest(raw))
	if err != nil {
		t.Fatal(err)
	}
	native, err := ProjectMixedGroupingInputForVersion(ctx, seal, MixedGroupingInputVersionV2)
	if err != nil {
		t.Fatal(err)
	}
	c, err := decodeMixed(raw)
	if err != nil {
		t.Fatal(err)
	}
	facts, err := nativeGroupingFacts(c)
	if err != nil {
		t.Fatal(err)
	}
	pure, err := ProjectGroupingFactsV2(ctx, facts)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(native.Nodes, pure.Nodes) || !reflect.DeepEqual(native.Dispositions, pure.Dispositions) || native.Occurrences.Mass != pure.Occurrences.Mass || !reflect.DeepEqual(native.Occurrences.Occurrences, pure.Occurrences.Occurrences) {
		t.Fatal("native/source-facing pure projection disagreement")
	}
	a, err := PartitionGroupingInput(ctx, native)
	if err != nil {
		t.Fatal(err)
	}
	b, err := PartitionGroupingInput(ctx, pure)
	if err != nil || !reflect.DeepEqual(a, b) {
		t.Fatal("native/pure exact weight or Leiden mismatch", err)
	}
	t.Logf("native/pure nodes=%d dispositions=%d mass=%+v pairs=%+v", len(native.Nodes), len(native.Dispositions), native.Occurrences.Mass, a.Pairs)
}

func policyFixture(t *testing.T) GroupingFacts {
	t.Helper()
	raw := func(v any) []byte {
		b, e := json.Marshal(v)
		if e != nil {
			t.Fatal(e)
		}
		return b
	}
	ns := wa.Namespace{SessionID: "controlled", Generation: 1, PositionEncoding: "utf-16", CollectionEpoch: "run"}
	item := func(name, uri string) lsp.CallHierarchyItem {
		return lsp.CallHierarchyItem{Name: name, URI: uri, Kind: 12, Range: lsp.Range{End: lsp.Position{Character: 9}}, SelectionRange: lsp.Range{End: lsp.Position{Character: 1}}}
	}
	a, b, c := item("A", "file:///a.go"), item("B", "file:///b.go"), item("External", "file:///external.go")
	na, nb := mixedNativeNode(a), mixedNativeNode(b)
	f := GroupingFacts{Namespace: ns, Sources: map[string]wa.SourceIdentity{}}
	for _, i := range []lsp.CallHierarchyItem{a, b} {
		f.Sources[i.URI] = wa.SourceIdentity{URI: i.URI, LanguageID: "go", Version: 1, ContentSHA256: "sha256:controlled-" + i.Name}
	}
	add := func(id, method, uri string, p, result any) {
		f.Executions = append(f.Executions, GroupingExecution{ID: id, Query: wa.QueryIdentity{Namespace: ns, Source: f.Sources[uri], Method: method, Params: raw(p)}, Outcome: "SUCCESS", Payload: &GroupingPayload{raw(p), raw(result)}, Order: int64(len(f.Executions))})
	}
	position := func(i lsp.CallHierarchyItem) lsp.TextDocumentPositionParams {
		return lsp.TextDocumentPositionParams{TextDocument: lsp.TextDocumentIdentifier{URI: i.URI}, Position: i.SelectionRange.Start}
	}
	add("sa", "source/prepareDocument", a.URI, map[string]string{"uri": a.URI}, nil)
	add("sb", "source/prepareDocument", b.URI, map[string]string{"uri": b.URI}, nil)
	add("pa", "textDocument/prepareCallHierarchy", a.URI, position(a), []lsp.CallHierarchyItem{a})
	add("pb", "textDocument/prepareCallHierarchy", b.URI, position(b), []lsp.CallHierarchyItem{b})
	add("out", "callHierarchy/outgoingCalls", a.URI, map[string]any{"item": a}, []lsp.CallHierarchyOutgoingCall{{To: b, FromRanges: []lsp.Range{a.SelectionRange, a.SelectionRange, a.SelectionRange}}, {To: c, FromRanges: []lsp.Range{a.SelectionRange}}})
	add("in", "callHierarchy/incomingCalls", b.URI, map[string]any{"item": b}, []lsp.CallHierarchyIncomingCall{{From: a, FromRanges: []lsp.Range{a.SelectionRange, a.SelectionRange}}})
	add("d", "textDocument/definition", a.URI, position(a), []lsp.Location{{URI: b.URI, Range: &b.SelectionRange}})
	add("r", "textDocument/references", b.URI, position(b), []lsp.Location{{URI: a.URI, Range: &a.SelectionRange}})
	add("self", "textDocument/definition", a.URI, position(a), []lsp.Location{{URI: a.URI, Range: &a.SelectionRange}})
	for _, u := range []struct{ id, node, source string }{{"d", na.ID, "sa"}, {"r", nb.ID, "sb"}, {"self", na.ID, "sa"}} {
		f.Uses = append(f.Uses, GroupingUse{u.id, u.node, []ac.OperationDependency{{ExecutionID: u.source, Method: "source/prepareDocument", Ordinal: -1}}})
	}
	f.Results = []GroupingProjection{{Graph: graph.Result{Nodes: []graph.Node{na, nb}}, Definitions: []graph.DefinitionOccurrence{{RequestID: "d", Ordinal: 0, SourceNodeID: na.ID, TargetNodeID: nb.ID, BindingRequests: []string{"pb"}}, {RequestID: "self", Ordinal: 0, SourceNodeID: na.ID, TargetNodeID: na.ID, BindingRequests: []string{"pa"}}}, References: []ac.ReferenceOccurrence{{RequestID: "r", Ordinal: 0, BoundSourceNodeID: na.ID, TargetNodeID: nb.ID, BindingRequests: []string{"pa"}}}}}
	return f
}
func TestGroupingPolicyRawSitesAndExactBindings(t *testing.T) {
	ctx := context.Background()
	f := policyFixture(t)
	in, err := ProjectGroupingFactsV2(ctx, f)
	if err != nil {
		t.Fatal(err)
	}
	if len(in.Nodes) != 2 {
		t.Fatalf("nodes=%d", len(in.Nodes))
	}
	for _, n := range in.Nodes {
		if len(n.Witnesses) != 3 {
			t.Fatalf("endpoint witnesses=%+v", n)
		}
	}
	included, identity, unresolved := 0, 0, 0
	for _, d := range in.Dispositions {
		switch d.Disposition {
		case "INCLUDED_UNIT":
			included++
		case MixedIdentityOnlyDisposition:
			identity++
		case "ENDPOINT_UNRESOLVED":
			unresolved++
		}
	}
	if included != 7 || identity != 1 || unresolved != 1 {
		t.Fatalf("included=%d identity=%d unresolved=%d", included, identity, unresolved)
	}
	if in.Occurrences.Mass != (MixedMass{CallEntries: 3, CallSites: 6, Definitions: 2, References: 1}) {
		t.Fatalf("mass=%+v", in.Occurrences.Mass)
	}
	math, err := PartitionGroupingInput(ctx, in)
	if err != nil {
		t.Fatal(err)
	}
	if len(math.Pairs) != 1 || math.Pairs[0].Numerator != "7" || math.Pairs[0].Denominator != "1" {
		t.Fatalf("pairs=%+v", math.Pairs)
	}
	// Reused scheduler uses cannot multiply native occurrence weight.
	f.Uses = append(f.Uses, f.Uses...)
	again, err := ProjectGroupingFactsV2(ctx, f)
	if err != nil || !reflect.DeepEqual(in, again) {
		t.Fatal("use multiplicity changed projection", err)
	}
	f.Namespace.CollectionEpoch = "different"
	changed, err := ProjectGroupingFactsV2(ctx, f)
	if err != nil {
		t.Fatal(err)
	}
	ids := map[string]bool{}
	for _, n := range in.Nodes {
		ids[n.ID] = true
	}
	for _, n := range changed.Nodes {
		if ids[n.ID] {
			t.Fatal("namespace omitted from endpoint")
		}
	}
	delete(f.Sources, "file:///b.go")
	missing, err := ProjectGroupingFactsV2(ctx, f)
	if err != nil {
		t.Fatal(err)
	}
	if len(missing.Nodes) != 1 {
		t.Fatalf("source-less endpoint admitted: %d", len(missing.Nodes))
	}
	for _, d := range missing.Dispositions {
		if d.WeightNumerator != 0 {
			t.Fatal("missing source contributes weight")
		}
	}
}
