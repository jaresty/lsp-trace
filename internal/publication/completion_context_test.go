//go:build darwin || linux

package publication

import (
	"context"
	"os"
	"testing"
	"time"
)

func TestUntimedCompletionContextReadback(t *testing.T) {
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	root, err := OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	binding := []byte("exact preparation")
	if err := PublishUntimedCompletionWithLockWait(context.Background(), root, "prep", binding, 0); err != nil {
		t.Fatal(err)
	}
	if err := VerifyCompletionContext(context.Background(), root, "prep", binding, time.Time{}); err != nil {
		t.Fatal(err)
	}
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	if err := VerifyCompletionContext(canceled, nil, "prep", binding, time.Time{}); err == nil {
		t.Fatal("canceled read entered storage")
	}
	if err := VerifyCompletionContext(context.Background(), root, "prep", []byte("foreign"), time.Time{}); err == nil {
		t.Fatal("foreign binding accepted")
	}
	if err := VerifyCompletionContext(context.Background(), root, "prep", binding, time.Now().Add(time.Hour)); err == nil {
		t.Fatal("untimed receipt reinterpreted as timed")
	}
}
