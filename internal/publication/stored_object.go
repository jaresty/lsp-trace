package publication

import (
	"bytes"
	"context"
	"encoding/hex"
	"errors"
)

// StoredObject is a lookup reference inside an application-owned Root, not an
// import credential. The caller reserves bounded read/validation costs first.
type StoredObject struct {
	ID    string
	Bytes int
}

func (v StoredObject) Valid() bool {
	b, e := hex.DecodeString(v.ID)
	return e == nil && len(b) == 32 && hex.EncodeToString(b) == v.ID && v.Bytes > 0
}
func StoreObject(root *Root, prefix string, raw []byte) (StoredObject, error) {
	v := StoredObject{DigestForTest(raw)[7:], len(raw)}
	if !v.Valid() {
		return StoredObject{}, errors.New("invalid stored object")
	}
	name := prefix + v.ID + ".json"
	if got, e := ReadVerifiedBoundFileChecked(root, name, int64(v.Bytes)); e == nil && bytes.Equal(got, raw) {
		return v, nil
	}
	r, e := PublishBoundFile(root, name, raw, func(got []byte) error {
		if !bytes.Equal(got, raw) {
			return errors.New("stored object differs")
		}
		return nil
	})
	if e != nil || r == nil || !r.NamespaceAtomic || r.VerificationStatus != "VERIFIED" || r.DirectorySyncStatus != DirectorySyncComplete || r.CloseStatus != CloseComplete {
		return StoredObject{}, errors.Join(errors.New("stored object unverified"), e)
	}
	got, e := ReadObject(root, prefix, v)
	if e != nil || !bytes.Equal(got, raw) {
		return StoredObject{}, errors.New("stored object readback differs")
	}
	return v, nil
}

// StoreObjectContext preserves exact-root, atomic no-replace publication while
// checking cancellation at operation boundaries and during verified readback.
// Cancellation after installation does not remove the installed object and is
// not proof that publication had no effects. OS syscalls are not preemptible.
func StoreObjectContext(ctx context.Context, root *Root, prefix string, raw []byte) (out StoredObject, err error) {
	if ctx == nil {
		return StoredObject{}, ErrBoundFilePolicy
	}
	if err := ctx.Err(); err != nil {
		return StoredObject{}, err
	}
	defer func() {
		if e := ctx.Err(); e != nil {
			out = StoredObject{}
			err = errors.Join(err, e)
		}
	}()
	v := StoredObject{DigestForTest(raw)[7:], len(raw)}
	if !v.Valid() {
		return StoredObject{}, errors.New("invalid stored object")
	}
	name := prefix + v.ID + ".json"
	got, e := ReadVerifiedBoundFileCheckedContext(ctx, root, name, int64(v.Bytes))
	if ctx.Err() != nil || errors.Is(e, context.Canceled) || errors.Is(e, context.DeadlineExceeded) {
		return StoredObject{}, errors.Join(e, ctx.Err())
	}
	if e == nil && bytes.Equal(got, raw) {
		return v, nil
	}
	if e := ctx.Err(); e != nil {
		return StoredObject{}, e
	}
	r, e := publishBoundFileWithContext(ctx, root, name, raw, func(got []byte) error {
		if e := ctx.Err(); e != nil {
			return e
		}
		if !bytes.Equal(got, raw) {
			return errors.New("stored object differs")
		}
		return ctx.Err()
	}, nil)
	if e != nil || r == nil || !r.NamespaceAtomic || r.VerificationStatus != "VERIFIED" || r.DirectorySyncStatus != DirectorySyncComplete || r.CloseStatus != CloseComplete {
		return StoredObject{}, errors.Join(errors.New("stored object unverified"), e, ctx.Err())
	}
	if e := ctx.Err(); e != nil {
		return StoredObject{}, e
	}
	got, e = ReadObjectContext(ctx, root, prefix, v)
	if e != nil || !bytes.Equal(got, raw) {
		return StoredObject{}, errors.Join(errors.New("stored object readback differs"), e)
	}
	return v, nil
}

// ReadObjectExact uses the declared length solely as an integrity requirement;
// it selects no application quota. Existing bounded readers are unchanged.
func ReadObjectExact(root *Root, prefix string, v StoredObject) ([]byte, error) {
	return ReadObjectExactContext(context.Background(), root, prefix, v)
}
func ReadObjectExactContext(ctx context.Context, root *Root, prefix string, v StoredObject) ([]byte, error) {
	if !v.Valid() {
		return nil, errors.New("invalid stored reference")
	}
	raw, e := ReadVerifiedBoundFileExactContext(ctx, root, prefix+v.ID+".json", int64(v.Bytes))
	if e != nil || len(raw) != v.Bytes || DigestForTest(raw) != "sha256:"+v.ID {
		return nil, errors.Join(errors.New("stored object unavailable"), e)
	}
	return raw, nil
}

func ReadObject(root *Root, prefix string, v StoredObject) ([]byte, error) {
	return ReadObjectContext(context.Background(), root, prefix, v)
}

// ReadObjectContext preserves the stored-object contract and additionally
// checks cancellation between verified stream reads. Callers still fund and
// bound the reference before calling; StoredObject.Valid is not a size policy.
func ReadObjectContext(ctx context.Context, root *Root, prefix string, v StoredObject) ([]byte, error) {
	if !v.Valid() {
		return nil, errors.New("invalid stored reference")
	}
	raw, e := ReadVerifiedBoundFileCheckedContext(ctx, root, prefix+v.ID+".json", int64(v.Bytes))
	if e != nil || len(raw) != v.Bytes || DigestForTest(raw) != "sha256:"+v.ID {
		return nil, errors.Join(errors.New("stored object unavailable"), e)
	}
	return raw, nil
}
