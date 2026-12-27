package inventory

import (
	"context"
	"fmt"
	"testing"
)

// Existing packet/invariant tests select an exact task. Reserve preceding work
// through the public allocator, then release those reservations. No production
// submission bypass is used; allocation tests exercise the ordinary pull loop.
func fixtureAssignment(t *testing.T, o *Owner, run RunID, id TaskID, actor string) (string, error) {
	t.Helper()
	for _, a := range o.state.Assignments {
		if a.Task.ID == id && a.Worker == actor && (a.Disposition == "active" || a.Disposition == "completed") {
			return a.ID, nil
		}
	}
	tasks, err := pendingTasks(o.state)
	if err != nil {
		return "", err
	}
	found := false
	for _, task := range tasks {
		if task.task.ID == id {
			if task.author == actor {
				return "", ErrInvalid
			}
			found = true
		}
	}
	if !found {
		items, _, err := replayWithGroups(o.state)
		if err != nil {
			return "", err
		}
		for _, it := range items {
			if it.Task.ID == id && it.Reviewed != nil && !pending(it) {
				w, e := o.AcquireTask(context.Background(), run, actor, fmt.Sprintf("fixture-target-%s-%d", actor, len(o.state.Assignments)), it.Task)
				if e != nil {
					return "", e
				}
				if w.Assignment == nil {
					return "", ErrStale
				}
				return w.Assignment.ID, nil
			}
		}
		return "", ErrStale
	}
	var reservations []Assignment
	defer func() {
		for _, a := range reservations {
			if _, e := o.ReleaseWork(context.Background(), run, a.ID, a.Worker); e != nil {
				t.Errorf("fixture release: %v", e)
			}
		}
	}()
	for i := 0; i < len(tasks); i++ {
		w, e := o.AcquireWork(context.Background(), run, actor, fmt.Sprintf("fixture-%s-%d", actor, len(o.state.Assignments)))
		if e != nil {
			return "", e
		}
		if w.Assignment == nil {
			return "", ErrStale
		}
		if w.Assignment.Task.ID == id {
			return w.Assignment.ID, nil
		}
		reservations = append(reservations, *w.Assignment)
	}
	return "", ErrStale
}

func fixtureSubmit(t *testing.T, o *Owner, ctx context.Context, run RunID, id TaskID, rev Revision, a Answer) (Receipt, error) {
	t.Helper()
	if err := ctx.Err(); err != nil {
		return Receipt{}, err
	}
	token, err := fixtureAssignment(t, o, run, id, a.Actor)
	if err != nil {
		return Receipt{}, err
	}
	a.Assignment = token
	return o.Submit(ctx, run, id, rev, a)
}
