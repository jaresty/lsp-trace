package capturegit

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"lsp-trace/internal/testgit"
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

func TestReadScopeActiveCancellation(t *testing.T) {
	for _, mode := range []string{"lookup", "close", "origin"} {
		t.Run(mode, func(t *testing.T) { testReadScopeActiveCancellation(t, mode) })
	}
}

func testReadScopeActiveCancellation(t *testing.T, mode string) {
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
	ready := filepath.Join(t.TempDir(), "ready")
	testgit.Install(t, testgit.Config{Ready: ready})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	result := make(chan error, 1)
	go func() { _, err := scope.Resolve(ctx, r, source); result <- err }()
	pid := testgit.Ready(t, ready)
	ticker := time.NewTicker(5 * time.Millisecond)
	defer ticker.Stop()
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
	// The original exec.Cmd path must already have finished its owned wait.
	// Compare against a truly waited control, not merely a terminated process.
	testgit.AssertWaited(t, pid)
	scope.mu.Lock()
	defer scope.mu.Unlock()
	if scope.stats.Retained != 0 || scope.entries != nil || scope.payloads != nil || !scope.closed {
		t.Fatal("canceled scope retained bytes or maps")
	}
}
