package inventory

import (
	"errors"
	"reflect"
	"strings"
	"testing"
)

func TestReadIndexPaginationReopen(t *testing.T) {
	_, run, path, b := startReadContract(t)
	o, err := Reopen(path)
	if err != nil {
		t.Fatal(err)
	}
	// Only run is used for navigation; b is an independent comparison oracle.
	first, err := o.Read(run, Selection{})
	if err != nil {
		t.Fatal(err)
	}
	if len(first.Items) != 0 || len(first.Index) != 1 || first.Page == nil || first.Page.Total != 2 || first.Page.Next == "" || first.Next == nil || first.Index[0].Task != *first.Next {
		t.Fatal("missing small metadata discovery", first)
	}
	second, err := o.Read(run, Selection{Index: &PageRequest{Size: 1, After: first.Page.Next}})
	if err != nil {
		t.Fatal(err)
	}
	if len(second.Index) != 1 || second.Page.Next != "" || second.Page.Revision != first.Page.Revision || len(second.Items) != 0 {
		t.Fatal("invalid continuation", second)
	}
	seen := map[EvidenceRef]bool{}
	for _, page := range []View{first, second} {
		for _, entry := range page.Index {
			if seen[entry.Evidence] {
				t.Fatal("duplicate index entry")
			}
			seen[entry.Evidence] = true
			v, e := o.Read(run, Selection{Evidence: []EvidenceRef{entry.Evidence}})
			if e != nil {
				t.Fatal(e)
			}
			if len(v.Items) != 1 || v.Items[0].Task != entry.Task {
				t.Fatal("index task selection changed")
			}
			found := false
			for _, original := range b.Evidence {
				if original.Ref == entry.Evidence {
					found = reflect.DeepEqual(v.Items[0].Evidence, original)
				}
			}
			if !found {
				t.Fatal("discovered original changed")
			}
		}
	}
	if len(seen) != len(b.Evidence) {
		t.Fatal("index omitted evidence")
	}
	// Ready-state reopen preserves a continuation; it is not an execution lease.
	o, err = Reopen(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = o.Read(run, Selection{Index: &PageRequest{After: first.Page.Next}}); err != nil {
		t.Fatal("unchanged reopen invalidated cursor", err)
	}
	for _, selection := range []Selection{
		{Index: &PageRequest{Size: -1}},
		{Index: &PageRequest{After: "malformed"}},
		{Index: &PageRequest{After: "index/" + first.Page.Revision + "/99"}},
		{Coverage: &PageRequest{After: first.Page.Next}},
		{Index: &PageRequest{}, Evidence: []EvidenceRef{first.Index[0].Evidence}},
		{Index: &PageRequest{}, Coverage: &PageRequest{}},
	} {
		if _, err = o.Read(run, selection); !errors.Is(err, ErrInvalid) {
			t.Fatal("invalid selection admitted", selection, err)
		}
	}
	a := description("paged candidate")
	task := first.Index[0].Task
	if _, err = o.Submit(t.Context(), run, task.ID, task.Revision, a); err != nil {
		t.Fatal(err)
	}
	if _, err = o.Read(run, Selection{Index: &PageRequest{After: first.Page.Next}}); !errors.Is(err, ErrStale) {
		t.Fatal("changed index silently continued", err)
	}
	changed, err := o.Read(run, Selection{})
	if err != nil {
		t.Fatal(err)
	}
	if changed.Page.Revision == first.Page.Revision || changed.Index[0].CandidateID == "" || changed.Index[0].Task.Kind != "review" {
		t.Fatal("candidate metadata missing")
	}
	if _, err = o.Submit(t.Context(), run, task.ID, task.Revision, a); err != nil {
		t.Fatal(err)
	}
	if _, err = o.Read(run, Selection{Index: &PageRequest{After: changed.Page.Next}}); err != nil {
		t.Fatal("duplicate submission changed index", err)
	}
	if err = o.Cancel(run); err != nil {
		t.Fatal(err)
	}
	if _, err = o.Read(run, Selection{Index: &PageRequest{After: changed.Page.Next}}); !errors.Is(err, ErrStale) {
		t.Fatal("cancellation did not invalidate continuation", err)
	}
	terminal, err := o.Read(run, Selection{})
	if err != nil || terminal.Next != nil || len(terminal.Items) != 0 || terminal.Status != "canceled" {
		t.Fatal("terminal metadata", err)
	}
}

func TestReadCoverageSummaryAndExplicitPages(t *testing.T) {
	o, run, _, b := startReadContract(t)
	v, err := o.Read(run, Selection{Evidence: []EvidenceRef{b.Evidence[0].Ref}})
	if err != nil {
		t.Fatal(err)
	}
	s := v.Coverage.Source
	if s.Run != b.Coverage.Run || s.Plan != b.Coverage.Plan || s.Denominator != b.Coverage.Denominator || s.PlanMembers != 2 || s.EligibleSources != 2 || s.Ranges != 2 || s.Members != 2 || s.Selections != 2 || s.Calls != 2 || s.ObservedQueries != 2 || s.Unavailable != 2 || s.CandidateRows != 1 || s.UnknownCandidateRanges != 1 || s.PartialCandidateRanges != 1 || s.PartialSelectionRanges != 1 || v.Coverage.EvidenceRecords != 2 {
		t.Fatal("run summary changed accounting meaning", s)
	}
	if len(v.CoverageDetails) != 0 {
		t.Fatal("item selection inferred coverage mapping")
	}
	var ranges []CoverageRange
	after := ""
	revision := ""
	for {
		page, e := o.Read(run, Selection{Coverage: &PageRequest{Size: 1, After: after}})
		if e != nil {
			t.Fatal(e)
		}
		if len(page.Items) != 0 || len(page.Index) != 0 || page.Next != nil || len(page.CoverageDetails) != 1 || page.Page.Total != 2 || page.Coverage.Source != s {
			t.Fatal("coverage page leaked items or changed summary")
		}
		if revision != "" && revision != page.Page.Revision {
			t.Fatal("unchanged coverage revision changed")
		}
		revision = page.Page.Revision
		ranges = append(ranges, page.CoverageDetails...)
		after = page.Page.Next
		if after == "" {
			break
		}
	}
	if !reflect.DeepEqual(ranges, b.Coverage.Ranges) {
		t.Fatal("explicit coverage pages omitted, duplicated or rewrote observations")
	}
	if ranges[0].Ordinal != 10 || ranges[1].Ordinal != 20 {
		t.Fatal("range identity was replaced with inferred item index")
	}
	// A wider navigation page preserves the same originals, not a quota exception.
	all, e := o.Read(run, Selection{Coverage: &PageRequest{Size: 20}})
	if e != nil || !reflect.DeepEqual(all.CoverageDetails, ranges) || all.Page.Next != "" {
		t.Fatal("explicit larger coverage page", e)
	}
	first, e := o.Read(run, Selection{Coverage: &PageRequest{Size: 1}})
	if e != nil {
		t.Fatal(e)
	}
	if !strings.HasPrefix(first.Page.Next, "coverage/") {
		t.Fatal("missing coverage continuation")
	}
	if _, e = o.Submit(t.Context(), run, v.Next.ID, v.Next.Revision, description("new state")); e != nil {
		t.Fatal(e)
	}
	if _, e = o.Read(run, Selection{Coverage: &PageRequest{After: first.Page.Next}}); !errors.Is(e, ErrStale) {
		t.Fatal("coverage continuation ignored changed read state", e)
	}
}
