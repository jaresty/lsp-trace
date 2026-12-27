package inventory

import (
	"bytes"
	"context"
	"encoding/json"
	ac "lsp-trace/internal/acquisition"
	"lsp-trace/internal/graph"
	"lsp-trace/internal/publication"
	sg "lsp-trace/internal/structuralgrouping"
	"reflect"
	"testing"
)

// Controlled policy output, not provider capture or semantic acceptance.
func preparationFixture() (sg.MixedGroupingInput, ac.MixedExecutionResult) {
	in := sg.MixedGroupingInput{Version: sg.InputVersion, EndpointPolicy: sg.MixedEndpointPolicy, WeightPolicy: sg.MixedWeightPolicyV2, Completeness: "UNKNOWN", Absence: "PROHIBITED", SourceCeiling: "ANALYZED_VERSION_UNVERIFIED"}
	ex := ac.MixedExecutionResult{}
	for _, id := range []string{"a", "b", "c", "d", "e-context", "isolate", "no-target"} {
		n := graph.NewNode(graph.Item{Name: id, URI: "file:///retained/" + id + ".go", Kind: 12, Range: graph.Range{End: graph.Position{Line: 1}}})
		in.Nodes = append(in.Nodes, sg.MixedGroupingNode{ID: id, Node: n, Witnesses: []sg.MixedEndpointWitness{{ExecutionID: "prepare-" + id, Role: "RETURNED"}}})
		ex.Graph.Nodes = append(ex.Graph.Nodes, n)
		if id != "no-target" && id != "e-context" {
			ex.Targets = append(ex.Targets, ac.TargetResult{Requested: ac.Target{ID: "target-" + id}, Resolution: ac.Resolution{Status: ac.Resolved, Identity: &n, RequestIDs: []string{"prepare-" + id}}})
		}
	}
	ex.Targets = append(ex.Targets, ac.TargetResult{Requested: ac.Target{ID: "unresolved"}, Resolution: ac.Resolution{Status: ac.Missing}})
	for i, edge := range [][2]string{{"a", "b"}, {"b", "a"}, {"c", "d"}, {"d", "c"}, {"b", "c"}, {"d", "e-context"}, {"c", "e-context"}} {
		in.Dispositions = append(in.Dispositions, sg.MixedGroupingDisposition{Key: sg.MixedOccurrenceKey{ExecutionID: "calls", EntryOrdinal: i}, From: edge[0], To: edge[1], Disposition: "INCLUDED_UNIT", WeightNumerator: 1, WeightDenominator: 1})
	}
	in.Occurrences.Facets = []sg.MixedFacet{{ExecutionID: "unsupported", State: "UNAVAILABLE"}}
	in.SourceExclusions = []sg.SourceExclusion{{ExecutionID: "outside", URI: "file:///external/not-supplied.go", Reason: "SUPPLY_BINDING_UNAVAILABLE"}}
	return in, ex
}
func TestPreparationCanonicalPartition(t *testing.T) {
	in, ex := preparationFixture()
	raw := []byte(`{"controlled":"retained identity"}`)
	got, err := preparePartition(context.Background(), in, ex, raw)
	if err != nil {
		t.Fatal(err)
	}
	canonical, err := sg.Compute(context.Background(), in, "PROVIDER_NATIVE_REFERENCES", raw, sg.Parameters{Seed: 1, Resolution: 1})
	if err != nil {
		t.Fatal(err)
	}
	if string(got.Structure) != string(canonical.Bytes()) {
		t.Fatal("preparation differs from canonical partition")
	}
	var d sg.Document
	_ = json.Unmarshal(got.Structure, &d)
	seen := map[string]bool{}
	for i, g := range got.Communities {
		if !reflect.DeepEqual(g.Members, d.Math.Partition.Communities[i].Members) {
			t.Fatal("partition rewritten")
		}
		for _, id := range g.Members {
			if seen[id] {
				t.Fatal("duplicate member")
			}
			seen[id] = true
			if id == "e-context" {
				for _, target := range g.Targets {
					if target == "target-e-context" {
						t.Fatal("nonroot promoted")
					}
				}
			}
			if id == "isolate" && (len(g.Members) != 1 || !reflect.DeepEqual(g.Targets, []string{"target-isolate"})) {
				t.Fatal("isolate lost")
			}
			if id == "no-target" && (len(g.Members) != 1 || len(g.Targets) != 0) {
				t.Fatal("no-target lost")
			}
		}
	}
	if len(seen) != len(in.Nodes) || len(got.Roots) != len(ex.Targets) {
		t.Fatal("coverage denominator changed")
	}
}
func TestPreparationPersistedPartition(t *testing.T) {
	in, ex := preparationFixture()
	p, err := preparePartition(context.Background(), in, ex, []byte("controlled"))
	if err != nil {
		t.Fatal(err)
	}
	var d sg.Document
	_ = json.Unmarshal(p.Structure, &d)
	broken := clone(p.Roots)
	broken[0].Endpoint = "unknown"
	if _, err = preparedCommunities(d, broken); err == nil {
		t.Fatal("persisted membership corruption accepted")
	}
	// Current persistence is compact snapshot plus typed detail in the existing store.
	root, err := publication.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	deps := ReferenceDependencies{Artifacts: root}
	if err = retainPartition(context.Background(), &p, deps); err != nil {
		t.Fatal(err)
	}
	s := persistedSnapshot(snapshot{Version: 5, Partition: &p})
	raw, _ := json.Marshal(s)
	var round snapshot
	if json.Unmarshal(raw, &round) != nil || !reflect.DeepEqual(round, s) || len(round.Partition.Structure) != 0 || round.Partition.Detail == nil {
		t.Fatal("compact snapshot partition not preserved")
	}
	restored, err := resolvePartition(context.Background(), round.Partition, deps)
	if err != nil || !bytes.Equal(restored, p.Structure) {
		t.Fatal("typed detail reconstruction", err)
	}
}
func TestPreparationExactRootJoin(t *testing.T) {
	in, ex := preparationFixture()
	in.Nodes[0].Witnesses[0].ExecutionID = "different"
	p, err := preparePartition(context.Background(), in, ex, []byte("controlled"))
	if err != nil {
		t.Fatal(err)
	}
	if p.Roots[0].Disposition != "ENDPOINT_EXCLUDED" {
		t.Fatal("native identity substituted for witness")
	}
	in, ex = preparationFixture()
	n := clone(in.Nodes[0])
	n.ID = "z-other-revision"
	in.Nodes = append(in.Nodes, n)
	p, err = preparePartition(context.Background(), in, ex, []byte("controlled"))
	if err != nil {
		t.Fatal(err)
	}
	if p.Roots[0].Disposition != "AMBIGUOUS_ENDPOINT" {
		t.Fatal("ambiguous source revision selected")
	}
	in, ex = preparationFixture()
	in.Dispositions = nil
	p, err = preparePartition(context.Background(), in, ex, []byte("controlled"))
	if err != nil || len(p.Communities) != len(in.Nodes) {
		t.Fatal("empty-edge singleton coverage lost", err)
	}
}
func TestPreparationOwnerRefusal(t *testing.T) {
	if _, err := prepareReference(context.Background(), nil); err == nil {
		t.Fatal("missing acquisition admitted")
	}
	s := snapshot{Version: 3, Batch: Batch{Reference: &SourceReference{Tasks: []ReferenceTask{{Ref: "old-root"}}}}}
	if len(initial(s)) != 0 {
		t.Fatal("failed preparation fell back to per-root task")
	}
}
func TestPreparationRejectsWithoutFallback(t *testing.T) {
	in, ex := preparationFixture()
	in.WeightPolicy = "invented"
	if p, err := preparePartition(context.Background(), in, ex, []byte("controlled")); err == nil || p.Version != "" {
		t.Fatal("invalid input produced fallback")
	}
	in, ex = preparationFixture()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if p, err := preparePartition(ctx, in, ex, []byte("controlled")); err == nil || p.Version != "" {
		t.Fatal("canceled preparation succeeded")
	}
}
