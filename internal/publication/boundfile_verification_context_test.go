package publication

import (
	"bytes"
	"context"
	"errors"
	"io"
	"testing"
)

type installedReadFunc func([]byte) (int, error)

func (f installedReadFunc) Read(p []byte) (int, error) { return f(p) }

func TestStoredObjectPublicationVerificationCancellationDuringRead(t *testing.T) {
	_, root := checkedReadRoot(t)
	// Observe the actual ordinary object descriptor read.
	if _, err := PublishObjectFileContext(context.Background(), root, "keep", []byte("borrowed-root-live"), func([]byte) error { return nil }); err != nil {
		t.Fatal(err)
	}
	raw := bytes.Repeat([]byte("x"), 65537)
	expected := StoredObject{DigestForTest(raw)[7:], len(raw)}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	reads, readBytes := 0, 0
	saved := testHookObjectReader
	testHookObjectReader = func(r io.Reader) io.Reader {
		return installedReadFunc(func(p []byte) (int, error) {
			reads++
			// A real descriptor read, bounded to one byte. No wall-clock race or
			// syscall preemption: cancellation occurs on return from this chunk.
			if len(p) > 1 {
				p = p[:1]
			}
			n, err := r.Read(p)
			readBytes += n
			cancel()
			return n, err
		})
	}
	t.Cleanup(func() { testHookObjectReader = saved })
	got, err := StoreObjectContext(ctx, root, "chunk-", raw)
	testHookObjectReader = saved
	if reads != 1 || readBytes != 1 {
		t.Errorf("installed read boundary: reads=%d bytes=%d, want 1/1", reads, readBytes)
	}
	if !errors.Is(err, context.Canceled) || got.Valid() {
		t.Errorf("cancelled verification returned ref=%+v err=%v", got, err)
	}
	observed, err := ReadObject(root, "chunk-", expected)
	if err != nil || !bytes.Equal(observed, raw) {
		t.Fatal("committed bytes not retained", err)
	}
	checkedReadRootLive(t, root)
}
