package provider

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"lsp-trace/internal/acquisition"
	"lsp-trace/internal/lsp"
	grouping "lsp-trace/internal/structuralgrouping"
)

// Repeated identical call locations deliberately collapse in Graph.Edges but
// remain separate native occurrences and grouping units.
func TestCurrentCensusPolicyQueriesFacetsAndWeights(t *testing.T) {
	client, scope := fixture(t, &peer{sourceText: "package p\nfunc A() { B(); B() }\nfunc B() {}\n"})
	got, err := Acquire(context.Background(), client, scope)
	if err != nil {
		t.Fatal(err)
	}
	if got.Execution.Request.RootTraversalPolicy != acquisition.CensusFrontiersV1 || got.Execution.Request.CompletionPolicy != acquisition.CensusEvidenceV1 {
		t.Fatal("census intent not explicit")
	}
	names := map[lsp.Position]string{}
	for _, target := range got.Discovery.Targets {
		names[lsp.Position(target.SelectionRange.Start)] = target.Name
	}
	var queries []string
	for _, event := range got.Execution.Operations {
		if !grouping.RelationMethod(event.Scheduled.Method) {
			continue
		}
		var p struct {
			Position lsp.Position          `json:"position"`
			Item     lsp.CallHierarchyItem `json:"item"`
		}
		if err := json.Unmarshal(event.Scheduled.Params, &p); err != nil {
			t.Fatal(err)
		}
		name := p.Item.Name
		if name == "" {
			name = names[p.Position]
		}
		queries = append(queries, event.Scheduled.Method+":"+name)
	}
	wantQueries := []string{"textDocument/definition:A", "callHierarchy/outgoingCalls:A", "textDocument/definition:B", "callHierarchy/outgoingCalls:B", "textDocument/references:B", "callHierarchy/incomingCalls:B"}
	if !reflect.DeepEqual(queries, wantQueries) {
		t.Fatalf("census query plan changed: %v", queries)
	}
	if got.Execution.AcquisitionComplete || len(got.Execution.Definitions) != 2 || len(got.Execution.References) != 2 {
		t.Fatalf("census completion or D/R multiplicity changed: complete=%v D=%d R=%d", got.Execution.AcquisitionComplete, len(got.Execution.Definitions), len(got.Execution.References))
	}
	record, err := got.Record()
	if err != nil {
		t.Fatal(err)
	}
	input, err := record.GroupingInput(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if input.Occurrences.Mass != (grouping.MixedMass{CallEntries: 4, CallSites: 4, Definitions: 2, References: 2}) {
		t.Fatalf("occurrence mass changed: %+v", input.Occurrences.Mass)
	}
	if len(input.Occurrences.Facets) != 6 {
		t.Fatalf("facet count: %+v", input.Occurrences.Facets)
	}
	empty, nonempty := 0, 0
	for _, facet := range input.Occurrences.Facets {
		switch facet.State {
		case "OBSERVED_EMPTY":
			empty++
		case "OBSERVED_NONEMPTY":
			nonempty++
		default:
			t.Fatalf("unexpected facet %+v", facet)
		}
	}
	if empty != 2 || nonempty != 4 {
		t.Fatalf("facet dispositions changed: empty=%d nonempty=%d", empty, nonempty)
	}
	seen := map[grouping.MixedOccurrenceKey]bool{}
	for _, occurrence := range input.Occurrences.Occurrences {
		if seen[occurrence.Key] || occurrence.Multiplicity != 1 || occurrence.Key.ExecutionID == "" || len(occurrence.Raw) == 0 {
			t.Fatalf("occurrence identity/multiplicity lost: %+v", occurrence)
		}
		seen[occurrence.Key] = true
	}
	var weight uint64
	for _, disposition := range input.Dispositions {
		if disposition.Disposition == "INCLUDED_UNIT" {
			if disposition.WeightNumerator != 1 || disposition.WeightDenominator != 1 {
				t.Fatalf("unit weight changed: %+v", disposition)
			}
			weight += disposition.WeightNumerator
		}
	}
	if weight != 8 {
		t.Fatalf("raw evidence weight collapsed to deduplicated graph: %d", weight)
	}
	raw, err := json.Marshal(record)
	if err != nil {
		t.Fatal(err)
	}
	var reopened Record
	if err := json.Unmarshal(raw, &reopened); err != nil {
		t.Fatal(err)
	}
	replayed, err := reopened.GroupingInput(context.Background())
	if err != nil || !reflect.DeepEqual(input, replayed) {
		t.Fatalf("reopen changed occurrence identities, facets or weights: %v", err)
	}
}

func TestCensusRecordRejectsAbsentPolicies(t *testing.T) {
	client, scope := fixture(t, &peer{})
	got, err := Acquire(context.Background(), client, scope)
	if err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{"root traversal", "completion"} {
		t.Run(field, func(t *testing.T) {
			record, err := got.Record()
			if err != nil {
				t.Fatal(err)
			}
			var stored recordedExecution
			if err = json.Unmarshal(record.Execution, &stored); err != nil {
				t.Fatal(err)
			}
			if field == "completion" {
				stored.Request.CompletionPolicy = ""
			} else {
				stored.Request.RootTraversalPolicy = ""
			}
			record.Execution, err = json.Marshal(stored)
			if err != nil {
				t.Fatal(err)
			}
			record.Inputs.Request, err = json.Marshal(stored.Request)
			if err != nil {
				t.Fatal(err)
			}
			if err = record.Validate(); err == nil || !strings.Contains(err.Error(), "unsupported "+field+" policy") {
				t.Fatalf("missing policy not explicitly refused: %v", err)
			}
		})
	}
}
