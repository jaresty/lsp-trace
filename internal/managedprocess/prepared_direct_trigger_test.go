package managedprocess

import (
	"context"
	"io"
	"os"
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
	for _, want := range []string{"", "context_done"} {
		t.Run(want, func(t *testing.T) {
			cmd := exec.Command(os.Args[0], "-test.run=^TestForegroundLifecycleHelper$")
			if err := cmd.Run(); err != nil {
				t.Fatal(err)
			}
			synctest.Test(t, func(t *testing.T) {
				done := make(chan struct{})
				p := Process{cmd: cmd, foreground: true, privateWindow: new(privateProviderWindow), done: done, privateStderr: joinOnClose{done: done}}
				ctx, cancel := context.WithCancel(context.Background())
				defer cancel()
				p.gracePeriod = 100 * time.Millisecond
				joined := make(chan struct{})
				if want == "context_done" {
					cancel()
					close(joined)
				} else {
					go func() {
						time.Sleep(time.Second)
						select {
						case <-done:
						default:
							close(done)
						}
						close(joined)
					}()
				}
				got := p.TeardownPreparedDirect(ctx)
				<-joined
				if got.PreparedDirectTrigger != want || got.PrivateStderrCloseInitiated != (want != "") {
					t.Fatalf("trigger=%q close initiated=%t; want %q and %t", got.PreparedDirectTrigger, got.PrivateStderrCloseInitiated, want, want != "")
				}
			})
		})
	}
}
