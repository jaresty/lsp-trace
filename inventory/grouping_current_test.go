package inventory

import (
	"bytes"
	"context"
	"encoding/json"
	dr "lsp-trace/internal/describerequest"
	"path/filepath"
	"testing"
)

func TestGroupingCurrentMembershipCorrection(t *testing.T) {
	b := sample(t)
	second := clone(b.Evidence[0])
	second.Trace = []byte(`{"observation":"second controlled member"}`)
	second.Unit.ID = digest(second.Trace)
	second.Ref = EvidenceRef(second.Unit.ID)
	var err error
	second.Request, err = dr.FormatMixedFolderRequest(second.Unit, []byte(`{"source":"func f() {}"}`), 0, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	b.Evidence = append(b.Evidence, second)
	b.Coverage.PlanMembers = 2
	b.Coverage.EligibleSources = 2
	path := filepath.Join(t.TempDir(), "run.json")
	o, err := New(path, func(context.Context, Scope) (Batch, error) { return b, nil })
	if err != nil {
		t.Fatal(err)
	}
	run, err := o.Start(t.Context(), Scope{Roots: []string{"controlled"}})
	if err != nil {
		t.Fatal(err)
	}
	ready(t, o, run)
	refs := []EvidenceRef{b.Evidence[0].Ref, b.Evidence[1].Ref}
	items := func() []Item {
		t.Helper()
		v, e := o.Read(run, Selection{Evidence: refs})
		if e != nil {
			t.Fatal(e)
		}
		return v.Items
	}
	groups := func() GroupingView {
		t.Helper()
		v, e := o.Read(run, Selection{Grouping: true})
		if e != nil {
			t.Fatal(e)
		}
		return *v.Grouping
	}
	submit := func(task Task, a Answer) {
		t.Helper()
		if _, e := o.Submit(t.Context(), run, task.ID, task.Revision, a); e != nil {
			t.Fatal(e)
		}
	}
	approve := func(it Item) {
		submit(it.Task, Answer{Actor: "reviewer", Review: &Decision{Candidate: it.Candidate.ID, Approve: true, Reason: "controlled independent review"}})
	}
	regroup := func() {
		t.Helper()
		var ids []string
		for _, it := range items() {
			ids = append(ids, it.Reviewed.ID)
		}
		p := GroupProposal{Groups: []Group{{ID: "two", Label: "Two-member group", Reason: "controlled shared purpose", Members: ids}}, RejectionConditions: []string{"different behavior"}, Uncertainty: "runtime unknown"}
		raw, _ := json.Marshal(p)
		submit(groups().Task, Answer{Actor: "group-author", Grouping: raw})
		g := groups()
		submit(g.Task, Answer{Actor: "group-reviewer", Review: &Decision{Candidate: g.Candidate.ID, Approve: true, Reason: "exact proposal reviewed"}})
	}
	for i := 0; i < 2; i++ {
		a := description("member λ <&>")
		var pretty bytes.Buffer
		if err := json.Indent(&pretty, a.Description, "", "\t"); err != nil {
			t.Fatal(err)
		}
		a.Description = append([]byte(" \n"), pretty.Bytes()...)
		a.Description = append(a.Description, '\n')
		submit(items()[i].Task, a)
		approve(items()[i])
	}
	regroup()
	initialIDs := []string{items()[0].Reviewed.ID, items()[1].Reviewed.ID}
	original := bytes.Clone(items()[0].Reviewed.Description)
	check := func(stage string, stale bool) {
		t.Helper()
		g := groups()
		if !bytes.Equal(g.History[0].Groups[0].Descriptions[0].Description, original) || !bytes.Equal(g.History[0].Descriptions[0].Description, original) {
			t.Fatalf("%s: historical bytes changed", stage)
		}
		wire, err := json.Marshal(g)
		if err != nil {
			t.Fatal(err)
		}
		var transported GroupingView
		if err := json.Unmarshal(wire, &transported); err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(transported.History[0].Groups[0].Descriptions[0].Description, original) {
			t.Fatalf("%s: transport bytes changed", stage)
		}
		g.History[0].Groups[0].Descriptions[0].Description[0] = '!'
		if !bytes.Equal(groups().History[0].Groups[0].Descriptions[0].Description, original) || !bytes.Equal(g.History[0].Descriptions[0].Description, original) {
			t.Fatal("returned descriptions alias")
		}
		g = groups()
		for _, row := range transported.Unassigned {
			for _, it := range items() {
				if row.Candidate == it.Reviewed.ID && !bytes.Equal(row.Description, it.Reviewed.Description) {
					t.Fatalf("%s: unassigned transport bytes changed", stage)
				}
			}
		}
		for _, group := range transported.Groups {
			for _, row := range group.Descriptions {
				for _, it := range items() {
					if row.Candidate == it.Reviewed.ID && !bytes.Equal(row.Description, it.Reviewed.Description) {
						t.Fatalf("%s: current transport bytes changed", stage)
					}
				}
			}
		}
		if len(g.Groups) > 0 {
			g.Groups[0].Descriptions[0].Description[0] = '!'
			g.Groups[0].Descriptions[0].Content[0] = '!'
		} else {
			g.Unassigned[0].Description[0] = '!'
			g.Unassigned[0].Content[0] = '!'
		}
		fresh, err := json.Marshal(groups())
		if err != nil || !bytes.Equal(fresh, wire) {
			t.Fatalf("%s: current read mutation leaked", stage)
		}
		g = groups()
		want := map[string]bool{}
		for _, it := range items() {
			want[it.Reviewed.ID] = true
		}
		seen := map[string]bool{}
		add := func(d ReviewedDescription) {
			t.Helper()
			if !want[d.Candidate] {
				t.Errorf("%s: historical candidate exposed as current: %s", stage, d.Candidate)
			}
			if seen[d.Candidate] {
				t.Errorf("%s: current membership overlap: %s", stage, d.Candidate)
			}
			seen[d.Candidate] = true
			for _, it := range items() {
				if it.Reviewed.ID == d.Candidate && !bytes.Equal(d.Description, it.Reviewed.Description) {
					t.Fatalf("%s: current bytes changed", stage)
				}
			}
			if len(d.Description) == 0 {
				t.Error("reviewed content hidden")
			}
		}
		for _, group := range g.Groups {
			for _, d := range group.Descriptions {
				add(d)
			}
		}
		for _, d := range g.Unassigned {
			add(d)
		}
		if len(seen) != len(want) {
			t.Errorf("%s: current membership omission", stage)
		}
		if g.Stale != stale {
			t.Errorf("%s: stale=%v", stage, g.Stale)
		}
		if stale && (len(g.Groups) != 0 || len(g.Unassigned) != 2) {
			t.Errorf("%s: stale grouping still exposes current Groups", stage)
		}
		if len(g.History) == 0 || len(g.History[0].Descriptions) != 2 || len(g.History[0].Groups) != 1 || len(g.History[0].Groups[0].Descriptions) != 2 || g.History[0].Groups[0].Label != "Two-member group" {
			t.Fatal("approved history discarded")
		}
		var historical GroupProposal
		if json.Unmarshal(g.History[0].Candidate.Description, &historical) != nil || historical.Groups[0].Label != "Two-member group" {
			t.Fatal("historical grouping unreadable")
		}
		for i, id := range initialIDs {
			if historical.Groups[0].Members[i] != id || g.History[0].Descriptions[i].Candidate != id {
				t.Fatal("historical revision changed")
			}
		}
	}
	check("approved", false)
	submit(items()[0].Task, description("corrected member"))
	check("pending correction", true)
	approve(items()[0])
	check("approved correction", true)
	regroup()
	check("regrouped", false)
	o, err = Reopen(path)
	if err != nil {
		t.Fatal(err)
	}
	check("reopened", false)
	if len(groups().History) != 2 {
		t.Fatal("regrouped history missing")
	}
}
