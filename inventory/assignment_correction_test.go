package inventory

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"testing"
)

func approvedAssignmentFixture(t *testing.T) (*Owner, RunID, ReferenceDependencies, Task) {
	t.Helper()
	ctx := context.Background()
	cd, ref, _, _ := projectionFixture(t, projectionOptions{})
	deps := ReferenceDependencies{Artifacts: cd.Artifacts, Objects: cd.Objects}
	b, err := BatchFromCensus(ctx, ref, deps)
	if err != nil {
		t.Fatal(err)
	}
	o, run, v := startGroupFixture(t, b, deps, nil)
	var target Task
	for _, it := range v.Index {
		r, e := fixtureSubmit(t, o, ctx, run, it.Task.ID, it.Task.Revision, Answer{Actor: "author", Description: controlledDescription})
		if e != nil {
			t.Fatal(e)
		}
		r, e = fixtureSubmit(t, o, ctx, run, r.Current.Task.ID, r.Current.Task.Revision, Answer{Actor: "reviewer", Review: &Decision{Candidate: r.Current.CandidateID, Approve: true, Reason: "controlled approval"}})
		if e != nil {
			t.Fatal(e)
		}
		if target.ID == "" {
			target = r.Current.Task
		}
	}
	return o, run, deps, target
}

func assignmentGroupProposal(t *testing.T, o *Owner, run RunID) []byte {
	t.Helper()
	v, e := o.ReadContext(context.Background(), run, Selection{Grouping: true})
	if e != nil {
		t.Fatal(e)
	}
	members := []string{}
	for _, d := range v.Grouping.Unassigned {
		members = append(members, d.Candidate)
	}
	raw, e := json.Marshal(map[string]any{"Groups": []any{map[string]any{"id": "controlled", "label": "controlled", "reason": "controlled membership", "members": members}}, "RejectionConditions": []string{"candidate changes"}, "Uncertainty": "controlled fixture, not semantic acceptance"})
	if e != nil {
		t.Fatal(e)
	}
	return raw
}

func submitAssignmentFixture(t *testing.T, o *Owner, run RunID, w Work, a Answer) Receipt {
	t.Helper()
	if w.Disposition != "assignment" || w.Assignment == nil {
		t.Fatal("not assigned", w)
	}
	a.Actor = w.Assignment.Worker
	a.Assignment = w.Assignment.ID
	r, e := o.Submit(context.Background(), run, w.Assignment.Task.ID, w.Assignment.Task.Revision, a)
	if e != nil {
		t.Fatal(e)
	}
	return r
}

func TestAssignmentTargetedCorrectionLifecycle(t *testing.T) {
	ctx := context.Background()
	o, run, deps, target := approvedAssignmentFixture(t)
	acquire := func(worker, request string) Work {
		t.Helper()
		w, e := o.AcquireWork(ctx, run, worker, request)
		if e != nil {
			t.Fatal(e)
		}
		return w
	}
	group := func(prefix string) {
		t.Helper()
		w := acquire("grouper", prefix+"-proposal")
		if w.Assignment.Task.Kind != "group-propose" {
			t.Fatal(w)
		}
		submitAssignmentFixture(t, o, run, w, Answer{Grouping: assignmentGroupProposal(t, o, run)})
		w = acquire("group-reviewer", prefix+"-review")
		v, e := o.ReadContext(ctx, run, *w.Selection)
		if e != nil {
			t.Fatal(e)
		}
		submitAssignmentFixture(t, o, run, w, Answer{Review: &Decision{Candidate: v.Grouping.Candidate.ID, Approve: true, Reason: "controlled group approval"}})
	}
	group("first")
	complete := acquire("poller", "complete")
	if complete.Disposition != "complete" || complete.Assignment != nil {
		t.Fatal("default reopened approved records", complete)
	}
	before := len(o.state.Assignments)
	for _, bad := range []Task{{ID: target.ID, Revision: target.Revision + 1, Evidence: target.Evidence, Kind: target.Kind}, {ID: target.ID, Revision: target.Revision, Evidence: "wrong", Kind: target.Kind}, {ID: target.ID, Revision: target.Revision, Evidence: target.Evidence, Kind: "review"}} {
		if _, e := o.AcquireTask(ctx, run, "corrector", "invalid-target", bad); !errors.Is(e, ErrStale) {
			t.Fatal("inexact task accepted", bad, e)
		}
	}
	if len(o.state.Assignments) != before {
		t.Fatal("invalid target persisted successful request")
	}
	w, e := o.AcquireTask(ctx, run, "corrector", "correct", target)
	if e != nil || w.Disposition != "assignment" || w.Assignment.Task != target {
		t.Fatal("target acquisition", w, e)
	}
	got, e := o.AcquireTask(ctx, run, "corrector", "correct", target)
	if e != nil || !reflect.DeepEqual(got, w) {
		t.Fatal("target retry", got, e)
	}
	got.Assignment.Target.Evidence = "caller-mutated-return"
	clean, e := o.AcquireTask(ctx, run, "corrector", "correct", target)
	if e != nil || clean.Assignment == nil || *clean.Assignment.Target != target {
		t.Fatal("returned target aliases canonical history", clean, e)
	}
	v, e := o.ReadContext(ctx, run, Selection{Index: &PageRequest{Size: 100}})
	if e != nil {
		t.Fatal(e)
	}
	if _, e = o.AcquireTask(ctx, run, "corrector", "correct", v.Index[1].Task); !errors.Is(e, ErrStale) {
		t.Fatal("conflicting target reused request", e)
	}
	if _, e = o.AcquireWork(ctx, run, "corrector", "correct"); !errors.Is(e, ErrStale) {
		t.Fatal("target-mode reuse accepted", e)
	}
	if _, e = o.AcquireTask(ctx, run, "other", "correct", target); !errors.Is(e, ErrStale) {
		t.Fatal("worker reuse", e)
	}
	second, e := o.AcquireTask(ctx, run, "second", "same-target", target)
	if e != nil || second.Disposition != "waiting" || second.Assignment != nil {
		t.Fatal("duplicate target allocated", second, e)
	}
	if acquire("poller", "while-correcting").Disposition != "waiting" {
		t.Fatal("active correction reported complete")
	}
	if got := acquire("poller", "complete"); !reflect.DeepEqual(got, complete) {
		t.Fatal("complete request changed after correction claim", got)
	}
	// Reopen with a claimed but not yet submitted approved-record correction.
	o, e = ReopenReferenceContext(ctx, o.path, deps)
	if e != nil {
		t.Fatal(e)
	}
	if got := acquire("poller", "complete"); !reflect.DeepEqual(got, complete) {
		t.Fatal("complete retry changed on reopen", got)
	}
	if _, e = o.ReadContext(ctx, run, *w.Selection); e != nil {
		t.Fatal("native correction packet", e)
	}
	r := submitAssignmentFixture(t, o, run, w, Answer{Description: controlledDescription})
	v, e = o.ReadContext(ctx, run, Selection{Grouping: true})
	if e != nil || !v.Grouping.Stale || len(v.Grouping.Groups) != 0 || len(v.Grouping.History) != 1 {
		t.Fatal("group history not staled", v.Grouping, e)
	}
	o, e = ReopenReferenceContext(ctx, o.path, deps)
	if e != nil {
		t.Fatal(e)
	}
	review := acquire("independent-reviewer", "correct-review")
	if review.Assignment.Task != r.Current.Task {
		t.Fatal("wrong correction review", review)
	}
	submitAssignmentFixture(t, o, run, review, Answer{Review: &Decision{Candidate: r.Current.CandidateID, Approve: true, Reason: "controlled correction approval"}})
	group("second")
	o, e = ReopenReferenceContext(ctx, o.path, deps)
	if e != nil {
		t.Fatal(e)
	}
	v, e = o.ReadContext(ctx, run, Selection{Grouping: true})
	if e != nil || v.Grouping.Stale || len(v.Grouping.History) != 2 {
		t.Fatal("durable regrouping", v.Grouping, e)
	}
	if acquire("poller", "done-again").Disposition != "complete" {
		t.Fatal("regrouped run not complete")
	}
	if got, e = o.AcquireTask(ctx, run, "corrector", "correct", target); e != nil || got.Disposition != "completed" {
		t.Fatal("completed targeted retry lost", got, e)
	}
	if _, e = o.AcquireTask(ctx, run, "corrector", "stale-target", target); !errors.Is(e, ErrStale) {
		t.Fatal("old target reclaimed", e)
	}
	if e = o.Cancel(run); e != nil {
		t.Fatal(e)
	}
	o, e = ReopenReferenceContext(ctx, o.path, deps)
	if e != nil {
		t.Fatal(e)
	}
	if got := acquire("poller", "complete"); !reflect.DeepEqual(got, complete) {
		t.Fatal("complete request changed after cancellation", got)
	}
}

func TestAssignmentCorrectionSupersedesGrouping(t *testing.T) {
	for _, tc := range []struct {
		kind     string
		targeted bool
	}{{"group-propose", false}, {"group-review", false}, {"group-propose", true}, {"group-review", true}} {
		t.Run(fmt.Sprintf("%s/targeted=%v", tc.kind, tc.targeted), func(t *testing.T) {
			ctx := context.Background()
			o, run, deps, target := approvedAssignmentFixture(t)
			acquire := func(worker, request string) (Work, error) {
				if tc.targeted {
					return o.AcquireTask(ctx, run, worker, request, currentGroupingTask(t, o, run))
				}
				return o.AcquireWork(ctx, run, worker, request)
			}
			old, e := acquire("grouper", "group")
			if e != nil {
				t.Fatal(e)
			}
			proposal := assignmentGroupProposal(t, o, run)
			var staleAnswer Answer
			if tc.kind == "group-review" {
				submitAssignmentFixture(t, o, run, old, Answer{Grouping: proposal})
				old, e = acquire("group-reviewer", "group-review")
				if e != nil {
					t.Fatal(e)
				}
				v, e := o.ReadContext(ctx, run, *old.Selection)
				if e != nil {
					t.Fatal(e)
				}
				staleAnswer.Review = &Decision{Candidate: v.Grouping.Candidate.ID, Approve: true, Reason: "old review"}
			} else {
				staleAnswer.Grouping = proposal
			}
			correction, e := o.AcquireTask(ctx, run, "corrector", "correct", target)
			if e != nil {
				t.Fatal(e)
			}
			submitAssignmentFixture(t, o, run, correction, Answer{Description: controlledDescription})
			o, e = ReopenReferenceContext(ctx, o.path, deps)
			if e != nil {
				t.Fatal(e)
			}
			var retry Work
			if tc.targeted {
				retry, e = o.AcquireTask(ctx, run, old.Worker, old.Request, old.Assignment.Task)
			} else {
				retry, e = o.AcquireWork(ctx, run, old.Worker, old.Request)
			}
			if e != nil || retry.Disposition != "superseded" {
				t.Fatal("obsolete grouping claim", retry, e)
			}
			staleAnswer.Actor = old.Worker
			staleAnswer.Assignment = old.Assignment.ID
			if _, e = o.Submit(ctx, run, old.Assignment.Task.ID, old.Assignment.Task.Revision, staleAnswer); !errors.Is(e, ErrStale) {
				t.Fatal("superseded grouping response accepted", e)
			}
		})
	}
}

func TestAssignmentTargetedConcurrent(t *testing.T) {
	for _, kind := range []string{"record", "group-propose", "group-review"} {
		t.Run(kind, func(t *testing.T) {
			var o *Owner
			var run RunID
			var deps ReferenceDependencies
			var target Task
			if kind == "record" {
				o, run, deps, target = approvedAssignmentFixture(t)
			} else {
				o, run, deps, target = targetedGroupingFixture(t, kind)
			}
			type result struct {
				w Work
				e error
			}
			results := make(chan result, 2)
			for i := 0; i < 2; i++ {
				go func(i int) {
					worker := fmt.Sprint(i)
					w, e := o.AcquireTask(context.Background(), run, worker, worker, target)
					results <- result{w, e}
				}(i)
			}
			assigned, waiting := 0, 0
			for i := 0; i < 2; i++ {
				r := <-results
				if r.e != nil {
					t.Fatal(r.e)
				}
				switch r.w.Disposition {
				case "assignment":
					assigned++
				case "waiting":
					waiting++
				default:
					t.Fatal(r.w)
				}
			}
			if assigned != 1 || waiting != 1 {
				t.Fatal("duplicate targeted work", assigned, waiting)
			}
			if _, e := ReopenReferenceContext(context.Background(), o.path, deps); e != nil {
				t.Fatal(e)
			}
		})
	}
}
