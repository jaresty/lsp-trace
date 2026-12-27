package inventory

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"reflect"
	"testing"
)

func TestAssignmentNoWorkReceipts(t *testing.T) {
	ctx := context.Background()
	t.Run("waiting-release-reopen", func(t *testing.T) {
		b, deps, _ := sourceBatch(t)
		o, run, _ := startGroupFixture(t, b, deps, nil)
		var first Work
		for i := 0; i < 4; i++ {
			w, e := o.AcquireWork(ctx, run, fmt.Sprint(i), fmt.Sprint(i))
			if e != nil {
				t.Fatal(e)
			}
			if i == 0 {
				first = w
			}
		}
		waiting, e := o.AcquireWork(ctx, run, "poller", "poll")
		if e != nil || waiting.Disposition != "waiting" {
			t.Fatal(waiting, e)
		}
		if _, e = o.AcquireWork(ctx, run, "other", "poll"); !errors.Is(e, ErrStale) {
			t.Errorf("no-work request conflict accepted: %v", e)
		}
		if _, e = o.ReleaseWork(ctx, run, first.Assignment.ID, first.Assignment.Worker); e != nil {
			t.Fatal(e)
		}
		o, e = ReopenReferenceContext(ctx, o.path, deps)
		if e != nil {
			t.Fatal(e)
		}
		got, e := o.AcquireWork(ctx, run, "poller", "poll")
		if e != nil || !reflect.DeepEqual(got, waiting) {
			t.Fatalf("waiting retry changed after release/reopen: %+v %v", got, e)
		}
		next, e := o.AcquireWork(ctx, run, "poller", "next-poll")
		if e != nil || next.Disposition != "assignment" {
			t.Fatal(next, e)
		}
	})
	t.Run("blocked-stable", func(t *testing.T) {
		b, deps, _ := sourceBatch(t)
		o, run, v := startGroupFixture(t, b, deps, nil)
		for i, it := range v.Index {
			if _, e := fixtureSubmit(t, o, ctx, run, it.Task.ID, it.Task.Revision, Answer{Actor: "author", Description: controlledDescription}); e != nil {
				t.Fatal(i, e)
			}
		}
		blocked, e := o.AcquireWork(ctx, run, "author", "self-review")
		if e != nil || blocked.Disposition != "blocked" {
			t.Fatal(blocked, e)
		}
		w, e := o.AcquireWork(ctx, run, "reviewer", "review")
		if e != nil {
			t.Fatal(e)
		}
		v, e = o.ReadContext(ctx, run, *w.Selection)
		if e != nil {
			t.Fatal(e)
		}
		if _, e = o.Submit(ctx, run, w.Assignment.Task.ID, w.Assignment.Task.Revision, Answer{Assignment: w.Assignment.ID, Actor: "reviewer", Review: &Decision{Candidate: v.Packet.Candidate.ID, Reason: "revise"}}); e != nil {
			t.Fatal(e)
		}
		o, e = ReopenReferenceContext(ctx, o.path, deps)
		if e != nil {
			t.Fatal(e)
		}
		got, e := o.AcquireWork(ctx, run, "author", "self-review")
		if e != nil || !reflect.DeepEqual(got, blocked) {
			t.Fatalf("blocked retry changed: %+v %v", got, e)
		}
	})
	t.Run("failed-no-work-save", func(t *testing.T) {
		b, deps, _ := sourceBatch(t)
		o, run, _ := startGroupFixture(t, b, deps, nil)
		if e := o.Cancel(run); e != nil {
			t.Fatal(e)
		}
		before := clone(o.state)
		sentinel := errors.New("no-work save failed")
		testHookSnapshotClosed = func() error { return sentinel }
		w, e := o.AcquireWork(ctx, run, "poller", "blocked-poll")
		testHookSnapshotClosed = nil
		if !errors.Is(e, sentinel) || w.Disposition != "" || w.Assignment != nil || !reflect.DeepEqual(before, o.state) {
			t.Fatalf("failed no-work persistence acknowledged success: %+v %v", w, e)
		}
	})
}

func TestAssignmentImmutableFenceAdmission(t *testing.T) {
	ctx := context.Background()
	b, deps, _ := sourceBatch(t)
	o, run, v := startGroupFixture(t, b, deps, nil)
	released, e := o.AcquireWork(ctx, run, "author", "released-request")
	if e != nil {
		t.Fatal(e)
	}
	if _, e = o.ReleaseWork(ctx, run, released.Assignment.ID, "author"); e != nil {
		t.Fatal(e)
	}
	accepted, e := o.AcquireWork(ctx, run, "author", "accepted-request")
	if e != nil {
		t.Fatal(e)
	}
	if _, e = o.Submit(ctx, run, accepted.Assignment.Task.ID, accepted.Assignment.Task.Revision, Answer{Assignment: accepted.Assignment.ID, Actor: "author", Description: controlledDescription}); e != nil {
		t.Fatal(e)
	}
	original := clone(o.state)
	for _, name := range []string{"released-retarget", "completed-request-renamed"} {
		t.Run(name, func(t *testing.T) {
			s := clone(original)
			if name == "released-retarget" {
				s.Assignments[0].Task = v.Index[1].Task
			} else {
				s.Assignments[1].Request = "renamed"
			}
			if !reflect.DeepEqual(s.Submissions, original.Submissions) {
				t.Fatal("test changed accepted submissions")
			}
			s = persistedSnapshot(s)
			body, _ := json.Marshal(s)
			raw, _ := json.Marshal(envelope{digest(body), s})
			if e := os.WriteFile(o.path, raw, 0600); e != nil {
				t.Fatal(e)
			}
			if _, e := ReopenReferenceContext(ctx, o.path, deps); !errors.Is(e, ErrInvalid) {
				t.Fatalf("rehashed %s admitted: %v", name, e)
			}
		})
	}
}
