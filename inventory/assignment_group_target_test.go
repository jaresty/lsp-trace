package inventory

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"reflect"
	"testing"
)

func currentGroupingTask(t *testing.T, o *Owner, run RunID) Task {
	t.Helper()
	v, err := o.ReadContext(context.Background(), run, Selection{Grouping: true})
	if err != nil || v.Grouping == nil {
		t.Fatal("grouping view", err)
	}
	return v.Grouping.Task
}

func targetedGroupingFixture(t *testing.T, kind string) (*Owner, RunID, ReferenceDependencies, Task) {
	t.Helper()
	o, run, deps, _ := approvedAssignmentFixture(t)
	if kind == "group-review" {
		w, err := o.AcquireWork(context.Background(), run, "grouper", "proposal")
		if err != nil {
			t.Fatal(err)
		}
		submitAssignmentFixture(t, o, run, w, Answer{Grouping: assignmentGroupProposal(t, o, run)})
	}
	target := currentGroupingTask(t, o, run)
	if target.Kind != kind {
		t.Fatal("fixture stage", target)
	}
	return o, run, deps, target
}

func TestAssignmentTargetedGroupingLifecycle(t *testing.T) {
	ctx := context.Background()
	o, run, deps, _ := approvedAssignmentFixture(t)
	acquire := func(worker, request string, target Task) Work {
		t.Helper()
		w, err := o.AcquireTask(ctx, run, worker, request, target)
		if err != nil || w.Assignment == nil || w.Disposition != "assignment" || w.Assignment.Task != target || w.Assignment.Target == nil || *w.Assignment.Target != target || w.Selection == nil || !w.Selection.Grouping {
			t.Fatal("exact grouping claim", w, err)
		}
		return w
	}
	reopen := func() {
		t.Helper()
		var err error
		o, err = ReopenReferenceContext(ctx, o.path, deps)
		if err != nil {
			t.Fatal("historical targeted grouping admission", err)
		}
	}
	var claims []Work
	previousCandidate := "wrong-candidate"
	for round := 0; round < 2; round++ {
		proposal := acquire("grouper", fmt.Sprint("proposal-", round), currentGroupingTask(t, o, run))
		claims = append(claims, proposal)
		reopen()
		submitAssignmentFixture(t, o, run, proposal, Answer{Grouping: assignmentGroupProposal(t, o, run)})
		reopen()
		target := currentGroupingTask(t, o, run)
		blocked, err := o.AcquireTask(ctx, run, "grouper", fmt.Sprint("self-", round), target)
		if err != nil || blocked.Disposition != "blocked" || blocked.Assignment != nil {
			t.Fatal("current author admitted", blocked, err)
		}
		review := acquire("group-reviewer", fmt.Sprint("review-", round), target)
		claims = append(claims, review)
		reopen()
		v, err := o.ReadContext(ctx, run, *review.Selection)
		if err != nil || v.Grouping.Candidate == nil {
			t.Fatal(err)
		}
		before := clone(o.state)
		for _, answer := range []Answer{
			{Assignment: review.Assignment.ID, Actor: "grouper", Review: &Decision{Candidate: v.Grouping.Candidate.ID, Approve: true, Reason: "wrong actor"}},
			{Assignment: review.Assignment.ID, Actor: review.Worker, Review: &Decision{Candidate: previousCandidate, Approve: true, Reason: "wrong candidate"}},
		} {
			if _, err := o.Submit(ctx, run, target.ID, target.Revision, answer); err == nil || !reflect.DeepEqual(before, o.state) {
				t.Fatal("review binding bypass", err)
			}
		}
		previousCandidate = v.Grouping.Candidate.ID
		answer := Answer{Actor: review.Worker, Assignment: review.Assignment.ID, Review: &Decision{Candidate: v.Grouping.Candidate.ID, Approve: round == 1, Reason: "controlled decision"}}
		submitAssignmentFixture(t, o, run, review, answer)
		reopen()
		if receipt, err := o.Submit(ctx, run, target.ID, target.Revision, answer); err != nil || !receipt.Duplicate {
			t.Fatal("accepted grouping retry", receipt, err)
		}
	}
	before, err := os.ReadFile(o.path)
	if err != nil {
		t.Fatal(err)
	}
	for _, claim := range claims {
		got, err := o.AcquireTask(ctx, run, claim.Worker, claim.Request, claim.Assignment.Task)
		if err != nil || got.Disposition != "completed" || got.Assignment.ID != claim.Assignment.ID || got.Selection != nil {
			t.Fatal("historical request changed", got, err)
		}
		if _, err := o.AcquireTask(ctx, run, claim.Worker, "fresh-"+claim.Request, claim.Assignment.Task); !errors.Is(err, ErrStale) {
			t.Fatal("historical target reclaimed", err)
		}
	}
	after, err := os.ReadFile(o.path)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("inactive replay persisted", err)
	}
	// Approval retains a next proposal Task but does not make it eligible.
	if _, err := o.AcquireTask(ctx, run, "grouper", "reopen-approved", currentGroupingTask(t, o, run)); !errors.Is(err, ErrStale) {
		t.Fatal("approved grouping reopened", err)
	}
	if w, err := o.AcquireWork(ctx, run, "poller", "done"); err != nil || w.Disposition != "complete" {
		t.Fatal("ordinary completion", w, err)
	}
	reopen()
}

func TestAssignmentTargetedGroupingRejections(t *testing.T) {
	ctx := context.Background()
	for _, kind := range []string{"group-propose", "group-review"} {
		t.Run(kind, func(t *testing.T) {
			o, run, deps, target := targetedGroupingFixture(t, kind)
			check := func(name string, want error, call func() (Work, error)) {
				t.Helper()
				state := clone(o.state)
				before, err := os.ReadFile(o.path)
				if err != nil {
					t.Fatal(err)
				}
				w, err := call()
				after, readErr := os.ReadFile(o.path)
				if !errors.Is(err, want) || w != (Work{}) || readErr != nil || !bytes.Equal(before, after) || !reflect.DeepEqual(state, o.state) {
					t.Fatal(name, "rejection changed state/history", w, err, readErr)
				}
			}
			for _, tc := range []struct {
				name   string
				change func(*Task)
				want   error
			}{
				{"id", func(t *Task) { t.ID = TaskID(digest([]byte("other"))) }, ErrStale},
				{"revision", func(t *Task) { t.Revision++ }, ErrStale},
				{"evidence", func(t *Task) { t.Evidence = "other" }, ErrStale},
				{"stage", func(t *Task) {
					if t.Kind == "group-propose" {
						t.Kind = "group-review"
					} else {
						t.Kind = "group-propose"
					}
				}, ErrStale},
				{"digest", func(t *Task) { t.ID = "bad" }, ErrInvalid},
				{"zero", func(t *Task) { t.Revision = 0 }, ErrInvalid},
				{"empty", func(t *Task) { t.Evidence = "" }, ErrInvalid},
				{"utf8", func(t *Task) { t.Evidence = EvidenceRef(string([]byte{0xff})) }, ErrInvalid},
				{"unknown", func(t *Task) { t.Kind = "unknown" }, ErrInvalid},
			} {
				bad := target
				tc.change(&bad)
				check(tc.name, tc.want, func() (Work, error) { return o.AcquireTask(ctx, run, "worker", "bad-"+tc.name, bad) })
			}
			state := clone(o.state)
			saveErr := errors.New("controlled grouping save failure")
			testHookSnapshotClosed = func() error { return saveErr }
			t.Cleanup(func() { testHookSnapshotClosed = nil })
			w, err := o.AcquireTask(ctx, run, "worker", "claim", target)
			testHookSnapshotClosed = nil
			if !errors.Is(err, saveErr) || w != (Work{}) || !reflect.DeepEqual(state, o.state) {
				t.Fatal("failed save exposed claim", w, err)
			}
			w, err = o.AcquireTask(ctx, run, "worker", "claim", target)
			if err != nil || w.Assignment == nil {
				t.Fatal("claim", err)
			}
			// A caller cannot mutate the persisted target through the returned pointer.
			w.Assignment.Target.Kind = "changed"
			w, err = o.AcquireTask(ctx, run, "worker", "claim", target)
			if err != nil || *w.Assignment.Target != target {
				t.Fatal("target alias", w, err)
			}
			check("worker conflict", ErrStale, func() (Work, error) { return o.AcquireTask(ctx, run, "other", "claim", target) })
			check("mode conflict", ErrStale, func() (Work, error) { return o.AcquireWork(ctx, run, "worker", "claim") })
			bad := target
			bad.Revision++
			check("target conflict", ErrStale, func() (Work, error) { return o.AcquireTask(ctx, run, "worker", "claim", bad) })
			if _, err := ReopenReferenceContext(ctx, o.path, deps); err != nil {
				t.Fatal(err)
			}
		})
	}
	// Grouping Task exists even before all record work is finished.
	b, deps, _ := sourceBatch(t)
	o, run, _ := startGroupFixture(t, b, deps, nil)
	before := clone(o.state)
	if _, err := o.AcquireTask(ctx, run, "worker", "premature", currentGroupingTask(t, o, run)); !errors.Is(err, ErrStale) || !reflect.DeepEqual(before, o.state) {
		t.Fatal("pending record bypass", err)
	}
	// Merely claiming an approved record correction also gates new grouping.
	o, run, _, record := approvedAssignmentFixture(t)
	target := currentGroupingTask(t, o, run)
	if _, err := o.AcquireTask(ctx, run, "corrector", "correction", record); err != nil {
		t.Fatal(err)
	}
	before = clone(o.state)
	if _, err := o.AcquireTask(ctx, run, "worker", "premature", target); !errors.Is(err, ErrStale) || !reflect.DeepEqual(before, o.state) {
		t.Fatal("active correction bypass", err)
	}
}

func TestAssignmentTargetedGroupingArbitration(t *testing.T) {
	ctx := context.Background()
	for _, kind := range []string{"group-propose", "group-review"} {
		t.Run(kind, func(t *testing.T) {
			o, run, deps, target := targetedGroupingFixture(t, kind)
			type result struct {
				w   Work
				err error
			}
			results := make(chan result, 2)
			go func() { w, err := o.AcquireTask(ctx, run, "targeted", "targeted", target); results <- result{w, err} }()
			go func() { w, err := o.AcquireWork(ctx, run, "ordinary", "ordinary"); results <- result{w, err} }()
			var winner, waiter Work
			for i := 0; i < 2; i++ {
				r := <-results
				if r.err != nil {
					t.Fatal(r.err)
				}
				switch r.w.Disposition {
				case "assignment":
					if winner.Assignment != nil || r.w.Assignment.Task != target {
						t.Fatal("duplicate/wrong owner", r.w)
					}
					winner = r.w
				case "waiting":
					waiter = r.w
				default:
					t.Fatal(r.w)
				}
			}
			if winner.Assignment == nil || waiter.Disposition != "waiting" {
				t.Fatal(winner, waiter)
			}
			state := clone(o.state)
			// Ordinary-to-targeted mode conflict applies to both assignment and waiting outcomes.
			if _, err := o.AcquireTask(ctx, run, "ordinary", "ordinary", target); !errors.Is(err, ErrStale) || !reflect.DeepEqual(state, o.state) {
				t.Fatal("ordinary request retargeted", err)
			}
			if _, err := o.ReleaseWork(ctx, run, winner.Assignment.ID, winner.Worker); err != nil {
				t.Fatal(err)
			}
			var err error
			o, err = ReopenReferenceContext(ctx, o.path, deps)
			if err != nil {
				t.Fatal(err)
			}
			for _, old := range []Work{winner, waiter} {
				var got Work
				if old.Worker == "targeted" {
					got, err = o.AcquireTask(ctx, run, old.Worker, old.Request, target)
				} else {
					got, err = o.AcquireWork(ctx, run, old.Worker, old.Request)
				}
				want := "waiting"
				if old.Assignment != nil {
					want = "released"
				}
				if err != nil || got.Disposition != want {
					t.Fatal("inactive retry", got, err)
				}
			}
			replacement, err := o.AcquireTask(ctx, run, "replacement", "replacement", target)
			if err != nil || replacement.Assignment.ID == winner.Assignment.ID {
				t.Fatal(replacement, err)
			}
			if err := o.Cancel(run); err != nil {
				t.Fatal(err)
			}
			o, err = ReopenReferenceContext(ctx, o.path, deps)
			if err != nil {
				t.Fatal(err)
			}
			got, err := o.AcquireTask(ctx, run, "replacement", "replacement", target)
			if err != nil || got.Disposition != "canceled" {
				t.Fatal(got, err)
			}
		})
	}
}

func TestAssignmentTargetedGroupingHistory(t *testing.T) {
	ctx := context.Background()
	o, run, deps, target := targetedGroupingFixture(t, "group-propose")
	w, err := o.AcquireTask(ctx, run, "grouper", "proposal", target)
	if err != nil {
		t.Fatal(err)
	}
	submitAssignmentFixture(t, o, run, w, Answer{Grouping: assignmentGroupProposal(t, o, run)})
	// The latest state is group-review; proposal eligibility exists only at At.
	if _, err := ReopenReferenceContext(ctx, o.path, deps); err != nil {
		t.Fatal("prefix history", err)
	}
	original := clone(o.state)
	for _, field := range []string{"target", "at", "request"} {
		t.Run(field, func(t *testing.T) {
			s := clone(original)
			a := &s.Assignments[len(s.Assignments)-1]
			switch field {
			case "target":
				a.Target.Revision++
			case "at":
				a.At = 0
				a.ID = assignmentID(run, *a)
				s.Submissions[len(s.Submissions)-1].Answer.Assignment = a.ID
			case "request":
				a.Request = "changed"
			}
			s = persistedSnapshot(s)
			body, _ := json.Marshal(s)
			raw, _ := json.Marshal(envelope{digest(body), s})
			if err := os.WriteFile(o.path, raw, 0600); err != nil {
				t.Fatal(err)
			}
			if _, err := ReopenReferenceContext(ctx, o.path, deps); err == nil {
				t.Fatal("invalid grouping history admitted", field)
			}
		})
	}
}
