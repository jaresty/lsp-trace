package publication

import (
	"bytes"
	"context"
	"encoding/hex"
	"errors"
)

// StoredObject is an exact lookup reference, not an import credential or quota.
type StoredObject struct {
	ID    string
	Bytes int
}

func (v StoredObject) Valid() bool {
	b, e := hex.DecodeString(v.ID)
	return e == nil && len(b) == 32 && hex.EncodeToString(b) == v.ID && v.Bytes > 0
}
func StoreObject(root *Root, prefix string, raw []byte) (StoredObject, error) {
	return StoreObjectContext(context.Background(), root, prefix, raw)
}

// Objects use the complete no-replace publisher; retired accounting stores
// are rejected by minimal legacy-marker admission.
// Context cancellation can leave an immutable orphan but never a success receipt.
func StoreObjectContext(ctx context.Context, root *Root, prefix string, raw []byte) (StoredObject, error) {
	if err := storageContextError(ctx); err != nil {
		return StoredObject{}, err
	}
	v := StoredObject{DigestForTest(raw)[7:], len(raw)}
	if !v.Valid() {
		return StoredObject{}, errors.New("invalid stored object")
	}
	_, err := PublishObjectFileContext(ctx, root, prefix+v.ID+".json", raw, func(got []byte) error {
		if !bytes.Equal(got, raw) {
			return errors.New("stored object differs")
		}
		return nil
	})
	if err != nil {
		return StoredObject{}, err
	}
	if err := ctx.Err(); err != nil {
		return StoredObject{}, err
	}
	return v, nil
}
func ReadObjectExact(root *Root, prefix string, v StoredObject) ([]byte, error) {
	return ReadObjectExactContext(context.Background(), root, prefix, v)
}
func ReadObjectExactContext(ctx context.Context, root *Root, prefix string, v StoredObject) ([]byte, error) {
	if err := storageContextError(ctx); err != nil {
		return nil, err
	}
	if !v.Valid() {
		return nil, errors.New("invalid stored reference")
	}
	raw, err := ReadObjectFileExactContext(ctx, root, prefix+v.ID+".json", int64(v.Bytes))
	if err != nil || len(raw) != v.Bytes || DigestForTest(raw) != "sha256:"+v.ID {
		return nil, errors.Join(errors.New("stored object unavailable"), err)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return raw, nil
}
func ReadObject(root *Root, prefix string, v StoredObject) ([]byte, error) {
	return ReadObjectContext(context.Background(), root, prefix, v)
}
func ReadObjectContext(ctx context.Context, root *Root, prefix string, v StoredObject) ([]byte, error) {
	return ReadObjectExactContext(ctx, root, prefix, v)
}
