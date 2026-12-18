//go:build darwin || linux

package applicationinventory

import (
	"context"
	"testing"
	"time"
)

type retainedDescribeV4Reconciler interface {
	ReconcileRetainedWorkspaceDescribeV4(context.Context, string, string) (DurableTask, error)
}

func TestRetainedDescribeV4SameOrdinal(t *testing.T) {
	s, task := referenceV3SmallFixture(t)
	r, ok := any(s).(retainedDescribeV4Reconciler)
	if !ok {
		t.Fatal("P3 same-ordinal reconciliation API absent")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	before, _, err := s.headContext(ctx, task.RunID)
	if err != nil {
		t.Fatal(err)
	}
	next, err := r.ReconcileRetainedWorkspaceDescribeV4(ctx, task.RunID, task.TaskID)
	if err != nil {
		t.Fatal("P3 eligible reconciliation refused", err)
	}
	after, _, err := s.headContext(ctx, task.RunID)
	if err != nil {
		t.Fatal(err)
	}
	if next.TaskID == task.TaskID || next.PreviousTaskID != task.TaskID || after.Sequence != before.Sequence || after.CompletionCursor != before.CompletionCursor || after.SemanticNS != before.SemanticNS || after.Deadline != before.Deadline || after.RunDeadline != before.RunDeadline {
		t.Fatal("P3 reconciliation must rotate identity without changing semantic progress or timing")
	}
	if after.Used <= before.Used || after.Work != 32*after.Used || after.Packets <= before.Packets {
		t.Fatal("P3 reconciliation must preserve and add accounting")
	}
	if _, err := r.ReconcileRetainedWorkspaceDescribeV4(ctx, task.RunID, next.TaskID); err == nil {
		t.Fatal("P3 repeat reconciliation admitted")
	}
	t.Log("P3 same-ordinal reconciliation: PASS")
}
