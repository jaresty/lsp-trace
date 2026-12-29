package structure

import (
	"bytes"
	"context"
	"lsp-trace/internal/publication"
	"testing"
)

func TestStrictRetainedDetail(t *testing.T) {
	root, err := publication.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	ctx := context.Background()
	source := []byte(`{"controlled":1}`)
	id, err := RetainDetail(ctx, source, root)
	if err != nil {
		t.Fatal(err)
	}
	restored, err := ReadDetail(ctx, id, root)
	if err != nil || !bytes.Equal(restored, source) {
		t.Fatal("detail roundtrip", err)
	}
	raw, err := publication.ReadObjectExactContext(ctx, root, DetailPrefix, id)
	if err != nil {
		t.Fatal(err)
	}
	for name, bad := range map[string][]byte{"noncanonical": append([]byte(" "), raw...), "duplicate": bytes.Replace(raw, []byte(`"Version":`), []byte(`"Version":"duplicate","Version":`), 1), "unknown": append([]byte(`{"Unknown":true,`), raw[1:]...)} {
		t.Run(name, func(t *testing.T) {
			other, err := publication.StoreObjectContext(ctx, root, DetailPrefix, bad)
			if err != nil {
				t.Fatal(err)
			}
			if _, err = ReadDetail(ctx, other, root); err == nil {
				t.Fatal("non-strict detail admitted")
			}
		})
	}
	wrong := id
	wrong.Bytes++
	if _, err = ReadDetail(ctx, wrong, root); err == nil {
		t.Fatal("wrong exact length admitted")
	}
}
