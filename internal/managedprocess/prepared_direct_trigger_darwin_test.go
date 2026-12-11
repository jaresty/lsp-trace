package managedprocess

import (
	"context"
	"io"
	"os/exec"
	"testing"
	"testing/synctest"
	"time"
)

// This is a select/close control, not a pipe or a child-liveness reproduction.
// Closing the stand-in reader releases the synthetic join.
type joinOnClose struct {
	io.Reader
	done chan struct{}
}

func (r joinOnClose) Close() error { close(r.done); return nil }

func TestPreparedDirectTrigger(t *testing.T) {
	for _, want := range []string{"grace_timer", "context_done"} {
		t.Run(want, func(t *testing.T) {
			cmd := exec.Command("/usr/bin/true")
			if err := cmd.Run(); err != nil {
				t.Fatal(err)
			}
			synctest.Test(t, func(t *testing.T) {
				done := make(chan struct{})
				p := Process{cmd: cmd, localDarwin: true, privateWindow: new(privateProviderWindow), done: done, privateStderr: joinOnClose{done: done}}
				ctx, cancel := context.WithCancel(context.Background())
				defer cancel()
				if want == "context_done" {
					p.gracePeriod = time.Hour
					cancel()
				}
				got := p.TeardownPreparedDirect(ctx)
				if got.PreparedDirectTrigger != want || !got.PrivateStderrCloseInitiated {
					t.Fatalf("trigger=%q close initiated=%t; want %q and true", got.PreparedDirectTrigger, got.PrivateStderrCloseInitiated, want)
				}
			})
		})
	}
}
