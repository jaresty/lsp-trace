package sourceobject

import (
	"bytes"
	"context"
	"errors"
	"lsp-trace/internal/publication"
	"os"
	"path/filepath"
	"testing"
)

func TestOrdinaryPortableSourceAndMetadata(t *testing.T) {
	ctx := context.Background()
	r, e := publication.OpenRoot(t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	defer r.Close()
	store, e := NewUnbounded(r)
	if e != nil {
		t.Fatal(e)
	}
	for _, raw := range [][]byte{{}, bytes.Repeat([]byte("s"), 128<<10+1)} {
		id, e := store.PublishContext(ctx, raw)
		if e != nil {
			t.Fatal(e)
		}
		second, e := store.PublishContext(ctx, raw)
		if e != nil || second != id {
			t.Fatal(e)
		}
		reopened, e := publication.OpenRoot(r.Path())
		if e != nil {
			t.Fatal(e)
		}
		reader, e := NewUnbounded(reopened)
		if e != nil {
			t.Fatal(e)
		}
		got, e := reader.GetContext(ctx, id)
		if e != nil || !bytes.Equal(got.Bytes, raw) {
			t.Fatal(e)
		}
		bounded, e := New(reopened, 1)
		if e != nil {
			t.Fatal(e)
		}
		if len(raw) > 1 {
			if _, e = bounded.GetContext(ctx, id); !IsCode(e, CodeLimit) {
				t.Fatal("read limit", e)
			}
			if _, e = bounded.PublishContext(ctx, raw); !IsCode(e, CodeLimit) {
				t.Fatal("write limit", e)
			}
		}
		if e = reopened.Close(); e != nil {
			t.Fatal(e)
		}
	}
	metadata := []byte(`{"source":"exact-v1"}`)
	ref, e := publication.StoreObjectContext(ctx, r, "metadata-", metadata)
	if e != nil {
		t.Fatal(e)
	}
	raw, e := publication.ReadObjectExactContext(ctx, r, "metadata-", ref)
	if e != nil || !bytes.Equal(raw, metadata) {
		t.Fatal(e)
	}
	// Bounded and unbounded selected reads both honor caller cancellation;
	// no global reader/accounting lock is part of the ordinary object contract.
	id, e := store.PublishContext(ctx, []byte("x"))
	if e != nil {
		t.Fatal(e)
	}
	for _, bounded := range []bool{false, true} {
		reader := store
		if bounded {
			reader, e = New(r, 1)
			if e != nil {
				t.Fatal(e)
			}
		}
		canceled, cancel := context.WithCancel(ctx)
		cancel()
		_, e = reader.GetContext(canceled, id)
		if !errors.Is(e, context.Canceled) {
			t.Fatal("contextless ordinary read", e)
		}
	}
	// Existing source v1 flat object names and envelopes are unchanged.
	stored, e := os.ReadFile(filepath.Join(r.Path(), selector(id)))
	if e != nil || !bytes.Equal(stored, encode([]byte("x"))) {
		t.Fatal("source envelope changed", e)
	}
}
