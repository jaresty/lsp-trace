package presentation

import (
	"fmt"
	"lsp-trace/internal/acquisition"
	"lsp-trace/internal/graph"
	"strings"
	"testing"
)

func TestGroupedExternalSameLabelRetainsDistinctIdentities(t *testing.T) {
	root := makeNode("Root", "file:///w/root.go", 0, 0)
	item := makeNode("Shared", "file:///external/shared.go", 0, 0).Item
	item.Range.End = graph.Position{Line: 3, Character: 1}
	first := graph.NewNode(item)
	item.Range.End.Line = 4
	second := graph.NewNode(item)
	if first.ID == second.ID || first.Name != second.Name || first.URI != second.URI || first.SelectionRange.Start != second.SelectionRange.Start {
		t.Fatal("fixture must have distinct identities with identical displayed labels")
	}
	for _, node := range []graph.Node{first, second} {
		if err := graph.ValidateItem(node.Item); err != nil {
			t.Fatal(err)
		}
	}
	edges := []graph.Edge{
		{CallerNodeID: first.ID, CalleeNodeID: root.ID, CallSites: []graph.Range{{Start: graph.Position{Line: 1}, End: graph.Position{Line: 1, Character: 1}}}},
		{CallerNodeID: second.ID, CalleeNodeID: root.ID, CallSites: []graph.Range{{Start: graph.Position{Line: 2}, End: graph.Position{Line: 2, Character: 1}}}},
	}
	raw := makeV5TraceFixture(t, true, false, []graph.Node{root, first, second}, edges, []string{root.ID})
	got, err := RenderTraceV5(raw, TraceV5Options{})
	if err != nil {
		t.Fatal(err)
	}
	// Multiplicity is preserved, not unambiguous identity display: the two
	// declaration labels intentionally remain identical in the current tree.
	label := "      member: Shared@file:///external/shared.go:1:1\n"
	if strings.Count(got, label) != 2 || strings.Count(got, "        call-site:") != 2 {
		t.Fatalf("distinct same-label member rows lost or duplicated:\n%s", got)
	}
	for _, site := range []string{"2:1-2:2", "3:1-3:2"} {
		pair := label + "        call-site: file:///external/shared.go:" + site + "\n"
		if strings.Count(got, pair) != 1 {
			t.Fatalf("member/call-site pair missing or duplicated: %q\n%s", pair, got)
		}
	}
	for _, want := range []string{"collapsed peer nodes: 2", "collapsed direct relations: 2", "external/outside-workspace peer nodes: 2"} {
		if !strings.Contains(got, want) {
			t.Fatalf("missing %q:\n%s", want, got)
		}
	}
}

func TestGroupedMembersRetainEveryRowAndCallSite(t *testing.T) {
	const count = 12 // Small functional fixture, not a resource/exhaustion test.
	for _, group := range []struct{ name, uriPattern, displayPattern, summary string }{
		{"external", "file:///external/member%02d.go", "file:///external/member%02d.go", "external/outside-workspace peer nodes: 12"},
		{"test", "file:///w/member%02d_test.go", "member%02d_test.go", "test peer nodes: 12"},
	} {
		t.Run(group.name, func(t *testing.T) {
			root := makeNode("Root", "file:///w/root.go", 0, 0)
			nodes := []graph.Node{root}
			var edges []graph.Edge
			// Reverse input order also exercises deterministic member ordering.
			for i := count - 1; i >= 0; i-- {
				node := makeNode(fmt.Sprintf("Member%02d", i), fmt.Sprintf(group.uriPattern, i), 0, 0)
				nodes = append(nodes, node)
				edges = append(edges, graph.Edge{CallerNodeID: node.ID, CalleeNodeID: root.ID, CallSites: []graph.Range{{End: graph.Position{Character: 1}}}})
			}
			raw := makeV5TraceFixture(t, true, false, nodes, edges, []string{root.ID})
			got, err := RenderTraceV5(raw, TraceV5Options{})
			if err != nil {
				t.Fatal(err)
			}
			if strings.Count(got, "      member:") != count || strings.Count(got, "        call-site:") != count || !strings.Contains(got, group.summary) {
				t.Fatalf("group rows/call-sites truncated or duplicated:\n%s", got)
			}
			last := -1
			for i := 0; i < count; i++ {
				location := fmt.Sprintf(group.displayPattern, i)
				pair := fmt.Sprintf("      member: Member%02d@%s:1:1\n        call-site: %s:1:1-1:2\n", i, location, location)
				at := strings.Index(got, pair)
				if strings.Count(got, pair) != 1 || at <= last {
					t.Fatalf("member %d missing/duplicated/out of order:\n%s", i, got)
				}
				last = at
			}
		})
	}
}

// These are presentation-only coordinate fixtures, not invented native admission.
func TestReferenceBlockersKeepDistinctOccurrenceCoordinates(t *testing.T) {
	node := makeNode("Root", "file:///w/root.go", 2, 3)
	refs := []NativeReference{
		{RequestID: "request-7", Ordinal: 0, TargetNodeID: node.ID, SourceURI: "file:///w/a.go", BindingResolution: acquisition.Missing, BindingRequests: []string{"request-8", "request-9"}, GapClass: "REFERENCES_UNAVAILABLE"},
		{RequestID: "request-7", Ordinal: 1, TargetNodeID: node.ID, SourceURI: "file:///w/b.go", BindingResolution: acquisition.ResolutionFailed, BindingRequests: []string{"request-10"}, GapClass: "REFERENCES_UNAVAILABLE"},
	}
	report := &acquisition.RequestCompletion{Policy: acquisition.RequestScopeV1, Status: acquisition.CompletionPartial, Blockers: []acquisition.CompletionBlocker{
		{Code: "REFERENCES_UNAVAILABLE", RequestID: "request-7", Method: "textDocument/references"},
		{Code: "REFERENCES_UNAVAILABLE", RequestID: "request-7", Method: "textDocument/references"},
	}}
	g := graph.Result{Nodes: []graph.Node{node}, Targets: []string{node.ID}}
	g.Invocation.WorkspaceURI = "file:///w"
	got, err := renderTraceGraph(g, g.Targets, graph.Unknown, graph.Unknown, "fixture", TraceV5Options{requestCompletion: report, references: refs, referenceTargets: map[string]string{"request-7": "root-target"}})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"request=request-7 method=textDocument/references ordinal=0 target=root-target", "request=request-7 method=textDocument/references ordinal=1 target=root-target", "Root@root.go:3:4", "location=a.go:1:1-1:1 binding_resolution=MISSING binding_requests=request-8,request-9", "location=b.go:1:1-1:1 binding_resolution=FAILED binding_requests=request-10", "status: PARTIAL within requested scope"} {
		if !strings.Contains(got, want) {
			t.Fatalf("missing %q: %s", want, got)
		}
	}
	if strings.Count(got, "request_blocker=REFERENCES_UNAVAILABLE") != 2 {
		t.Fatal("blocker entries lost")
	}
}

func TestReferenceLocationEmptyAndUnavailableRemainDistinct(t *testing.T) {
	for _, status := range []string{"OBSERVED_EMPTY", "UNAVAILABLE (retained status: UNSUPPORTED)", "NOT_OBSERVED", "NOT_REQUESTED"} {
		var out strings.Builder
		formatReferenceSummary(&out, "node", status, TraceV5Options{}, nil, "")
		got := out.String()
		if !strings.Contains(got, "reference locations: "+status+"; retained occurrences=0") {
			t.Fatal(got)
		}
		if status == "OBSERVED_EMPTY" {
			if !strings.Contains(got, "no observed locations to bind") {
				t.Fatal(got)
			}
		} else if !strings.Contains(got, "not an observed-empty claim") || strings.Contains(got, "no observed locations to bind") {
			t.Fatal(got)
		}
	}
}
