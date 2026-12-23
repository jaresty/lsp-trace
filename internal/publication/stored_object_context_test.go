package publication

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

type storedVerificationContext struct {
	context.Context
	cancel context.CancelFunc
	checks int
	fired  bool
}

func (c *storedVerificationContext) Err() error {
	if err := c.Context.Err(); err != nil {
		return err
	}
	var pcs [48]uintptr
	n := runtime.Callers(2, pcs[:])
	frames := runtime.CallersFrames(pcs[:n])
	for {
		f, more := frames.Next()
		if strings.Contains(f.Function, ".contextBoundReader.Read") {
			c.checks++
			if c.checks == 2 {
				c.fired = true
				c.cancel()
				return c.Context.Err()
			}
			break
		}
		if !more {
			break
		}
	}
	return nil
}

// Configured stores retain the legacy verified-reader and receipt contract.
func TestStoredObjectContextCancellationDuringVerification(t *testing.T) {
	for _, existing := range []bool{false, true} {
		t.Run(map[bool]string{false: "installed-readback", true: "existing-object"}[existing], func(t *testing.T) {
			_, root := checkedReadRoot(t)
			if err := ConfigureStorage(context.Background(), root, DefaultStorageBytes); err != nil {
				t.Fatal(err)
			}
			checkedReadPublish(t, root, "keep", []byte("borrowed-root-live"))
			raw := bytes.Repeat([]byte("x"), 65537)
			expected := StoredObject{DigestForTest(raw)[7:], len(raw)}
			if existing {
				if _, err := StoreObject(root, "ctx-", raw); err != nil {
					t.Fatal(err)
				}
			}
			published := 0
			saved := testHookBoundFileBeforePublish
			testHookBoundFileBeforePublish = func() { published++ }
			t.Cleanup(func() { testHookBoundFileBeforePublish = saved })
			parent, cancel := context.WithCancel(context.Background())
			defer cancel()
			ctx := &storedVerificationContext{Context: parent, cancel: cancel}
			got, err := StoreObjectContext(ctx, root, "ctx-", raw)
			if !ctx.fired || !errors.Is(err, context.Canceled) || got.Valid() {
				t.Fatalf("verification cancellation lost: fired=%v ref=%+v err=%v", ctx.fired, got, err)
			}
			if existing && published != 0 {
				t.Fatal("cancelled read fell through to publication")
			}
			observed, err := ReadObject(root, "ctx-", expected)
			if err != nil || !bytes.Equal(observed, raw) {
				t.Fatal("existing/installed bytes damaged", err)
			}
			checkedReadRootLive(t, root)
		})
	}
}

func TestStoredObjectContextLateCancellationAndIntegrity(t *testing.T) {
	dir, root := checkedReadRoot(t)
	if err := ConfigureStorage(context.Background(), root, DefaultStorageBytes); err != nil {
		t.Fatal(err)
	}
	raw := []byte("stored config")
	expected := StoredObject{DigestForTest(raw)[7:], len(raw)}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	saved := testHookBoundFileAfterPublish
	testHookBoundFileAfterPublish = cancel
	t.Cleanup(func() { testHookBoundFileAfterPublish = saved })
	reads := 0
	savedReader := testHookBoundFileVerificationReader
	testHookBoundFileVerificationReader = func(r io.Reader) io.Reader {
		return installedReadFunc(func(p []byte) (int, error) {
			reads++
			return r.Read(p)
		})
	}
	t.Cleanup(func() { testHookBoundFileVerificationReader = savedReader })
	got, err := StoreObjectContext(ctx, root, "late-", raw)
	if reads != 0 {
		t.Errorf("installed reads after cancellation = %d, want 0", reads)
	}
	if !errors.Is(err, context.Canceled) || got.Valid() {
		t.Fatal("late cancellation reported success", got, err)
	}
	testHookBoundFileAfterPublish = saved
	if _, err = ReadObject(root, "late-", expected); err != nil {
		t.Fatal("committed object removed", err)
	}
	path := filepath.Join(dir, "late-"+expected.ID+".json")
	if err = os.Chmod(path, 0644); err != nil {
		t.Fatal(err)
	}
	if _, err = StoreObjectContext(context.Background(), root, "late-", raw); err == nil {
		t.Fatal("unsafe permission accepted")
	}
	if err = os.Chmod(path, 0600); err != nil {
		t.Fatal(err)
	}
	corrupt := bytes.Repeat([]byte("z"), len(raw))
	if err = os.WriteFile(path, corrupt, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = StoreObjectContext(context.Background(), root, "late-", raw); err == nil {
		t.Fatal("corrupt object accepted")
	}
	after, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(after, corrupt) {
		t.Fatal("no-replace contract lost", err)
	}
}
