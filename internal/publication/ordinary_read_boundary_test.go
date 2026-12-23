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

func TestRetiredMarkerRemainsRefusedAfterMarkerLoss(t *testing.T) {
	r := ordinaryObjectRoot(t)
	marker := filepath.Join(r.Path(), legacyStorageLedgerName)
	if e := os.WriteFile(marker, []byte("retired"), 0600); e != nil {
		t.Fatal(e)
	}
	if _, e := StoreObject(r, "x-", []byte("x")); !errors.Is(e, ErrStoragePolicy) {
		t.Fatal(e)
	}
	// Test-only removal proves that remembered admission cannot downgrade. This is
	// not an operator recovery procedure and production never removes the marker.
	if e := os.Remove(marker); e != nil {
		t.Fatal(e)
	}
	if _, e := StoreObject(r, "x-", []byte("x")); !errors.Is(e, ErrStoragePolicy) {
		t.Fatal("remembered marker downgraded", e)
	}
	entries, e := os.ReadDir(r.Path())
	if e != nil || len(entries) != 0 {
		t.Fatal("refusal changed files", e)
	}
}

func TestOrdinaryBoundedReadRealCancellation(t *testing.T) {
	r := ordinaryObjectRoot(t)
	raw := bytes.Repeat([]byte("x"), 65537)
	if _, e := PublishObjectFileContext(context.Background(), r, "body", raw, func([]byte) error { return nil }); e != nil {
		t.Fatal(e)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	reads, count := 0, 0
	prior := testHookObjectReader
	defer func() { testHookObjectReader = prior }()
	testHookObjectReader = func(reader io.Reader) io.Reader {
		return installedReadFunc(func(p []byte) (int, error) {
			reads++
			if len(p) > 1 {
				p = p[:1]
			}
			n, e := reader.Read(p)
			count += n
			cancel()
			return n, e
		})
	}
	got, e := ReadObjectFileContext(ctx, r, "body", int64(len(raw)), int64(len(raw)))
	testHookObjectReader = prior
	if got != nil || !errors.Is(e, context.Canceled) || reads != 1 || count != 1 {
		t.Fatal("bounded descriptor cancellation", len(got), e, reads, count)
	}
	if _, e = ReadObjectFileContext(context.Background(), r, "body", int64(len(raw)), 1); !errors.Is(e, ErrBoundFileLimit) {
		t.Fatal("explicit read limit lost", e)
	}
}
