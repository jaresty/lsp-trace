// Package testgit is TEST SUPPORT ONLY. Production packages must not import it.
// It builds fixture-owned standalone executables, never a provider or product.
package testgit

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"
	"time"
)

//go:embed testdata/gitshim.go
var source []byte

// Config selects real forwarding (optionally counted), or a direct blocking
// process that atomically publishes its PID at Ready. These modes are disjoint.
type Config struct{ Git, Counter, Ready string }

// Build returns an isolated directory containing both git and git.exe, without
// selecting an OS. The same native executable bytes serve either lookup name.
func Build(t *testing.T, config Config) string {
	t.Helper()
	if config.Ready == "" {
		if config.Git == "" {
			var err error
			config.Git, err = exec.LookPath("git")
			if err != nil {
				t.Fatal(err)
			}
		}
		var err error
		config.Git, err = filepath.Abs(config.Git)
		if err != nil {
			t.Fatal(err)
		}
	} else if config.Git != "" || config.Counter != "" {
		t.Fatal("blocking fixture must not forward or count Git")
	}
	dir := t.TempDir()
	raw, err := json.Marshal(config)
	if err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string][]byte{"fixture.json": raw, "main.go": source} {
		if err := os.WriteFile(filepath.Join(dir, name), body, 0600); err != nil {
			t.Fatal(err)
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "go", "build", "-o", filepath.Join(dir, "git.exe"), filepath.Join(dir, "main.go"))
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build test-only Git fixture: %v\n%s", err, out)
	}
	raw, err = os.ReadFile(filepath.Join(dir, "git.exe"))
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(dir, "git"), raw, 0700); err != nil {
		t.Fatal(err)
	}
	return dir
}

// Install must be called before concurrent work starts; t.Setenv restores PATH.
func Install(t *testing.T, config Config) string {
	t.Helper()
	dir := Build(t, config)
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return dir
}

// Ready waits for a complete atomic PID publication, never a fixed sleep.
func Ready(t *testing.T, path string) int {
	t.Helper()
	deadline := time.NewTimer(3 * time.Second)
	defer deadline.Stop()
	ticker := time.NewTicker(5 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-deadline.C:
			t.Fatal("controlled Git child did not publish readiness")
		case <-ticker.C:
			raw, err := os.ReadFile(path)
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			if err != nil {
				t.Fatal(err)
			}
			pid, err := strconv.Atoi(string(raw))
			if err != nil || pid <= 0 {
				t.Fatalf("invalid ready PID %q: %v", raw, err)
			}
			return pid
		}
	}
}

// waitObservation records API outcomes, not host identity. Wait succeeding is
// always evidence of an unconsumed process state, and is never accepted.
type waitObservation struct {
	operation string
	err       error
}

func observeWait(pid int) waitObservation {
	p, err := os.FindProcess(pid)
	if err != nil {
		return waitObservation{"find", err}
	}
	defer p.Release()
	state, err := p.Wait()
	if state != nil {
		return waitObservation{"state", nil}
	}
	return waitObservation{"wait", err}
}

func boundedObservation(t *testing.T, pid int) waitObservation {
	t.Helper()
	result := make(chan waitObservation, 1)
	go func() { result <- observeWait(pid) }()
	select {
	case got := <-result:
		return got
	case <-time.After(3 * time.Second):
		t.Fatal("process wait ownership check blocked: child is still alive")
		return waitObservation{}
	}
}

func startControl(t *testing.T) *exec.Cmd {
	t.Helper()
	ready := filepath.Join(t.TempDir(), "ready")
	dir := Build(t, Config{Ready: ready})
	cmd := exec.Command(filepath.Join(dir, "git.exe"))
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
	if pid := Ready(t, ready); pid != cmd.Process.Pid {
		t.Fatal("readiness is not from the direct owned child", pid, cmd.Process.Pid)
	}
	return cmd
}

// AssertWaited compares against a real direct child whose owning Cmd has already
// killed AND waited it. FindProcess/Wait have different documented process models
// across hosts. A known waited control supplies the terminal API outcome without
// OS detection or accepting an arbitrary lookup/permission error. In particular,
// a killed-but-unwaited child must still produce a ProcessState (tested below).
// The target is not opened before cancellation: an extra observer handle could
// itself keep the process object alive on handle-based systems.
func AssertWaited(t *testing.T, pid int) {
	t.Helper()
	control := startControl(t)
	if err := control.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	if err := control.Wait(); err == nil || control.ProcessState == nil {
		t.Fatal("control did not complete its owned kill/wait", err)
	}
	want := boundedObservation(t, control.Process.Pid)
	if want.err == nil {
		t.Fatal("waited control still has consumable process state")
	}
	// Compare the underlying error, not a PID-bearing wrapper or error string.
	terminal := want.err
	for errors.Unwrap(terminal) != nil {
		terminal = errors.Unwrap(terminal)
	}
	got := boundedObservation(t, pid)
	if got.operation != want.operation || !errors.Is(got.err, terminal) {
		t.Fatalf("resolver did not finish owned wait: got %s/%v, waited control %s/%v", got.operation, got.err, want.operation, want.err)
	}
}
