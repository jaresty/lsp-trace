package structure

import (
	"bytes"
	"context"
	"lsp-trace/internal/publication"
	"lsp-trace/internal/readablejson"
)

// RetainDetail stores exact readable numerical detail in the existing store.
// Retention alone makes no mathematical or original-input validation claim.
func RetainDetail(ctx context.Context, raw []byte, root *publication.Root) (publication.StoredObject, error) {
	encoded, err := readablejson.Build(ctx, raw)
	if err != nil {
		return publication.StoredObject{}, err
	}
	return publication.StoreObjectContext(ctx, root, DetailPrefix, canonical(detail{Version, encoded}))
}
func ReadDetail(ctx context.Context, id publication.StoredObject, root *publication.Root) ([]byte, error) {
	raw, err := publication.ReadObjectExactContext(ctx, root, DetailPrefix, id)
	if err != nil {
		return nil, err
	}
	var d detail
	if err = strict(raw, &d); err != nil {
		return nil, err
	}
	if d.Version != Version || !bytes.Equal(raw, canonical(d)) {
		return nil, ErrInvalid
	}
	return readablejson.Restore(ctx, d.Structure)
}
