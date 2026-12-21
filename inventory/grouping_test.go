package inventory

import (
	"encoding/json"
	"errors"
	"testing"
)

func TestGroupingLifecycle(t *testing.T) {
	o, run, path := startSample(t)
	submit := func(task Task, a Answer) {
		t.Helper()
		if _, err := o.Submit(t.Context(), run, task.ID, task.Revision, a); err != nil {
			t.Fatal(err)
		}
	}
	item := func() Item {
		v, e := firstItemRead(o, run)
		if e != nil {
			t.Fatal(e)
		}
		return v.Items[0]
	}
	groups := func() GroupingView {
		v, e := o.Read(run, Selection{Grouping: true})
		if e != nil {
			t.Fatal(e)
		}
		return *v.Grouping
	}
	approve := func(it Item) {
		submit(it.Task, Answer{Actor: "reviewer", Review: &Decision{Candidate: it.Candidate.ID, Approve: true, Reason: "controlled independent review"}})
	}
	submit(item().Task, description("first"))
	approve(item())
	id := item().Reviewed.ID
	proposal := GroupProposal{Groups: []Group{{ID: "values", Label: "Value operations", Reason: "bounded value handling", Members: []string{id}}}, RejectionConditions: []string{"members implement unrelated behavior"}, Uncertainty: "runtime use and source completeness unknown"}
	raw, _ := json.Marshal(proposal)
	g := groups()
	submit(g.Task, Answer{Actor: "group-author", Grouping: raw})
	g = groups()
	if g.Reviewed != nil || g.Candidate == nil {
		t.Fatal("proposal became reviewed")
	}
	bad := Answer{Actor: "group-author", Review: &Decision{Candidate: g.Candidate.ID, Approve: true, Reason: "self"}}
	if _, e := o.Submit(t.Context(), run, g.Task.ID, g.Task.Revision, bad); !errors.Is(e, ErrInvalid) {
		t.Fatal("self group review", e)
	}
	good := Answer{Actor: "group-reviewer", Review: &Decision{Candidate: g.Candidate.ID, Approve: true, Reason: "controlled exact proposal review"}}
	task := g.Task
	submit(task, good)
	if r, e := o.Submit(t.Context(), run, task.ID, task.Revision, good); e != nil || !r.Duplicate {
		t.Fatal("duplicate", e)
	}
	g = groups()
	if g.Stale || len(g.Groups) != 1 || len(g.Groups[0].Descriptions) != 1 || len(g.Unassigned) != 0 {
		t.Fatal("readable grouping", g)
	}
	// Pending correction already invalidates dependent membership, preserving history.
	submit(item().Task, description("corrected"))
	g = groups()
	if !g.Stale || g.Reviewed == nil || len(g.History) != 1 {
		t.Fatal("correction lost/still current", g)
	}
	approve(item())
	if _, e := o.Submit(t.Context(), run, g.Task.ID, g.Task.Revision, Answer{Actor: "group-author", Grouping: raw}); !errors.Is(e, ErrStale) {
		t.Fatal("old description accepted", e)
	}
	g = groups()
	proposal.Groups[0].Members = []string{item().Reviewed.ID}
	raw, _ = json.Marshal(proposal)
	submit(g.Task, Answer{Actor: "group-author", Grouping: raw})
	g = groups()
	submit(g.Task, Answer{Actor: "group-reviewer", Review: &Decision{Candidate: g.Candidate.ID, Approve: true, Reason: "fresh exact proposal review"}})
	reopened, e := Reopen(path)
	if e != nil {
		t.Fatal(e)
	}
	o = reopened
	g = groups()
	if g.Stale || len(g.History) != 2 {
		t.Fatal("reopen", g)
	}
	if e = o.Cancel(run); e != nil {
		t.Fatal(e)
	}
	g = groups()
	if g.Reviewed == nil || g.Stale {
		t.Fatal("cancel lost groups")
	}
	if _, e = o.Submit(t.Context(), run, g.Task.ID, g.Task.Revision, Answer{Actor: "group-author", Grouping: raw}); !errors.Is(e, ErrCanceled) {
		t.Fatal(e)
	}
}
