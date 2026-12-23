package sourceobject

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"lsp-trace/internal/publication"
)

func TestOrdinarySourceEnvelopeAndContext(t *testing.T) {
	dir := t.TempDir()
	if e := os.Chmod(dir, 0755); e != nil {
		t.Fatal(e)
	}
	root, e := publication.OpenRoot(dir)
	if e != nil {
		t.Fatal(e)
	}
	defer root.Close()
	store, e := NewUnbounded(root)
	if e != nil {
		t.Fatalf("ASSERT_ORDINARY_ROOT: %v", e)
	}
	for _, raw := range [][]byte{{}, []byte("nonempty source")} {
		id, e := store.PublishContext(context.Background(), raw)
		if e != nil {
			t.Fatal(e)
		}
		wire, e := os.ReadFile(filepath.Join(dir, selector(id)))
		if e != nil || !bytes.Equal(wire, encode(raw)) {
			t.Fatal("v1 envelope changed", e)
		}
		if e = os.Chmod(filepath.Join(dir, selector(id)), 0644); e != nil {
			t.Fatal(e)
		}
		got, e := store.GetContext(context.Background(), id)
		if e != nil || !bytes.Equal(got.Bytes, raw) || got.Identity != identity(raw) {
			t.Fatal("exact identity", e)
		}
		retry, e := store.PublishContext(context.Background(), raw)
		if e != nil || retry != id {
			t.Fatal("same content", e)
		}
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		if _, e = store.GetContext(ctx, id); !errors.Is(e, context.Canceled) {
			t.Fatal("read cancellation", e)
		}
		if _, e = store.PublishContext(ctx, raw); !errors.Is(e, context.Canceled) {
			t.Fatal("publish cancellation", e)
		}
	}
	bounded, e := New(root, 1)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = bounded.Publish([]byte("too long")); !IsCode(e, CodeLimit) {
		t.Fatal("limit lost", e)
	}
	if _, e = store.GetContext(nil, identity(nil)); !IsCode(e, CodePolicy) {
		t.Fatal("nil context", e)
	}
}
