package capturegit

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"lsp-trace/internal/testgit"
)

func TestSelectedReadyPublication(t *testing.T) {
	if os.Getenv("CAPTUREGIT_READY_REGRESSION") == "malformed" {
		ready := filepath.Join(t.TempDir(), "ready")
		if err := os.WriteFile(ready, []byte("broken"), 0600); err != nil {
			t.Fatal(err)
		}
		testgit.Ready(t, ready)
		t.Fatal("malformed publication accepted")
	}
	t.Run("staged", func(t *testing.T) {
		ready := filepath.Join(t.TempDir(), "ready")
		checkpoint, release := make(chan struct{}), make(chan struct{})
		result := make(chan error, 1)
		go func() {
			result <- publishStreamReady(ready, os.Getpid(), func() { close(checkpoint); <-release })
		}()
		// Release and join the publishing goroutine even if an assertion fatals.
		defer func() {
			close(release)
			select {
			case err := <-result:
				if err != nil {
					t.Error(err)
				}
			case <-time.After(5 * time.Second):
				t.Error("publisher did not join")
			}
		}()
		select {
		case <-checkpoint:
		case <-time.After(5 * time.Second):
			t.Fatal("publisher did not reach checkpoint")
		}
		if raw, err := os.ReadFile(ready); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("ready visible before publication: raw=%q err=%v", raw, err)
		}
		raw, err := os.ReadFile(ready + ".tmp")
		if err != nil || string(raw) != strconv.Itoa(os.Getpid()) {
			t.Fatalf("incomplete staged PID: raw=%q err=%v", raw, err)
		}
	})
	t.Run("complete", func(t *testing.T) {
		ready := filepath.Join(t.TempDir(), "ready")
		if err := publishStreamReady(ready, os.Getpid(), nil); err != nil {
			t.Fatal(err)
		}
		if got := testgit.Ready(t, ready); got != os.Getpid() {
			t.Fatalf("PID=%d want=%d", got, os.Getpid())
		}
		if _, err := os.Stat(ready + ".tmp"); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("staging path remained: %v", err)
		}
	})
	t.Run("write-error", func(t *testing.T) {
		ready := filepath.Join(t.TempDir(), "absent", "ready")
		if err := publishStreamReady(ready, os.Getpid(), nil); err == nil {
			t.Fatal("write error lost")
		}
	})
	t.Run("rename-error", func(t *testing.T) {
		ready := filepath.Join(t.TempDir(), "ready")
		if err := os.Mkdir(ready, 0700); err != nil {
			t.Fatal(err)
		}
		if err := publishStreamReady(ready, os.Getpid(), nil); err == nil {
			t.Fatal("rename error lost")
		}
	})
	t.Run("malformed", func(t *testing.T) {
		out := selectedReadyFailure(t, "TestSelectedReadyPublication", "malformed")
		if !bytes.Contains(out, []byte(`invalid ready PID "broken"`)) {
			t.Fatalf("strict parsing failure missing: %s", out)
		}
	})
}

// selectedReadyFailure bounds an intentionally failing test subprocess. A root
// invocation always performs its assertions; there are no skipped helper roots.
func selectedReadyFailure(t *testing.T, name, mode string) []byte {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, self, "-test.run=^"+name+"$", "-test.v", "-test.timeout=15s")
	cmd.Env = append(os.Environ(), "CAPTUREGIT_READY_REGRESSION="+mode)
	out, err := cmd.CombinedOutput()
	t.Logf("intentional failure %s:\n%s", mode, out)
	if ctx.Err() != nil {
		t.Fatal(ctx.Err())
	}
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 1 {
		t.Fatalf("unexpected subprocess result: %v\n%s", err, out)
	}
	return out
}

func TestSelectedReadyCleanup(t *testing.T) {
	if os.Getenv("CAPTUREGIT_READY_REGRESSION") != "cleanup" {
		out := selectedReadyFailure(t, "TestSelectedReadyCleanup", "cleanup")
		if !bytes.Contains(out, []byte(`invalid ready PID "broken"`)) ||
			!bytes.Contains(out, []byte("cleanup joined; owned wait completed")) ||
			bytes.Contains(out, []byte("cleanup did not join")) {
			t.Fatalf("readiness-fatal cleanup contract failed:\n%s", out)
		}
		return
	}
	t.Run("readiness-fatal", func(t *testing.T) {
		self, err := os.Executable()
		if err != nil {
			t.Fatal(err)
		}
		ready := filepath.Join(t.TempDir(), "ready")
		ctx, cancel := context.WithCancel(context.Background())
		cmd := exec.CommandContext(ctx, self, "-test.run=^TestSelectedReadyCleanup$")
		cmd.Env = append(os.Environ(), "CAPTUREGIT_STREAM_CHILD=cancel", "CAPTUREGIT_STREAM_READY="+ready)
		if err := cmd.Start(); err != nil {
			cancel()
			t.Fatal(err)
		}
		pid := cmd.Process.Pid // Independent direct-child identity, never parsed or invented.
		finished, ack := make(chan struct{}), make(chan struct{})
		var waitErr error
		go func() {
			<-ctx.Done()
			waitErr = cmd.Wait()
			// An unbuffered acknowledgement makes the cleanup's receive observable.
			// Omitting the join cannot pass merely because the child exits quickly.
			finished <- struct{}{}
			close(ack)
		}()
		// Registered first, this verifier runs AFTER the real cleanup helper. Its
		// rescue path owns only this child and prevents a mutation control orphan.
		t.Cleanup(func() {
			cancel()
			select {
			case <-ack:
			case <-time.After(5 * time.Second):
				t.Error("cleanup did not join owned child")
				select {
				case <-finished:
				case <-time.After(5 * time.Second):
					t.Fatal("owned child rescue did not join")
				}
				<-ack
			}
			if waitErr == nil {
				t.Error("controlled child unexpectedly exited successfully")
			}
			if cmd.ProcessState == nil || cmd.ProcessState.Pid() != pid {
				t.Fatal("owned wait did not return the exact child state", cmd.ProcessState)
			}
			t.Log("cleanup joined; owned wait completed")
		})
		registerStreamCleanup(t, cancel, finished)
		if got := testgit.Ready(t, ready); got != pid {
			t.Fatalf("wrong direct child PID: %d want %d", got, pid)
		}
		if err := os.WriteFile(ready, []byte("broken"), 0600); err != nil {
			t.Fatal(err)
		}
		testgit.Ready(t, ready) // Genuine Fatal/Goexit must still cancel and join the owned wait.
		t.Fatal("malformed publication accepted")
	})
}
