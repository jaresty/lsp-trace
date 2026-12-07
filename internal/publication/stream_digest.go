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
	return verifyPrivateStream(ctx, r, name, size, digest, nil, nil)
}
func verifyPrivateStream(ctx context.Context, r *Root, name string, size int64, digest string, observed func(os.FileInfo, os.FileInfo) error, capture io.Writer) (err error) {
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
	readLimit := size + 1
	if observed != nil {
		readLimit = size
	} // stamped reads may never consume a byte beyond their paid extent
	var dst io.Writer = h
	if capture != nil {
		dst = io.MultiWriter(h, capture)
	}
	n, e := io.CopyBuffer(dst, io.LimitReader(contextBoundReader{ctx, f}, readLimit), make([]byte, 32<<10))
	after, se := f.Stat()
	if e != nil || se != nil || n != size || !os.SameFile(before, after) || !checkedBoundFileMetadata(r.info, after) || after.Size() != size || fmt.Sprintf("sha256:%x", h.Sum(nil)) != digest {
		return errors.Join(e, se, ErrBoundFilePolicy)
	}
	if observed != nil {
		return observed(before, after)
	}
	return nil
}
