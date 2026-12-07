package publication

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

// VerifyPrivateStream opens one immediate child of the pinned private root,
// without following links. Neither the file size nor digest comes from disk.
func VerifyPrivateStream(ctx context.Context, r *Root, name string, size int64, digest string) (err error) {
	if ctx == nil || r == nil || r.ValidatePrivate() != nil || filepath.Base(name) != name || name == "." || name == ".." || size < 1 || size == 1<<63-1 {
		return ErrBoundFilePolicy
	}
	if e := ctx.Err(); e != nil {
		return e
	}
	f, e := openObservedContent(r, name)
	if e != nil {
		return e
	}
	defer func() { err = errors.Join(err, f.Close(), ctx.Err()) }()
	before, e := f.Stat()
	if e != nil || !checkedBoundFileMetadata(r.info, before) || before.Size() != size {
		return ErrBoundFilePolicy
	}
	h := sha256.New()
	n, e := io.CopyBuffer(h, io.LimitReader(contextBoundReader{ctx, f}, size+1), make([]byte, 32<<10))
	after, se := f.Stat()
	if e != nil || se != nil || n != size || !os.SameFile(before, after) || !checkedBoundFileMetadata(r.info, after) || after.Size() != size || fmt.Sprintf("sha256:%x", h.Sum(nil)) != digest {
		return errors.Join(e, se, ErrBoundFilePolicy)
	}
	return nil
}
