package publication

import (
	"bytes"
	"context"
	"errors"
	"math"
	"os"
	"path/filepath"
	"testing"
)

func TestReadVerifiedBoundFileNoQuotaCancellation(t *testing.T) {
	dir, root := checkedReadRoot(t)
	checkedReadPublish(t, root, "keep", []byte("borrowed-root-live"))
	f, err := os.Open(filepath.Join(dir, "keep"))
	if err != nil {
		t.Fatal(err)
	}
	before, err := f.Stat()
	if err != nil {
		_ = f.Close()
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	closeErr := errors.New("controlled close failure")
	data := &cancelReadFile{File: f, cancel: cancel, closeErr: closeErr}
	handles := boundFileReadHandles{data: data}
	got, err := handles.readModeContext(ctx, root.info, before, before.Size(), true)
	if !errors.Is(err, context.Canceled) || !errors.Is(err, closeErr) || got != nil || data.reads != 1 || data.closes != 1 {
		t.Fatal("exact read lost cancellation/cleanup", err, data.reads, data.closes)
	}
	checkedReadRootLive(t, root)
}

func TestReadVerifiedBoundFileNoQuotaExact(t *testing.T) {
	_, root := checkedReadRoot(t)
	raw := []byte("tiny exact object")
	ref, err := StoreObjectContext(context.Background(), root, "exact-", raw)
	if err != nil {
		t.Fatal(err)
	}
	got, err := ReadObjectExactContext(context.Background(), root, "exact-", ref)
	if err != nil || !bytes.Equal(got, raw) {
		t.Fatal("exact object roundtrip", err)
	}
	name := "exact-" + ref.ID + ".json"
	for _, length := range []int64{int64(len(raw) + 1), int64(len(raw) - 1), 0} {
		if _, err = ReadVerifiedBoundFileExactContext(context.Background(), root, name, length); !errors.Is(err, ErrBoundFileLength) {
			t.Fatal("length mismatch", length, err)
		}
	}
	if _, err = ReadVerifiedBoundFileChecked(root, name, 1); !errors.Is(err, ErrBoundFileLimit) {
		t.Fatal("bounded reader changed", err)
	}
	if _, err = ReadVerifiedBoundFileChecked(root, name, 0); !errors.Is(err, ErrBoundFilePolicy) {
		t.Fatal("legacy bound policy changed", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err = ReadObjectExactContext(ctx, root, "exact-", ref); !errors.Is(err, context.Canceled) {
		t.Fatal("cancellation lost", err)
	}
	checkedReadPublish(t, root, "empty", []byte{})
	if got, err = ReadVerifiedBoundFileExactContext(context.Background(), root, "empty", 0); err != nil || len(got) != 0 {
		t.Fatal("empty exact read", err)
	}
	if validBoundPublicationSize(uint64(^uint(0)>>1)) || validBoundPublicationSize(math.MaxInt64) || validBoundPublicationSize(math.MaxUint64) || !validBoundPublicationSize(1) {
		t.Fatal("publication lookahead arithmetic")
	}
	if validBoundReadSize(-1, true) || validBoundReadSize(math.MaxInt64, false) {
		t.Fatal("size conversion guard")
	}
	if !validBoundReadSize(int64(^uint(0)>>1), true) {
		t.Fatal("exact mode retained lookahead overflow restriction")
	}
}
