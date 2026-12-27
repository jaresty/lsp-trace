package inventory

import (
	"context"
	"fmt"
	"testing"
)

func TestAssignmentsConcurrentOwner(t *testing.T) {
	b, deps, _ := sourceBatch(t)
	o, run, _ := startGroupFixture(t, b, deps, nil)
	type result struct {
		work Work
		err  error
	}
	results := make(chan result, 8)
	for i := 0; i < 8; i++ {
		go func(i int) {
			worker := fmt.Sprintf("worker-%d", i)
			w, e := o.AcquireWork(context.Background(), run, worker, worker)
			results <- result{w, e}
		}(i)
	}
	tasks := map[TaskID]bool{}
	waiting := 0
	for i := 0; i < 8; i++ {
		r := <-results
		if r.err != nil {
			t.Fatal(r.err)
		}
		if r.work.Disposition == "waiting" {
			waiting++
			continue
		}
		if r.work.Assignment == nil || tasks[r.work.Assignment.Task.ID] {
			t.Fatal("duplicate concurrent assignment", r.work)
		}
		tasks[r.work.Assignment.Task.ID] = true
	}
	if len(tasks) != 4 || waiting != 4 {
		t.Fatal("global allocation", len(tasks), waiting)
	}
	if _, err := ReopenReferenceContext(context.Background(), o.path, deps); err != nil {
		t.Fatal(err)
	}
}
