package server

import (
	"context"
	"io"
	"os"
	"testing"
	"time"
)

func TestForegroundServerHelper(t *testing.T) {
	mode := os.Getenv("SERVER_FOREGROUND_HELPER")
	if mode == "" {
		return
	}
	_, _ = io.WriteString(os.Stdout, "ready\n")
	if mode == "eof" {
		_, _ = io.Copy(io.Discard, os.Stdin)
		_, _ = io.WriteString(os.Stderr, "final diagnostic")
		os.Exit(0)
	}
	if mode == "nonzero" {
		_, _ = io.WriteString(os.Stderr, "nonzero diagnostic")
		os.Exit(7)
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
func TestForegroundServerLifecycle(t *testing.T) {
	for _, mode := range []string{"eof", "nonzero", "force", "cancel"} {
		t.Run(mode, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			p, e := Start(ctx, os.Args[0], []string{"-test.run=^TestForegroundServerHelper$"}, []string{"SERVER_FOREGROUND_HELPER=" + mode})
			if e != nil {
				t.Fatal(e)
			}
			var ready [6]byte
			if _, e = io.ReadFull(p.Stdout, ready[:]); e != nil {
				t.Fatal(e)
			}
			if mode == "cancel" {
				cancel()
			}
			grace := 100 * time.Millisecond
			if mode == "eof" || mode == "nonzero" {
				grace = 5 * time.Second
			}
			e = p.Stop(grace)
			if mode == "eof" && (e != nil || p.Forced() || p.Stderr() != "final diagnostic") {
				t.Fatalf("graceful: %v %v %q", e, p.Forced(), p.Stderr())
			}
			if mode == "nonzero" && (e == nil || p.Stderr() != "nonzero diagnostic") {
				t.Fatalf("nonzero: %v %q", e, p.Stderr())
			}
			if (mode == "force" || mode == "cancel") && !p.Forced() {
				t.Fatal("force unreported")
			}
			if p.Cmd.ProcessState == nil {
				t.Fatal("child not waited")
			}
			select {
			case <-p.stderrDone:
			default:
				t.Fatal("reader not joined")
			}
			_ = p.Stop(0)
		})
	}
}
func TestForegroundServerPreCanceledAndStartFailure(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if p, e := Start(ctx, os.Args[0], nil, nil); p != nil || e != context.Canceled {
		t.Fatal("pre-cancel", p, e)
	}
	if p, e := Start(context.Background(), "/nonexistent-owned-helper", nil, nil); p != nil || e == nil {
		t.Fatal("failed start", p, e)
	}
}
