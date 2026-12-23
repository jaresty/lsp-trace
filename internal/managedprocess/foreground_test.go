package managedprocess

import (
	"context"
	"io"
	"os"
	"strings"
	"testing"
	"time"
)

func containsPhase(phases []TeardownPhase, want TeardownPhase) bool {
	for _, p := range phases {
		if p == want {
			return true
		}
	}
	return false
}
func TestForegroundLifecycleHelper(t *testing.T) {
	mode := os.Getenv("LSP_FOREGROUND_HELPER")
	if mode == "" {
		return
	}
	_, _ = io.WriteString(os.Stdout, "ready\n")
	if mode == "eof" {
		_, _ = io.Copy(io.Discard, os.Stdin)
		_, _ = io.WriteString(os.Stderr, "final diagnostic")
		os.Exit(0)
	}
	r, w, e := os.Pipe()
	if e != nil {
		os.Exit(3)
	}
	defer w.Close()
	var b [1]byte
	_, _ = r.Read(b[:])
	os.Exit(0)
}
func foregroundSpec(mode string) Spec {
	return Spec{Path: os.Args[0], Args: []string{"-test.run=^TestForegroundLifecycleHelper$"}, Env: append(os.Environ(), "LSP_FOREGROUND_HELPER="+mode)}
}
func TestForegroundDirectCleanup(t *testing.T) {
	for _, mode := range []string{"eof", "force"} {
		t.Run(mode, func(t *testing.T) {
			grace := 20 * time.Millisecond
			if mode == "eof" {
				grace = 5 * time.Second
			} // Also permits the race runtime’s normal exit delay.
			m, e := NewForegroundSupervisor(Options{StderrLimit: 128, GracePeriod: grace})
			if e != nil {
				t.Fatal(e)
			}
			p, start := m.Start(context.Background(), foregroundSpec(mode))
			if p == nil {
				t.Fatal(start)
			}
			var ready [6]byte
			if _, e = io.ReadFull(p.Stdout(), ready[:]); e != nil || string(ready[:]) != "ready\n" {
				t.Fatal("barrier", e)
			}
			got := p.Teardown(context.Background())
			again := p.Teardown(context.Background())
			if !got.DirectChildJoined || got.Death.Reap.Kind != ReapComplete || got.Forced != (mode == "force") || again.Forced != got.Forced {
				t.Fatalf("direct cleanup: %+v", got)
			}
			if !got.Census.NotChecked || got.Census.Bounded || got.Census.ProcessGroupID != 0 {
				t.Fatal("false tree evidence", got.Census)
			}
			if mode == "eof" && string(got.Death.Stderr.Bytes) != "final diagnostic" {
				t.Fatal("final stderr lost", got.Death.Stderr)
			}
			if p.Close().Kind != ResourcesClosed || p.Close().Kind != ResourcesClosed || p.Observe().Kind != SurvivorDead {
				t.Fatal("owned resources remain")
			}
			if start.Evidence != ForegroundChildOnly || !strings.Contains(start.Limitations, "no descendant containment") {
				t.Fatal(start)
			}
		})
	}
}
func TestForegroundPreCanceledAndCanceled(t *testing.T) {
	m, _ := NewForegroundSupervisor(Options{StderrLimit: 32})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if p, start := m.Start(ctx, foregroundSpec("force")); p != nil || start.Kind != StartFailed {
		t.Fatal("pre-canceled start", start)
	}
	ctx, cancel = context.WithCancel(context.Background())
	defer cancel()
	p, start := m.Start(ctx, foregroundSpec("force"))
	if p == nil {
		t.Fatal(start)
	}
	var ready [6]byte
	if _, e := io.ReadFull(p.Stdout(), ready[:]); e != nil {
		t.Fatal(e)
	}
	cancel()
	got := p.Teardown(ctx)
	if !got.DirectChildJoined || !got.Forced || got.Death.Reap.Kind != ReapComplete {
		t.Fatal(got)
	}
	if p.Close().Kind != ResourcesClosed {
		t.Fatal("close")
	}
}
