package main

import (
	"encoding/json"
	"os"
	"reflect"
	"testing"

	sg "lsp-trace/internal/structuralgrouping"
	inv "lsp-trace/inventory"
)

// This record was acquired through the same controlled stdio peer, with an
// explicit method-unavailable response. It is not a rewritten success record.
func TestInventoryRetainedUnavailableReference(t *testing.T) {
	raw, err := os.ReadFile("testdata/inventory-provider-unavailable-record.json")
	if err != nil {
		t.Fatal(err)
	}
	_, batch, err := inv.RetainedBatch(t.Context(), raw)
	if err != nil {
		t.Fatal(err)
	}
	if batch.Source == nil || len(batch.Evidence) != 2 {
		t.Fatal("current bounded assignments lost")
	}
	var proposal sg.Document
	if err := json.Unmarshal(batch.Structure.Proposal, &proposal); err != nil {
		t.Fatal(err)
	}
	input, err := batch.Source.GroupingInput(t.Context())
	if err != nil || !reflect.DeepEqual(input, proposal.Input) {
		t.Fatal("grouping input drift", err)
	}
	unavailable, empty := 0, 0
	for _, f := range input.Occurrences.Facets {
		if f.Method == "textDocument/references" {
			unavailable++
			if f.State != "UNAVAILABLE" || f.EntryCount != nil || f.SiteCount != nil {
				t.Fatal("unavailable reference fabricated an observation", f)
			}
		}
		if f.Method == "callHierarchy/outgoingCalls" && f.State == "OBSERVED_EMPTY" {
			empty++
			if f.EntryCount == nil || *f.EntryCount != 0 || f.SiteCount == nil || *f.SiteCount != 0 {
				t.Fatal("successful empty lost explicit counts", f)
			}
		}
	}
	if unavailable != 1 || empty != 1 || input.Occurrences.Mass.References != 0 || input.Occurrences.Mass.CallSites != 6 || len(proposal.Math.Graph) != 1 || proposal.Math.Graph[0].Weight != 6 {
		t.Fatal("method-paired absence/weight evidence changed")
	}
	witnessed := false
	for _, observation := range batch.Source.Observations {
		if observation.Method == "textDocument/references" && observation.Error != "" && observation.ErrorCode != nil && *observation.ErrorCode == -32601 {
			witnessed = true
		}
	}
	if !witnessed {
		t.Fatal("unavailable facet has no original provider error witness")
	}
}
