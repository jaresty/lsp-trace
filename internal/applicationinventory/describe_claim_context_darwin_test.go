package applicationinventory

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"golang.org/x/sys/unix"
	"lsp-trace/internal/publication"
)

// The lock is owned before the operation starts. The timer merely establishes
// a held interval longer than the former 250ms admission cutoff.
func TestDescribeClaimContextLocks(t *testing.T) {
	for _, lock := range []string{".lsp-trace-candidate-publication.lock", ".storage-quota-v1"} {
		for _, cancelWaiting := range []bool{false, true} {
			name := "release"
			if cancelWaiting {
				name = "cancel"
			}
			t.Run(lock+"/"+name, func(t *testing.T) {
				dir := t.TempDir()
				if err := os.Chmod(dir, 0700); err != nil {
					t.Fatal(err)
				}
				root, err := publication.OpenRoot(dir)
				if err != nil {
					t.Fatal(err)
				}
				defer root.Close()
				if err := publication.ConfigureStorage(context.Background(), root, 1<<24); err != nil {
					t.Fatal(err)
				}
				before, after := []byte("before"), []byte("after")
				if _, err := publication.PublishBoundFile(root, "head.json", before, func([]byte) error { return nil }); err != nil {
					t.Fatal(err)
				}
				f, err := os.OpenFile(filepath.Join(dir, lock), os.O_CREATE|os.O_RDWR, 0600)
				if err != nil {
					t.Fatal(err)
				}
				defer f.Close()
				if err := unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
					t.Fatal(err)
				}
				defer unix.Flock(int(f.Fd()), unix.LOCK_UN)
				ctx, cancel := context.WithCancel(context.Background())
				defer cancel()
				// The handoff must clear an inherited elapsed quota-wait policy too.
				ctx = publication.WithPreparationQuotaLockWait(ctx, 10*time.Millisecond)
				type result struct {
					proof publication.BoundFileCommit
					err   error
				}
				done := make(chan result, 1)
				started := make(chan struct{})
				go func() {
					close(started)
					proof, err := commitDescribeClaim(ctx, root, "head.json", before, after)
					done <- result{proof, err}
				}()
				<-started
				// Test-only watchdog: no product timeout is introduced.
				select {
				case r := <-done:
					t.Fatalf("claim stopped while caller live and lock held: %v", r.err)
				case <-time.After(400 * time.Millisecond):
				}
				if cancelWaiting {
					cancel()
				} else if err := unix.Flock(int(f.Fd()), unix.LOCK_UN); err != nil {
					t.Fatal(err)
				}
				var r result
				select {
				case r = <-done:
				case <-time.After(5 * time.Second):
					t.Fatal("claim did not finish after release/cancel")
				}
				if cancelWaiting {
					if !errors.Is(r.err, context.Canceled) {
						t.Fatalf("cancellation: %v", r.err)
					}
					if _, _, _, _, err := r.proof.Take(context.Background()); err == nil {
						t.Fatal("canceled waiter minted capability")
					}
					got, err := root.ReadSelector("head.json", 100)
					if err != nil || string(got) != string(before) {
						t.Fatalf("canceled waiter changed head: %q %v", got, err)
					}
					return
				}
				if r.err != nil {
					t.Fatal(r.err)
				}
				if _, _, _, got, err := r.proof.Take(context.Background()); err != nil || string(got) != string(after) {
					t.Fatalf("committed capability: %q %v", got, err)
				}
				if _, _, _, _, err := r.proof.Take(context.Background()); err == nil {
					t.Fatal("capability replay allowed")
				}
				if _, err := commitDescribeClaim(context.Background(), root, "head.json", before, []byte("stale")); !errors.Is(err, publication.ErrStalePredecessor) {
					t.Fatalf("stale claim: %v", err)
				}
			})
		}
	}
}
