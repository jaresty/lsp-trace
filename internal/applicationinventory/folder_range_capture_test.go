//go:build darwin || linux

package applicationinventory

import (
	"bytes"
	"context"

	"errors"
	"fmt"
	"lsp-trace/internal/publication"
	"lsp-trace/sessionruntime"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// Kill at the real absent-CAS/readback boundary. Do not inject failure into
// acquisition, forge a completed transfer or retry it with a new ordinal.
func TestRangeTransferKilledClaim(t *testing.T) {
	run := strings.Repeat("a", 64)
	name := fmt.Sprintf("folder-range-%s-000000", run)
	dir := os.Getenv("RANGE_CLAIM_CHILD")
	if dir != "" {
		root, e := publication.OpenRoot(dir)
		if e != nil {
			t.Fatal(e)
		}
		defer root.Close()
		end := time.Now().Add(time.Minute)
		c := FolderRangeCapture{Root: root, Deadline: end}
		_, _, _, e = c.beginRange(context.Background(), 0, run, "plan", "observation", 32768, 0, end, "empty")
		if e != nil {
			t.Fatal("claim failed", e)
		}
		_ = syscall.Kill(os.Getpid(), syscall.SIGKILL)
		t.Fatal("kill returned")
	}
	dir = t.TempDir()
	if e := os.Chmod(dir, 0700); e != nil {
		t.Fatal(e)
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestRangeTransferKilledClaim$")
	cmd.Env = append(os.Environ(), "RANGE_CLAIM_CHILD="+dir)
	out, e := cmd.CombinedOutput()
	var x *exec.ExitError
	if !errors.As(e, &x) || x.Sys().(syscall.WaitStatus).Signal() != syscall.SIGKILL {
		t.Fatalf("not killed after claim: %q %v", out, e)
	}
	root, e := publication.OpenRoot(dir)
	if e != nil {
		t.Fatal(e)
	}
	defer root.Close()
	before, e := publication.ReadVerifiedBoundFileChecked(root, name, 1024)
	if e != nil {
		t.Fatal(e)
	}
	end := time.Now().Add(time.Minute)
	ctx, cancel := context.WithDeadline(context.Background(), end)
	defer cancel()
	capt := FolderRangeCapture{Root: root, Deadline: end}
	if _, e = capt.Transfer(ctx, 0, run, "plan", "observation", sessionruntime.PrivateDiscoveryOwnedMethods{}); !errors.Is(e, ErrRangeCaptureSpent) {
		t.Fatal("fresh writer replayed bound claim", e)
	}
	after, e := publication.ReadVerifiedBoundFileChecked(root, name, 1024)
	if e != nil || !bytes.Equal(before, after) {
		t.Fatal("spent claim changed", e)
	}
	for _, glob := range []string{"folder-range-receipt-*", "inventory-run-*", "inventory-output-*"} {
		paths, e := filepath.Glob(filepath.Join(dir, glob))
		if e != nil || len(paths) != 0 {
			t.Fatal("published incomplete range", paths, e)
		}
	}
}
func TestRangeTransferExplicitLimits(t *testing.T) {
	dir := t.TempDir()
	if e := os.Chmod(dir, 0700); e != nil {
		t.Fatal(e)
	}
	root, e := publication.OpenRoot(dir)
	if e != nil {
		t.Fatal(e)
	}
	defer root.Close()
	end := time.Now().Add(time.Minute)
	ctx, cancel := context.WithDeadline(context.Background(), end)
	defer cancel()
	run := strings.Repeat("b", 64)
	owner := sessionruntime.PrivateDiscoveryOwnedMethods{}
	c := FolderRangeCapture{Root: root, Deadline: end, ByteLimit: 32767}
	if _, e = c.Transfer(ctx, 0, run, "p", "o", owner); e == nil {
		t.Fatal("one-short range admitted")
	}
	name := fmt.Sprintf("folder-range-%s-%06d", run, 0)
	if _, e = os.Stat(filepath.Join(dir, name)); !os.IsNotExist(e) {
		t.Fatal("refusal committed", e)
	}
	c = FolderRangeCapture{Root: root, Deadline: end, ByteLimit: 32768, PacketLimit: 1}
	ref, e := c.Transfer(ctx, 0, run, "p", "o", owner)
	if e != nil || ref.Used != 32768 {
		t.Fatal("exact range refused", e)
	}
	dup := FolderRangeCapture{Root: root, Deadline: end}
	if _, e = dup.Transfer(ctx, 0, run, "p", "o", owner); !errors.Is(e, ErrRangeCaptureSpent) {
		t.Fatal("duplicate range admitted", e)
	}
	if _, e = c.Transfer(ctx, 1, run, "p", "o2", owner); e == nil {
		t.Fatal("extended paid prefix")
	}
	if _, e = os.Stat(filepath.Join(dir, fmt.Sprintf("folder-range-%s-%06d", run, 1))); !os.IsNotExist(e) {
		t.Fatal("refusal committed second claim", e)
	}
}
