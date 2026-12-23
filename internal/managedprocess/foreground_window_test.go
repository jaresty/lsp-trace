package managedprocess

import (
	"context"
	"errors"
	"io"
	"testing"
	"time"
)

type foregroundCloseFailure struct {
	err   error
	calls int
}

func (c *foregroundCloseFailure) Read([]byte) (int, error) { return 0, io.EOF }
func (c *foregroundCloseFailure) Close() error             { c.calls++; return c.err }
func TestForegroundFirstPipeCloseErrorIsRetained(t *testing.T) {
	sentinel := errors.New("owned pipe close failed")
	c := &foregroundCloseFailure{err: sentinel}
	p := Process{stdout: c}
	p.closeOwnedPipes()
	for range 2 {
		got := p.Close()
		if got.Kind != ResourcesCloseFailed || !errors.Is(got.Err, sentinel) {
			t.Fatal(got)
		}
	}
	if c.calls != 1 {
		t.Fatal("owned pipe close retried", c.calls)
	}
}

func TestForegroundZeroWindowDeadlineIsNotExpired(t *testing.T) {
	m, _ := NewForegroundSupervisor(Options{StderrLimit: 128, GracePeriod: 5 * time.Second})
	ctx, e := m.PrivateProviderWindowContext(context.Background(), m.PrivateProviderWindowProfile(), time.Time{})
	if e != nil {
		t.Fatal(e)
	}
	if _, has := ctx.Deadline(); has {
		t.Fatal("invented work deadline")
	}
	p, start := m.Start(ctx, foregroundSpec("eof"))
	if p == nil {
		t.Fatal(start)
	}
	t.Cleanup(func() { _ = p.force(); _ = p.Close() })
	var ready [6]byte
	if _, e = io.ReadFull(p.Stdout(), ready[:]); e != nil {
		t.Fatal(e)
	}
	got := p.Teardown(ctx)
	if !got.DirectChildJoined || got.Forced || got.Death.StderrDelivery.Err != nil {
		t.Fatal(got)
	}
	if p.Close().Kind != ResourcesClosed {
		t.Fatal("close")
	}
}
func TestForegroundWaitHasOneSharedResult(t *testing.T) {
	m, _ := NewForegroundSupervisor(Options{StderrLimit: 128})
	p, start := m.Start(context.Background(), foregroundSpec("eof"))
	if p == nil {
		t.Fatal(start)
	}
	t.Cleanup(func() { _ = p.Close() })
	var ready [6]byte
	if _, e := io.ReadFull(p.Stdout(), ready[:]); e != nil {
		t.Fatal(e)
	}
	done := make(chan DeathObservation, 2)
	go func() { done <- p.Wait() }()
	go func() { done <- p.Wait() }()
	_ = p.Stdin().Close()
	for range 2 {
		got := <-done
		if got.Reap.Kind != ReapComplete || got.Err != nil || got.ExitCode != 0 || string(got.Stderr.Bytes) != "final diagnostic" {
			t.Fatal(got)
		}
	}
}

func TestForegroundCloseRetiresWithoutAnotherGrace(t *testing.T) {
	m, _ := NewForegroundSupervisor(Options{GracePeriod: time.Hour})
	p, start := m.Start(context.Background(), foregroundSpec("force"))
	if p == nil {
		t.Fatal(start)
	}
	t.Cleanup(func() { _ = p.force(); _ = p.Close() })
	var ready [6]byte
	if _, e := io.ReadFull(p.Stdout(), ready[:]); e != nil {
		t.Fatal(e)
	}
	done := make(chan ResourceObservation, 1)
	go func() { done <- p.Close() }()
	select {
	case r := <-done:
		if r.Kind != ResourcesClosed || p.Observe().Kind != SurvivorDead || !p.forced.Load() {
			t.Fatal(r)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Close renewed grace instead of retiring owned resources")
	}
	if p.Close().Kind != ResourcesClosed {
		t.Fatal("repeat close")
	}
}
