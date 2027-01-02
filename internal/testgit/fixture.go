// Package testgit is TEST SUPPORT ONLY. Production packages must not import it.
// It builds fixture-owned standalone executables, never a provider or product.
package testgit

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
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
	pid, err := readyPID(path, os.ReadFile, deadline.C, ticker.C)
	if err != nil {
		t.Fatal(err)
	}
	return pid
}

// readyPID shares Ready's polling logic with deterministic tests. The caller
// owns a single deadline and ticker; read errors never restart either clock.
func readyPID(path string, read func(string) ([]byte, error), deadline, ticks <-chan time.Time) (int, error) {
	var lastErr error
	for {
		select {
		case <-deadline:
			if lastErr != nil {
				return 0, fmt.Errorf("controlled Git child did not publish readiness at %q: last read error: %w", path, lastErr)
			}
			return 0, fmt.Errorf("controlled Git child did not publish readiness at %q: no read completed", path)
		case <-ticks:
			raw, err := read(path)
			if err != nil {
				lastErr = err
				continue
			}
			pid, err := strconv.Atoi(string(raw))
			if err != nil || pid <= 0 {
				return 0, fmt.Errorf("invalid ready PID %q: %v", raw, err)
			}
			return pid, nil
		}
	}
}
