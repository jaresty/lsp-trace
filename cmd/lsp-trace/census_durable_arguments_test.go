//go:build darwin || linux

package main

import (
	"context"
	"testing"
	"time"
)

func TestCensusRecoveryNormalizedContextPolicy(t *testing.T) {
	for _, op := range []string{"recover-review", "recovery-binding", "result", "task"} {
		for _, args := range [][]string{{op, "run", "task", "--store", "owned"}, {"--machine", op, "run", "task", "--store", "owned"}, {"--store", "owned", op, "run", "task"}} {
			t.Run(op+"/"+args[0], func(t *testing.T) {
				ctx, stop := censusDurableCommandContext(context.Background(), args)
				_, has := ctx.Deadline()
				if has != (op == "task") {
					t.Fatal("P3 normalized timeout policy", args, has)
				}
				stop()
				parent, cancel := context.WithDeadline(context.Background(), time.Now().Add(time.Minute))
				defer cancel()
				ctx, stop = censusDurableCommandContext(parent, args)
				defer stop()
				got, has := ctx.Deadline()
				want, _ := parent.Deadline()
				if !has || op != "task" && !got.Equal(want) || op == "task" && !got.Before(want) {
					t.Fatal("P3 caller deadline changed", got, want)
				}
				cancel()
				short, finish := context.WithTimeout(context.Background(), 5*time.Millisecond)
				expiring, release := censusDurableCommandContext(short, args)
				<-expiring.Done()
				if expiring.Err() != context.DeadlineExceeded {
					t.Fatal("P3 explicit deadline cause", expiring.Err())
				}
				finish()
				release()
				if ctx.Err() != context.Canceled {
					t.Fatal("P3 caller cancellation lost", ctx.Err())
				}
			})
		}
	}
}
