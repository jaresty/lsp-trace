package sessionruntime

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"
)

func TestCleanupHandoffTiming(t *testing.T) {
	for _, late := range []bool{false, true} {
		name := "timely"
		if late {
			name = "expired"
		}
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				deadline := time.Now().Add(time.Second)
				ctx, cancel := context.WithDeadline(context.Background(), deadline)
				defer cancel()
				if late {
					time.Sleep(2 * time.Second)
				}
				var timing cleanupTiming
				timing.AcquisitionReturn = sampleCleanupDeadline(deadline)
				// A counted worker that never signals during the join; no child or helper.
				m := &Manager{workers: 1, workerDone: make(chan struct{}, 1)}
				err := timing.shutdown(ctx, m.Shutdown)
				want := int64(time.Second)
				if late {
					want = -want
				}
				if !errors.Is(err, context.DeadlineExceeded) || timing.AcquisitionReturn != (cleanupDeadlineSample{true, want}) || timing.ShutdownEntry != timing.AcquisitionReturn || !timing.ShutdownExit.Available || timing.ShutdownExit.RemainingNS > 0 || late && timing.ShutdownExit.RemainingNS != want {
					t.Fatalf("err=%v timing=%+v", err, timing)
				}
			})
		})
	}
}
