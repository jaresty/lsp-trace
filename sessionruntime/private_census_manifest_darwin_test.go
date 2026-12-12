package sessionruntime

import (
	"context"
	"errors"
	"lsp-trace/internal/publication"
	"os"
	"path/filepath"
	"testing"
)

// Exercises the producer and document reader, not the cursor receipt integration.
func TestFrozenManifestFreshReopen(t *testing.T) {
	dir := t.TempDir()
	if e := os.Chmod(dir, 0700); e != nil {
		t.Fatal(e)
	}
	root, e := publication.OpenRoot(dir)
	if e != nil {
		t.Fatal(e)
	}
	writer := &censusDocumentWriter{root: root}
	var anchor FrozenDocumentManifest
	testFolderGroupedLocation(t, 2, writer, nil, false, func(m *FrozenDocumentManifest) {
		if m == nil {
			t.Fatal("missing owner manifest")
		}
		anchor = *m
	})
	if len(writer.originals) != 1 || len(writer.bindings) < 2 {
		t.Fatal("expected repeated shared document")
	}
	if e = root.Close(); e != nil {
		t.Fatal(e)
	}
	root, e = publication.OpenRoot(dir)
	if e != nil {
		t.Fatal(e)
	}
	defer root.Close()
	var cost uint64
	ctx := context.Background()
	if e = anchor.Verify(ctx, root, func(n uint64) error { cost += n; return nil }); e != nil {
		t.Fatal(e)
	}
	if cost == 0 {
		t.Fatal("unfunded success")
	}
	budget := cost - 1
	short := errors.New("short")
	if e = anchor.Verify(ctx, root, func(n uint64) error {
		if n > budget {
			return short
		}
		budget -= n
		return nil
	}); !errors.Is(e, short) {
		t.Fatalf("short: %v", e)
	}
	for key := range writer.originals {
		if e = os.Remove(filepath.Join(dir, censusPageName(key, 1))); e != nil {
			t.Fatal(e)
		}
	}
	if e = anchor.Verify(ctx, root, func(uint64) error { return nil }); e == nil {
		t.Fatal("missing page accepted")
	}
	t.Logf("references=%d originals=1 read-work=%d; one-unit-short and missing page rejected", len(writer.bindings), cost)
}
