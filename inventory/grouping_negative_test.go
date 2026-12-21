package inventory

import (
	"bytes"
	"encoding/json"
	"errors"
	"testing"
)

func TestGroupingExactRevisionAndRejection(t *testing.T) {
	o, run, _ := startSample(t)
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
	submit := func(task Task, a Answer) {
		t.Helper()
		if _, e := o.Submit(t.Context(), run, task.ID, task.Revision, a); e != nil {
			t.Fatal(e)
		}
	}
	submit(item().Task, description("value"))
	it := item()
	submit(it.Task, Answer{Actor: "reviewer", Review: &Decision{Candidate: it.Candidate.ID, Approve: true, Reason: "controlled"}})
	p := GroupProposal{Groups: []Group{{ID: "one", Label: "Value", Reason: "bounded purpose", Members: []string{item().Reviewed.ID}}}, RejectionConditions: []string{"contrary source behavior"}, Uncertainty: "runtime unknown"}
	raw, _ := json.MarshalIndent(p, "", "  ")
	submit(groups().Task, Answer{Actor: "author", Grouping: raw})
	g := groups()
	candidate := g.Candidate
	reject := Answer{Actor: "reviewer", Review: &Decision{Candidate: candidate.ID, Reason: "purpose unsupported", Approve: false}}
	submit(g.Task, reject)
	g = groups()
	if g.Rejection == nil || !bytes.Equal(g.Rejection.Candidate.Description, raw) || g.Rejection.Feedback.Reason != "purpose unsupported" || g.Reviewed != nil {
		t.Fatal("group rejection bytes/feedback lost")
	}
	submit(g.Task, Answer{Actor: "author", Grouping: raw})
	g = groups()
	oldTask := g.Task
	oldID := g.Candidate.ID
	if oldID == candidate.ID {
		t.Fatal("proposal identity reused across revisions")
	}
	wrong := Answer{Actor: "reviewer", Review: &Decision{Candidate: candidate.ID, Approve: true, Reason: "wrong revision"}}
	if _, e := o.Submit(t.Context(), run, g.Task.ID, g.Task.Revision, wrong); !errors.Is(e, ErrInvalid) {
		t.Fatal("wrong proposal accepted", e)
	}
	submit(item().Task, description("pending correction"))
	if got := groups(); len(got.Superseded) != 1 || got.Superseded[0].ID != oldID {
		t.Fatal("invalidated proposal history lost")
	}
	if _, e := o.Submit(t.Context(), run, oldTask.ID, oldTask.Revision, Answer{Actor: "reviewer", Review: &Decision{Candidate: oldID, Approve: true, Reason: "stale"}}); !errors.Is(e, ErrStale) {
		t.Fatal("pending correction retained old group task", e)
	}
}

func TestGroupingRejectsMalformedAndDuplicateMembership(t *testing.T) {
	o, run, _ := startSample(t)
	v, _ := firstItemRead(o, run)
	task := v.Items[0].Task
	if _, e := o.Submit(t.Context(), run, task.ID, task.Revision, description("value")); e != nil {
		t.Fatal(e)
	}
	v, _ = firstItemRead(o, run)
	it := v.Items[0]
	if _, e := o.Submit(t.Context(), run, it.Task.ID, it.Task.Revision, Answer{Actor: "reviewer", Review: &Decision{Candidate: it.Candidate.ID, Approve: true, Reason: "controlled"}}); e != nil {
		t.Fatal(e)
	}
	v, _ = o.Read(run, Selection{Grouping: true})
	task = v.Grouping.Task
	p := GroupProposal{Groups: []Group{{ID: "one", Label: "Value", Reason: "bounded purpose", Members: []string{it.Candidate.ID, it.Candidate.ID}}}, RejectionConditions: []string{"contrary source behavior"}, Uncertainty: "unknown"}
	duplicate, _ := json.Marshal(p)
	for _, raw := range [][]byte{duplicate, []byte(`{"Groups":[],"Groups":[]}`), []byte("\xff"), []byte(`{} trailing`)} {
		if _, e := o.Submit(t.Context(), run, task.ID, task.Revision, Answer{Actor: "author", Grouping: raw}); !errors.Is(e, ErrInvalid) {
			t.Fatalf("invalid proposal %q: %v", raw, e)
		}
	}
	p.Groups = []Group{}
	raw, _ := json.Marshal(p)
	if _, e := o.Submit(t.Context(), run, task.ID, task.Revision, Answer{Actor: "author", Grouping: raw}); e != nil {
		t.Fatal("explicit unassigned inventory", e)
	}
	v, _ = o.Read(run, Selection{Grouping: true})
	g := v.Grouping
	if _, e := o.Submit(t.Context(), run, g.Task.ID, g.Task.Revision, Answer{Actor: "reviewer", Review: &Decision{Candidate: g.Candidate.ID, Approve: true, Reason: "all unassigned"}}); e != nil {
		t.Fatal(e)
	}
	v, _ = o.Read(run, Selection{Grouping: true})
	if len(v.Grouping.Unassigned) != 1 || len(v.Grouping.Groups) != 0 {
		t.Fatal("unassigned hidden")
	}
}
