//go:build darwin || linux

package applicationinventory

import (
	"context"
	"errors"
	"math"
	"testing"
	"time"
)

// No timers or sleeps: this context exposes an exact caller deadline while the
// helper receives its independent clock explicitly.
type retainedDeadlineContext struct {
	context.Context
	end time.Time
}

func (c retainedDeadlineContext) Deadline() (time.Time, bool) { return c.end, true }

func TestRetainedWorkspacePreparationDeadline(t *testing.T) {
	now := time.Date(2030, 1, 2, 3, 4, 5, 6, time.UTC)
	for _, delta := range []time.Duration{10 * time.Minute, 5 * time.Second} {
		t.Run(delta.String(), func(t *testing.T) {
			end := now.Add(delta)
			got, err := retainedWorkspacePreparationDeadline(retainedDeadlineContext{context.Background(), end}, now)
			if err != nil || got != end {
				t.Fatalf("explicit deadline changed: got %v want %v: %v", got, end, err)
			}
		})
	}
	max := time.Unix(0, math.MaxInt64)
	got, err := retainedWorkspacePreparationDeadline(retainedDeadlineContext{context.Background(), max}, now)
	if err != nil || !got.Equal(max) {
		t.Fatalf("representable maximum rejected: %v %v", got, err)
	}
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	cases := []struct {
		name string
		ctx  context.Context
		now  time.Time
		want error
	}{
		{"nil", nil, now, ErrDurableInventory},
		{"absent", context.Background(), now, ErrDurableInventory},
		{"expired", retainedDeadlineContext{context.Background(), now.Add(-time.Nanosecond)}, now, context.DeadlineExceeded},
		{"exact-now", retainedDeadlineContext{context.Background(), now}, now, context.DeadlineExceeded},
		{"cancelled", retainedDeadlineContext{cancelled, now.Add(time.Hour)}, now, context.Canceled},
		{"overflow", retainedDeadlineContext{context.Background(), max.Add(time.Nanosecond)}, now, ErrDurableInventory},
		{"wrapped-future", retainedDeadlineContext{context.Background(), time.Date(3000, 1, 1, 0, 0, 0, 0, time.UTC)}, now, ErrDurableInventory},
		{"zero-nanoseconds", retainedDeadlineContext{context.Background(), time.Unix(0, 0)}, time.Unix(-1, 0), ErrDurableInventory},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := retainedWorkspacePreparationDeadline(tc.ctx, tc.now)
			if !errors.Is(err, tc.want) || !got.IsZero() {
				t.Fatalf("got %v, %v; want zero, %v", got, err, tc.want)
			}
		})
	}
}
