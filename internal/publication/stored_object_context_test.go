package publication

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
)

// Both installed readback and identical retry read the actual common descriptor.
func TestStoredObjectContextCancellationDuringVerification(t *testing.T) {
	for _, existing := range []bool{false, true} {
		t.Run(map[bool]string{false: "installed-readback", true: "existing-object"}[existing], func(t *testing.T) {
			_, root := checkedReadRoot(t)
			if _, err := PublishObjectFileContext(context.Background(), root, "keep", []byte("borrowed-root-live"), func([]byte) error { return nil }); err != nil {
				t.Fatal(err)
			}
			raw := bytes.Repeat([]byte("x"), 65537)
			expected := StoredObject{DigestForTest(raw)[7:], len(raw)}
			var before os.FileInfo
			name := filepath.Join(root.Path(), "ctx-"+expected.ID+".json")
			if existing {
				if _, err := StoreObject(root, "ctx-", raw); err != nil {
					t.Fatal(err)
				}
				var err error
				before, err = os.Stat(name)
				if err != nil {
					t.Fatal(err)
				}
			}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			reads, readBytes := 0, 0
			saved := testHookObjectReader
			testHookObjectReader = func(r io.Reader) io.Reader {
				return installedReadFunc(func(p []byte) (int, error) {
					reads++
					if len(p) > 1 {
						p = p[:1]
					}
					n, e := r.Read(p)
					readBytes += n
					cancel()
					return n, e
				})
			}
			defer func() { testHookObjectReader = saved }()
			got, err := StoreObjectContext(ctx, root, "ctx-", raw)
			testHookObjectReader = saved
			if reads != 1 || readBytes != 1 || !errors.Is(err, context.Canceled) || got.Valid() {
				t.Fatalf("real bounded cancellation reads=%d bytes=%d ref=%+v err=%v", reads, readBytes, got, err)
			}
			observed, err := ReadObject(root, "ctx-", expected)
			if err != nil || !bytes.Equal(observed, raw) {
				t.Fatal("existing/installed bytes damaged", err)
			}
			if existing {
				after, err := os.Stat(name)
				if err != nil || !os.SameFile(before, after) {
					t.Fatal("retry replaced existing object", err)
				}
			}
			checkedReadRootLive(t, root)
		})
	}
}

func TestStoredObjectContextLateCancellationAndIntegrity(t *testing.T) {
	dir, root := checkedReadRoot(t)
	raw := []byte("stored config")
	expected := StoredObject{DigestForTest(raw)[7:], len(raw)}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	saved, savedReader := testHookObjectFile, testHookObjectReader
	testHookObjectFile = func(stage string) error {
		if stage == "after-link" {
			cancel()
		}
		return nil
	}
	reads := 0
	testHookObjectReader = func(r io.Reader) io.Reader {
		return installedReadFunc(func(p []byte) (int, error) { reads++; return r.Read(p) })
	}
	defer func() { testHookObjectFile = saved; testHookObjectReader = savedReader }()
	got, err := StoreObjectContext(ctx, root, "late-", raw)
	testHookObjectFile = saved
	testHookObjectReader = savedReader
	if reads != 0 {
		t.Errorf("installed reads after cancellation = %d, want 0", reads)
	}
	if !errors.Is(err, context.Canceled) || got.Valid() {
		t.Fatal("late cancellation reported success", got, err)
	}
	if _, err = ReadObject(root, "late-", expected); err != nil {
		t.Fatal("committed object removed", err)
	}
	path := filepath.Join(dir, "late-"+expected.ID+".json")
	if err = os.Chmod(path, 0644); err != nil {
		t.Fatal(err)
	}
	// Readable ordinary modes are supported; identity/content still bind.
	if got, err = StoreObjectContext(context.Background(), root, "late-", raw); err != nil || got != expected {
		t.Fatal("ordinary readable mode rejected", got, err)
	}
	corrupt := bytes.Repeat([]byte("z"), len(raw))
	if err = os.WriteFile(path, corrupt, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = StoreObjectContext(context.Background(), root, "late-", raw); !errors.Is(err, ErrObjectFileContent) {
		t.Fatal("corrupt object accepted or misclassified", err)
	}
	after, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(after, corrupt) {
		t.Fatal("no-replace contract lost", err)
	}
}
