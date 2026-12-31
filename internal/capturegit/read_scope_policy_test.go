package capturegit

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

// These are compatibility examples beyond the superseded proposal, not new
// resource thresholds or a large-capacity/stress qualification.
func TestReadScopePriorPolicyCompatibility(t *testing.T) {
	t.Run("source-over-16MiB", func(t *testing.T) {
		dir, _, _ := fixture(t)
		ctx := context.Background()
		body := bytes.Repeat([]byte("x"), (16<<20)+1)
		if err := os.WriteFile(filepath.Join(dir, "a.go"), body, 0600); err != nil {
			t.Fatal(err)
		}
		fixtureGit(t, dir, "add", "a.go")
		fixtureGit(t, dir, "commit", "-qm", "larger valid source")
		observed, err := Observe(ctx, dir)
		if err != nil {
			t.Fatal(err)
		}
		r := *observed.Repository
		source := Source{Path: "a.go", Mode: "100644", Blob: fixtureGit(t, dir, "rev-parse", "HEAD:a.go"), Digest: Digest(body), ByteLength: uint64(len(body))}
		ordinary, err := Resolve(ctx, r, source)
		if err != nil {
			t.Fatal("ordinary integrity baseline", err)
		}
		scope := NewReadScope(ctx)
		defer scope.Close()
		got, err := scope.Resolve(ctx, r, source)
		if err != nil || !bytes.Equal(got, ordinary) {
			t.Fatal("valid source acquired a new size policy", err)
		}
		wrong := source
		wrong.ByteLength++
		_, baselineErr := Resolve(ctx, r, wrong)
		_, scopedErr := scope.Resolve(ctx, r, wrong)
		if baselineErr == nil || scopedErr == nil || baselineErr.Error() != scopedErr.Error() {
			t.Fatal("pre-existing length integrity changed", baselineErr, scopedErr)
		}
		t.Logf("FORMER_POLICY source_bytes=%d accepted=true peak_logical=%d", len(got), scope.Stats().PeakRetained)
		scope.Close()
		if scope.Stats().Retained != 0 {
			t.Fatal("large-source release")
		}
	})
	t.Run("more-than-4096-requests", func(t *testing.T) {
		_, r, source := fixture(t)
		ctx := context.Background()
		scope := NewReadScope(ctx)
		defer scope.Close()
		for i := 0; i < 4100; i++ {
			if _, err := scope.Resolve(ctx, r, source); err != nil {
				t.Fatal("request quota remains", i, err)
			}
		}
		if scope.Stats().Misses != 1 || scope.Stats().Hits != 4099 {
			t.Fatal(scope.Stats())
		}
		t.Logf("FORMER_POLICY requests=%d accepted=true retained=%d", scope.Stats().Requests, scope.Stats().Retained)
	})
	t.Run("metadata-and-auxiliary-over-1MiB", func(t *testing.T) {
		_, r, source := fixture(t)
		ctx := context.Background()
		config := filepath.Join(r.CommonDir, "config")
		original, err := os.ReadFile(config)
		if err != nil {
			t.Fatal(err)
		}
		content := append(original, []byte("\n[lifetime]\n label = "+strings.Repeat("x", (1<<20)+1)+"\n")...)
		if err = os.WriteFile(config, content, 0600); err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(filepath.Join(r.CommonDir, "objects", "info", "alternates"), bytes.Repeat([]byte(" "), (1<<20)+1), 0600); err != nil {
			t.Fatal(err)
		}
		ordinary, err := Resolve(ctx, r, source)
		if err != nil {
			t.Fatal("ordinary metadata baseline", err)
		}
		scope := NewReadScope(ctx)
		defer scope.Close()
		got, err := scope.Resolve(ctx, r, source)
		if err != nil || !bytes.Equal(got, ordinary) {
			t.Fatal("metadata acquired a new policy", err)
		}
	})
}

func TestReadScopeConcurrent(t *testing.T) {
	_, r, source := fixture(t)
	ctx := context.Background()
	scope := NewReadScope(ctx)
	defer scope.Close()
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := scope.Resolve(ctx, r, source); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if scope.Stats().Misses != 1 || scope.Stats().Hits != 7 {
		t.Fatal("duplicate concurrent verification", scope.Stats())
	}
}

func TestReadScopeCancelChild(t *testing.T) {
	if os.Getenv("LSP_READ_SCOPE_CHILD") == "" {
		return
	}
	ready := os.Getenv("LSP_READ_SCOPE_READY")
	if err := os.WriteFile(ready+".tmp", []byte(strconv.Itoa(os.Getpid())), 0600); err != nil {
		os.Exit(2)
	}
	// Publish the complete PID atomically; polling must not observe a partial file.
	if err := os.Rename(ready+".tmp", ready); err != nil {
		os.Exit(2)
	}
	time.Sleep(10 * time.Second)
	os.Exit(0)
}
func TestReadScopeActiveCancellation(t *testing.T) {
	for _, mode := range []string{"lookup", "close", "origin"} {
		t.Run(mode, func(t *testing.T) { testReadScopeActiveCancellation(t, mode) })
	}
}

func testReadScopeActiveCancellation(t *testing.T, mode string) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX temporary process fixture")
	}
	_, r, source := fixture(t)
	origin, cancelOrigin := context.WithCancel(context.Background())
	defer cancelOrigin()
	scope := NewReadScope(origin)
	defer scope.Close()
	// Start with real retained bytes so cleanup assertions are not vacuous.
	if _, err := scope.Resolve(context.Background(), r, source); err != nil {
		t.Fatal(err)
	}
	if scope.Stats().Retained == 0 || len(scope.entries) == 0 || len(scope.payloads) == 0 {
		t.Fatal("fixture did not retain verified bytes")
	}
	// A different complete binding must miss and enter the controlled Git child.
	source.ByteLength++
	dir := t.TempDir()
	ready := filepath.Join(dir, "ready")
	quote := func(s string) string { return "'" + strings.ReplaceAll(s, "'", "'\\''") + "'" }
	script := "#!/bin/sh\nexec " + quote(os.Args[0]) + " -test.run='^TestReadScopeCancelChild$'\n"
	if err := os.WriteFile(filepath.Join(dir, "git"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("LSP_READ_SCOPE_CHILD", "1")
	t.Setenv("LSP_READ_SCOPE_READY", ready)
	if _, err := exec.LookPath("git"); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	result := make(chan error, 1)
	go func() { _, err := scope.Resolve(ctx, r, source); result <- err }()
	deadline := time.After(3 * time.Second)
	ticker := time.NewTicker(5 * time.Millisecond)
	defer ticker.Stop()
	var pid int
wait:
	for {
		select {
		case <-deadline:
			t.Fatal("controlled child did not start")
		case <-ticker.C:
			raw, err := os.ReadFile(ready)
			if err == nil {
				pid, err = strconv.Atoi(string(raw))
				if err != nil {
					t.Fatal(err)
				}
				break wait
			}
		}
	}
	closed := make(chan struct{})
	switch mode {
	case "lookup":
		cancel()
	case "close":
		go func() { scope.Close(); close(closed) }()
	case "origin":
		cancelOrigin()
	}
	select {
	case err := <-result:
		if !errors.Is(err, context.Canceled) {
			t.Fatal("active cancellation", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("ordinary command cancellation did not return")
	}
	if mode != "lookup" && ctx.Err() != nil {
		t.Fatal("lookup context must remain live", ctx.Err())
	}
	if mode == "origin" {
		// Observe the origin callback's cleanup before an explicit Close can mask it.
		deadline := time.After(3 * time.Second)
		for {
			scope.mu.Lock()
			done := scope.closed
			cleared := scope.stats.Retained == 0 && scope.entries == nil && scope.payloads == nil
			scope.mu.Unlock()
			if done {
				if !cleared {
					t.Fatal("origin callback closed without clearing retention")
				}
				break
			}
			select {
			case <-deadline:
				t.Fatal("origin cancellation did not close the scope")
			case <-ticker.C:
			}
		}
	}
	if mode != "close" {
		go func() { scope.Close(); close(closed) }()
	}
	select {
	case <-closed:
	case <-time.After(3 * time.Second):
		t.Fatal("Close did not return promptly")
	}
	// The original exec.Cmd path must already have waited/reaped the direct child.
	process, err := os.FindProcess(pid)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = process.Wait(); !errors.Is(err, syscall.ECHILD) {
		t.Fatal("resolver did not reap its child", err)
	}
	scope.mu.Lock()
	defer scope.mu.Unlock()
	if scope.stats.Retained != 0 || scope.entries != nil || scope.payloads != nil || !scope.closed {
		t.Fatal("canceled scope retained bytes or maps")
	}
}
