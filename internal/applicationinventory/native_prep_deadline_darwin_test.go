package applicationinventory

import (
	"context"
	"reflect"
	"testing"
	"time"
)

func TestPreparedUntimedOperationContext(t *testing.T) {
	base := time.Unix(2000000000, 0)
	x := nativePrepHead{OperationOnly: true}
	for _, now := range []time.Time{base, base.Add(181 * time.Second), base.Add(time.Hour)} {
		if !x.liveAt(now) || !x.operationEnd(context.Background(), now).IsZero() {
			t.Fatal("elapsed time became authority")
		}
	}
	parent, cancel := context.WithCancel(context.Background())
	child, closeChild := x.operationContext(parent)
	defer closeChild()
	if _, ok := child.Deadline(); ok {
		t.Fatal("manufactured timeout")
	}
	cancel()
	if child.Err() != context.Canceled {
		t.Fatal("caller cancellation lost")
	}
}

func TestPreparedHistoricalDeadlineObservationDoesNotRenew(t *testing.T) {
	base := time.Unix(2000000000, 0)
	for _, x := range []nativePrepHead{
		{Deadline: base.UnixNano()},
		{OperationOnly: true, InitialClaimDeadline: base.UnixNano(), OperationWindow: 15 * time.Second},
		{Deadline: base.Add(180 * time.Second).UnixNano(), InitialClaimDeadline: base.UnixNano(), OperationWindow: 15 * time.Second},
	} {
		before := x
		if !x.validDeadlines() {
			t.Fatal("historical encoding unreadable")
		}
		child, cancel := x.operationContext(context.Background())
		cancel()
		if child.Err() == nil || !reflect.DeepEqual(x, before) {
			t.Fatal("historical claim renewed or mutated")
		}
	}
}
