//go:build darwin && lsp_trace_controlled_describe_fixture

package main

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"lsp-trace/internal/graph"
	"lsp-trace/internal/programc"
	"lsp-trace/internal/publication"
	rg "lsp-trace/internal/referencegrouping"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

const compactOrdinaryFixture = "CENSUS_TEST_COMPACT_SYMBOL_RECEIPT"

func TestOrdinaryCompactSymbolReceipt(t *testing.T) {
	t.Setenv(compactOrdinaryFixture, "1")
	t.Setenv(boundOrdinaryFixture, "1")
	ordinaryDocumentReceipt(t, true)
}

func checkOrdinaryCompactReceipt(t *testing.T, store, run, source, ws string) {
	t.Helper()
	checkNativeDocumentChain(t, store, run, source, ws)
	read := func(path string) []byte {
		b, e := os.ReadFile(path)
		if e != nil {
			t.Fatal(e)
		}
		return b
	}
	decode := func(b []byte, d any) {
		if e := json.Unmarshal(b, d); e != nil {
			t.Fatal(e)
		}
	}
	obj := func(prefix string, ref publication.StoredObject, d any) {
		if !ref.Valid() {
			t.Fatal("invalid object reference")
		}
		b := read(filepath.Join(store, "durable", prefix+ref.ID+".json"))
		if len(b) != ref.Bytes || fmt.Sprintf("%x", sha256.Sum256(b)) != ref.ID {
			t.Fatal("object mismatch", prefix)
		}
		decode(b, d)
	}
	var row struct {
		Observation string
		Receipt     publication.StoredObject
	}
	decode(read(filepath.Join(store, "durable", "folder-range-"+run+"-000000")), &row)
	var m struct {
		Run, Observation string
		Slots            []struct{ Source publication.StoredObject }
	}
	obj("folder-range-receipt-", row.Receipt, &m)
	if m.Run != run || m.Observation != row.Observation || len(m.Slots) != 99 {
		t.Fatal("wrong prepared slots")
	}
	dir := filepath.Join(store, "partition-"+run+"-000000")
	var o struct {
		Candidates struct {
			Partial bool
			Rows    []struct {
				Ordinal                    int
				Name, URI, Outcome, Reason string
				Selection                  graph.Range
				SourceDigest               [32]byte
			}
		}
	}
	decode(readDenseObservation(t, dir, read(filepath.Join(dir, "observation.json"))), &o)
	uri := ordinaryMemberURI(ws)
	if o.Candidates.Partial || len(o.Candidates.Rows) != 100 {
		t.Fatal("candidate count")
	}
	digest := sha256.Sum256([]byte(source))
	for i, r := range o.Candidates.Rows {
		name := fmt.Sprintf("B%02d", i+1)
		if i == 0 {
			name = "LocalRun"
		}
		outcome, reason := "CONFIRMED", ""
		if i == 99 {
			outcome, reason = "QUERIED_NOT_CONFIRMED", "NO_ITEM"
		}
		if r.Ordinal != i || r.URI != uri || r.Name != name || r.Outcome != outcome || r.Reason != reason || r.SourceDigest != digest || r.Selection.Start != (graph.Position{Line: uint32(i + 1), Character: 5}) {
			t.Fatalf("wrong candidate %d: %+v", i, r)
		}
	}
	var src struct {
		Trace json.RawMessage
		Unit  struct{ ID string }
	}
	obj("inventory-preparation-source-", m.Slots[0].Source, &src)
	if src.Unit.ID != fmt.Sprintf("sha256:%x", sha256.Sum256(src.Trace)) {
		t.Fatal("unbound trace")
	}
	var tr struct {
		Contributions []rg.PairContribution
		Predecessors  []programc.FolderOccurrencePredecessor
	}
	decode(src.Trace, &tr)
	if len(tr.Contributions) != len(tr.Predecessors) {
		t.Fatal("unpaired predecessors")
	}
	span := func(line, a, b uint32) graph.Range {
		return graph.Range{Start: graph.Position{Line: line, Character: a}, End: graph.Position{Line: line, Character: b}}
	}
	node := func(name string, line, end, sel uint32) string {
		return graph.NewNode(graph.Item{Name: name, Kind: 12, URI: uri, Range: span(line, 0, end), SelectionRange: span(line, 5, sel)}).ID
	}
	for i, c := range tr.Contributions {
		p := tr.Predecessors[i]
		if c.Kind == "REFERENCES_SYMBOL" && c.From == node("B02", 2, 13, 8) && c.To == node("Follow", 101, 16, 11) && p.Range == span(2, 5, 8) && slices.Equal(p.RequestIDs, []string{"request-000400"}) && slices.Equal(p.BindingRequests, []string{"request-000197", "request-000401", "request-000402"}) {
			t.Log("verified 100 ordered candidates, B100 NO_ITEM, B02 -> Follow, bindings 197/401/402")
			return
		}
	}
	t.Fatal("missing directed B02 -> Follow")
}

func TestPagedDocumentReadiness(t *testing.T) {
	t.Setenv(compactOrdinaryFixture, "1")
	t.Setenv(boundOrdinaryFixture, "1")
	ordinaryDocumentReceipt(t, true)
}
