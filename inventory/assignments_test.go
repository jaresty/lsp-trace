package inventory

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"reflect"
	"testing"
)

func TestAssignmentsPullLifecycle(t *testing.T) {
	b, deps, _ := sourceBatch(t)
	o, run, _ := startGroupFixture(t, b, deps, nil)
	ctx := context.Background()
	acquire := func(worker, request string) Work {
		t.Helper()
		w, e := o.AcquireWork(ctx, run, worker, request)
		if e != nil {
			t.Fatal(e)
		}
		return w
	}
	a := acquire("author-a", "request-a")
	page, e := o.ReadContext(ctx, run, Selection{Packet: &PacketRequest{Task: a.Assignment.Task, Page: PageRequest{Size: 1}}})
	if e != nil || page.Page.Next == "" {
		t.Fatal("packet pagination control", e)
	}
	bwork := acquire("author-b", "request-b")
	if _, e := o.ReadContext(ctx, run, Selection{Packet: &PacketRequest{Task: a.Assignment.Task, Page: PageRequest{After: page.Page.Next}}}); e != nil {
		t.Fatal("unrelated claim invalidated packet", e)
	}
	if a.Disposition != "assignment" || bwork.Disposition != "assignment" || a.Assignment.Task.ID == bwork.Assignment.Task.ID {
		t.Fatal("independent allocation", a, bwork)
	}
	if got := acquire("author-a", "request-a"); !reflect.DeepEqual(got, a) {
		t.Fatal("request changed", got)
	}
	if _, e := o.AcquireWork(ctx, run, "other", "request-a"); !errors.Is(e, ErrStale) {
		t.Fatal("conflicting request", e)
	}
	var err error
	o, err = ReopenReferenceContext(ctx, o.path, deps)
	if err != nil {
		t.Fatal(err)
	}
	if got := acquire("author-a", "request-a"); !reflect.DeepEqual(got, a) {
		t.Fatal("claim lost on reopen")
	}
	stale := a.Assignment
	for _, bad := range []Answer{
		{Actor: stale.Worker, Description: controlledDescription},
		{Assignment: stale.ID, Actor: "wrong-worker", Description: controlledDescription},
		{Assignment: bwork.Assignment.ID, Actor: stale.Worker, Description: controlledDescription},
	} {
		if _, e := o.Submit(ctx, run, stale.Task.ID, stale.Task.Revision, bad); !errors.Is(e, ErrStale) {
			t.Fatal("response binding bypass", e)
		}
	}
	if _, e := o.Submit(ctx, run, stale.Task.ID, stale.Task.Revision+1, Answer{Assignment: stale.ID, Actor: stale.Worker, Description: controlledDescription}); !errors.Is(e, ErrStale) {
		t.Fatal("revision bypass", e)
	}
	if _, err = o.ReleaseWork(ctx, run, stale.ID, "wrong"); !errors.Is(err, ErrStale) {
		t.Fatal("wrong release", err)
	}
	if _, err = o.ReleaseWork(ctx, run, stale.ID, stale.Worker); err != nil {
		t.Fatal(err)
	}
	if _, e := o.ReleaseWork(ctx, run, stale.ID, stale.Worker); !errors.Is(e, ErrStale) {
		t.Fatal("inactive release accepted", e)
	}
	if acquire("author-a", "request-a").Disposition != "released" {
		t.Fatal("released request reused")
	}
	a = acquire("author-a", "replacement")
	if a.Assignment.ID == stale.ID || a.Assignment.Task != stale.Task {
		t.Fatal("replacement fence", a)
	}
	submit := func(w Work, answer Answer) Receipt {
		t.Helper()
		answer.Assignment = w.Assignment.ID
		answer.Actor = w.Assignment.Worker
		r, e := o.Submit(ctx, run, w.Assignment.Task.ID, w.Assignment.Task.Revision, answer)
		if e != nil {
			t.Fatal(e)
		}
		return r
	}
	if _, err = o.Submit(ctx, run, stale.Task.ID, stale.Task.Revision, Answer{Assignment: stale.ID, Actor: stale.Worker, Description: controlledDescription}); !errors.Is(err, ErrStale) {
		t.Fatal("stale fence accepted", err)
	}
	// Reserve remaining descriptions before opening the first review.
	c := acquire("author-c", "request-c")
	d := acquire("author-d", "request-d")
	r := submit(a, Answer{Description: controlledDescription})
	if acquire("author-a", "replacement").Disposition != "completed" {
		t.Fatal("completed request reused")
	}
	if c.Assignment.Task.Kind != "describe" || d.Assignment.Task.Kind != "describe" {
		t.Fatal("unexpected reserve")
	}
	if got := acquire("author-a", "cannot-review-self"); got.Disposition != "blocked" {
		t.Fatal("self review", got)
	}
	review := acquire("reviewer", "review-a")
	if review.Assignment.Task.Kind != "review" || review.Assignment.Task.Evidence != a.Assignment.Task.Evidence {
		t.Fatal("independent review", review)
	}
	if got := acquire("extra", "wait"); got.Disposition != "waiting" {
		t.Fatal("waiting", got)
	}
	rejected := submit(review, Answer{Review: &Decision{Candidate: r.Current.CandidateID, Reason: "controlled correction"}})
	corrected := acquire("author-a", "corrected")
	if corrected.Assignment.Task.ID != rejected.Current.Task.ID || corrected.Assignment.Task.Revision != 2 {
		t.Fatal("correction task", corrected)
	}
	submit(corrected, Answer{Description: controlledDescription})
	// Drain descriptions, independent reviews, then existing grouping lifecycle.
	for _, w := range []Work{bwork, c, d} {
		submit(w, Answer{Description: controlledDescription})
	}
	for i := 0; i < 4; i++ {
		w := acquire("reviewer", "approve-"+string(rune('a'+i)))
		v, e := o.ReadContext(ctx, run, *w.Selection)
		if e != nil {
			t.Fatal(e)
		}
		submit(w, Answer{Review: &Decision{Candidate: v.Packet.Candidate.ID, Approve: true, Reason: "controlled approval"}})
	}
	group := acquire("grouper", "group")
	if group.Assignment.Task.Kind != "group-propose" || !group.Selection.Grouping {
		t.Fatal("group lifecycle missing", group)
	}
	if acquire("extra", "group-wait").Disposition != "waiting" {
		t.Fatal("group in flight treated complete")
	}
	submit(group, Answer{Grouping: []byte(`{"Groups":[],"RejectionConditions":["controlled"],"Uncertainty":"unassigned"}`)})
	if acquire("grouper", "self-group-review").Disposition != "blocked" {
		t.Fatal("self grouping review")
	}
	greview := acquire("group-reviewer", "group-review")
	v, e := o.ReadContext(ctx, run, *greview.Selection)
	if e != nil {
		t.Fatal(e)
	}
	submit(greview, Answer{Review: &Decision{Candidate: v.Grouping.Candidate.ID, Approve: true, Reason: "controlled"}})
	if acquire("extra", "done").Disposition != "complete" {
		t.Fatal("not complete")
	}
	// Exact accepted retries survive later releases, revisions and completion.
	retry, e := o.Submit(ctx, run, a.Assignment.Task.ID, a.Assignment.Task.Revision, Answer{Assignment: a.Assignment.ID, Actor: "author-a", Description: controlledDescription})
	if e != nil || !retry.Duplicate {
		t.Fatal("accepted retry lost", e, retry)
	}
	if _, e = ReopenReferenceContext(ctx, o.path, deps); e != nil {
		t.Fatal("history admission", e)
	}
}

func TestAssignmentsPersistenceAndCancellation(t *testing.T) {
	b, deps, _ := sourceBatch(t)
	o, run, _ := startGroupFixture(t, b, deps, nil)
	ctx := context.Background()
	testHookSnapshotClosed = func() error { return errors.New("controlled claim save failure") }
	w, err := o.AcquireWork(ctx, run, "worker", "request")
	testHookSnapshotClosed = nil
	if err == nil || w.Assignment != nil || len(o.state.Assignments) != 0 {
		t.Fatal("failed claim exposed", w, err)
	}
	w, err = o.AcquireWork(ctx, run, "worker", "request")
	if err != nil {
		t.Fatal(err)
	}
	testHookSnapshotClosed = func() error { return errors.New("controlled response save failure") }
	_, err = o.Submit(ctx, run, w.Assignment.Task.ID, w.Assignment.Task.Revision, Answer{Assignment: w.Assignment.ID, Actor: "worker", Description: controlledDescription})
	testHookSnapshotClosed = nil
	if err == nil || o.state.Assignments[0].Disposition != "active" || len(o.state.Submissions) != 0 {
		t.Fatal("failed response committed")
	}
	if err = o.Cancel(run); err != nil {
		t.Fatal(err)
	}
	if got, e := o.AcquireWork(ctx, run, "worker", "request"); e != nil || got.Disposition != "canceled" {
		t.Fatal(got, e)
	}
	if got, e := o.AcquireWork(ctx, run, "worker", "new"); e != nil || got.Disposition != "blocked" {
		t.Fatal(got, e)
	}
	if _, err = o.Submit(ctx, run, w.Assignment.Task.ID, w.Assignment.Task.Revision, Answer{Assignment: w.Assignment.ID, Actor: "worker", Description: controlledDescription}); !errors.Is(err, ErrCanceled) {
		t.Fatal(err)
	}
	if _, err = ReopenReferenceContext(ctx, o.path, deps); err != nil {
		t.Fatal(err)
	}
	for _, status := range []string{"failed", "interrupted", "acquiring"} {
		// Separate valid metadata-only fixture states, not a canceled claim
		// history relabeled with an incompatible terminal status.
		o.state = snapshot{Version: 5, Origin: referenceOrigin, Run: run, Scope: Scope{Roots: []string{"selected.go"}}, Status: status}
		got, e := o.AcquireWork(ctx, run, "other", "new-"+status)
		if e != nil || got.Disposition != "blocked" {
			t.Fatal(status, got, e)
		}
		reopened, e := ReopenReferenceContext(ctx, o.path, deps)
		if e != nil {
			t.Fatal(status, e)
		}
		retry, e := reopened.AcquireWork(ctx, run, "other", "new-"+status)
		if e != nil || !reflect.DeepEqual(got, retry) {
			t.Fatal(status, retry, e)
		}
	}
}

func TestAssignmentsAdmission(t *testing.T) {
	b, deps, _ := sourceBatch(t)
	o, run, _ := startGroupFixture(t, b, deps, nil)
	ctx := context.Background()
	w, e := o.AcquireWork(ctx, run, "worker", "request")
	if e != nil {
		t.Fatal(e)
	}
	original := clone(o.state)
	t.Run("interrupted-read-only", func(t *testing.T) {
		s := snapshot{Version: 5, Origin: referenceOrigin, Run: run, Scope: original.Scope, Status: "acquiring"}
		if err := o.save(ctx, s); err != nil {
			t.Fatal(err)
		}
		before, err := os.ReadFile(o.path)
		if err != nil {
			t.Fatal(err)
		}
		reopened, err := ReopenReferenceContext(ctx, o.path, deps)
		if err != nil {
			t.Fatal(err)
		}
		v, err := reopened.ReadContext(ctx, run, Selection{})
		if err != nil || v.Status != "interrupted" {
			t.Fatal("interruption not reported", err, v.Status)
		}
		after, err := os.ReadFile(o.path)
		if err != nil || string(before) != string(after) {
			t.Fatal("read rewrote interrupted snapshot", err)
		}
	})
	for _, name := range []string{"old-format", "duplicate", "worker", "revision", "disposition", "request"} {
		t.Run(name, func(t *testing.T) {
			s := clone(original)
			switch name {
			case "old-format":
				s.Version = 4
			case "duplicate":
				s.Assignments = append(s.Assignments, *w.Assignment)
			case "worker":
				s.Assignments[0].Worker = ""
			case "revision":
				s.Assignments[0].Task.Revision++
			case "disposition":
				s.Assignments[0].Disposition = "completed"
			case "request":
				s.Assignments[0].Request = ""
			}
			raw, _ := json.Marshal(persistedSnapshot(s))
			encoded, _ := json.Marshal(envelope{digest(raw), persistedSnapshot(s)})
			if e := os.WriteFile(o.path, encoded, 0600); e != nil {
				t.Fatal(e)
			}
			_, e := ReopenReferenceContext(ctx, o.path, deps)
			if e == nil || name == "old-format" && !errors.Is(e, ErrUnsupported) {
				t.Fatal("corruption admitted", e)
			}
			after, err := os.ReadFile(o.path)
			if err != nil || string(after) != string(encoded) {
				t.Fatal("rejected snapshot was rewritten", err)
			}
		})
	}
}
