//go:build darwin || linux

package publication

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestReviewerOperationLock(t *testing.T) {
	root, _, _, _ := recoveryCompletionFixture(t)
	run := strings.Repeat("a", 64)
	resolved, resolveErr := filepath.EvalSymlinks(root.Path())
	t.Logf("fixture canonical=%v resolution_error=%v", resolved == root.Path(), resolveErr)
	lock, err := LockReviewerOperation(context.Background(), root, run)
	if err != nil {
		t.Fatal(err)
	}
	other, err := LockReviewerOperation(context.Background(), root, run)
	if !errors.Is(err, ErrBoundFileBusy) || other != nil {
		t.Fatal("P4 same run not excluded", err)
	}
	other, err = LockReviewerOperation(context.Background(), root, strings.Repeat("b", 64))
	if err != nil {
		t.Fatal("P4 unrelated run blocked", err)
	}
	if err = other.Close(); err != nil {
		t.Fatal(err)
	}
	// Ordinary CAS takes a different lock and must not deadlock under this lock.
	if err = prepareTimedCompletion(context.Background(), root, "nested-candidate", []byte("binding")); err != nil {
		t.Fatal("P4 nested CAS failed", err)
	}
	if err = lock.Close(); err != nil {
		t.Fatal(err)
	}
	again, err := LockReviewerOperation(context.Background(), root, run)
	if err != nil {
		t.Fatal(err)
	}
	if err = again.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestReviewerOperationLockProcess(t *testing.T) {
	if dir := os.Getenv("REVIEWER_LOCK_TEST_ROOT"); dir != "" {
		root, err := OpenRoot(dir)
		if err != nil {
			t.Fatal(err)
		}
		defer root.Close()
		lock, err := LockReviewerOperation(context.Background(), root, strings.Repeat("a", 64))
		if lock != nil {
			lock.Close()
		}
		if !errors.Is(err, ErrBoundFileBusy) {
			t.Fatal("P4 process exclusion missing", err)
		}
		return
	}
	root, _, _, _ := recoveryCompletionFixture(t)
	lock, err := LockReviewerOperation(context.Background(), root, strings.Repeat("a", 64))
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Close()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(exe, "-test.run=^TestReviewerOperationLockProcess$", "-test.count=1")
	cmd.Env = append(os.Environ(), "REVIEWER_LOCK_TEST_ROOT="+root.Path())
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("P4 child exclusion: %v %s", err, output)
	}
}

func TestReviewerOperationLockSubstitution(t *testing.T) {
	for _, kind := range []string{"replace", "symlink", "hardlink", "mode", "root"} {
		t.Run(kind, func(t *testing.T) {
			root, _, _, _ := recoveryCompletionFixture(t)
			lock, err := LockReviewerOperation(context.Background(), root, strings.Repeat("a", 64))
			if err != nil {
				t.Fatal(err)
			}
			defer lock.Close()
			name := filepath.Join(root.Path(), lock.name)
			switch kind {
			case "replace":
				if err = os.Rename(name, name+".old"); err == nil {
					err = os.WriteFile(name, nil, 0600)
				}
			case "symlink":
				if err = os.Rename(name, name+".old"); err == nil {
					err = os.Symlink(name+".old", name)
				}
			case "hardlink":
				err = os.Link(name, name+".other")
			case "mode":
				err = os.Chmod(name, 0644)
			case "root":
				if err = os.Rename(root.Path(), root.Path()+".old"); err == nil {
					err = os.Mkdir(root.Path(), 0700)
				}
				t.Cleanup(func() { os.RemoveAll(root.Path() + ".old") })
			}
			if err != nil {
				t.Fatal(err)
			}
			if lock.Validate() == nil {
				t.Fatal("P4 substitution accepted", kind)
			}
		})
	}
}
