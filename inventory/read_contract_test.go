package inventory

import (
	"bytes"
	"context"
	"encoding/json"
	"path/filepath"
	"reflect"
	"testing"

	dr "lsp-trace/internal/describerequest"
	pa "lsp-trace/internal/partitionaccounting"
)

// Separate captured records and source-accounting ranges; no file-to-feature
// relationship is inferred. Unique markers make unselected detail observable.
func readContractBatch(t *testing.T) Batch {
	t.Helper()
	b := sample(t)
	b.Evidence = nil
	b.Coverage.PlanMembers = 2
	b.Coverage.EligibleSources = 2
	for i, label := range []string{"A_ONLY_DETAIL", "B_ONLY_DETAIL"} {
		e := sample(t).Evidence[0]
		e.Trace = []byte(`{"observation":"` + label + `"}`)
		e.Unit.ID = digest(e.Trace)
		e.Ref = EvidenceRef(e.Unit.ID)
		e.Unit.Body = "func " + label + "() {}"
		e.Unit.URI = "file:///" + label + ".go"
		e.Unit.SourceDigest = digest([]byte(e.Unit.Body))
		var err error
		e.Request, err = dr.FormatMixedFolderRequest(e.Unit, []byte(`{"source":"`+e.Unit.Body+`"}`), 0, 1<<20)
		if err != nil {
			t.Fatal(err)
		}
		b.Evidence = append(b.Evidence, e)
		b.Coverage.Ranges = append(b.Coverage.Ranges, pa.Range{Ordinal: 10 + i*10, Observation: label, Completion: label, SelectionPartial: i == 1,
			Members:    []pa.Member{{File: label, EligibleSource: true, DocumentSymbols: label}},
			Candidates: &pa.CandidateCoverage{Partial: i == 1, Rows: []pa.Candidate{{Path: label, Name: label, Outcome: label}}},
			Selections: []pa.Selection{{File: label, Name: label}}, Calls: []pa.Call{{CallerFile: label, CalleeFile: label, Method: label}},
			ObservedQueries: []pa.Query{{File: label, Method: label, Disposition: label}}, Unavailable: []pa.Gap{{File: label, Method: label}},
		})
	}
	// A missing candidate block is unknown, not an observed empty block.
	b.Coverage.Ranges[0].Candidates = nil
	return b
}
func startReadContract(t *testing.T) (*Owner, RunID, string, Batch) {
	t.Helper()
	b := readContractBatch(t)
	path := filepath.Join(t.TempDir(), "run.json")
	o, e := New(path, func(context.Context, Scope) (Batch, error) { return b, nil })
	if e != nil {
		t.Fatal(e)
	}
	run, e := o.Start(t.Context(), Scope{Roots: []string{"controlled"}})
	if e != nil {
		t.Fatal(e)
	}
	ready(t, o, run)
	return o, run, path, b
}
func TestReadSelectedDoesNotIncludeOtherCoverage(t *testing.T) {
	o, run, _, b := startReadContract(t)
	v, e := o.Read(run, Selection{Evidence: []EvidenceRef{b.Evidence[0].Ref}})
	if e != nil {
		t.Fatal(e)
	}
	if len(v.Items) != 1 || !reflect.DeepEqual(v.Items[0].Evidence, b.Evidence[0]) {
		t.Fatal("selected original evidence changed")
	}
	raw, e := json.Marshal(v)
	if e != nil {
		t.Fatal(e)
	}
	if bytes.Contains(raw, []byte("B_ONLY_DETAIL")) {
		t.Fatal("selected A read includes B observation detail")
	}
}
func TestReadDefaultDiscoveryHasNoBodies(t *testing.T) {
	o, run, path, b := startReadContract(t)
	v, e := o.Read(run, Selection{Evidence: []EvidenceRef{b.Evidence[0].Ref}})
	if e != nil {
		t.Fatal(e)
	}
	if _, e = o.Submit(t.Context(), run, v.Next.ID, v.Next.Revision, description("CANDIDATE_BODY_MUST_NOT_APPEAR")); e != nil {
		t.Fatal(e)
	}
	o, e = Reopen(path)
	if e != nil {
		t.Fatal(e)
	}
	v, e = o.Read(run, Selection{})
	if e != nil {
		t.Fatal(e)
	}
	if len(v.Items) != 0 {
		t.Fatal("default discovery dumps full evidence and candidate bodies")
	}
	raw, e := json.Marshal(v)
	if e != nil {
		t.Fatal(e)
	}
	for _, marker := range []string{"A_ONLY_DETAIL", "B_ONLY_DETAIL", "CANDIDATE_BODY_MUST_NOT_APPEAR", `"Unit"`, `"Request"`, `"Trace"`, `"Description"`} {
		if bytes.Contains(raw, []byte(marker)) {
			t.Fatalf("discovery exposes %s", marker)
		}
	}
	var fields map[string]json.RawMessage
	if e = json.Unmarshal(raw, &fields); e != nil {
		t.Fatal(e)
	}
	var index []json.RawMessage
	if e = json.Unmarshal(fields["Index"], &index); e != nil || len(index) != 1 {
		t.Fatal("default discovery must return one metadata entry", e)
	}
}
