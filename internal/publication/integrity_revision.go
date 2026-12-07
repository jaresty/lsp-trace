//go:build darwin || linux

package publication

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"io"
	"os"
	"path/filepath"
	"syscall"
)

// A change detector, never a content digest or execution capability. Excludes
// atime (reads can change it). Include ctime to detect in-place rewrites even
// if length and mtime were restored. Fingerprints are ordered by the caller.
func revision(info os.FileInfo) ([32]byte, error) {
	s, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return [32]byte{}, ErrBoundFilePolicy
	}
	sec, nsec := statChangeTime(s)
	var b [48]byte
	for i, v := range []uint64{uint64(s.Dev), uint64(s.Ino), uint64(info.Size()), uint64(info.Mode()), uint64(sec), uint64(nsec)} {
		binary.BigEndian.PutUint64(b[8*i:], v)
	}
	return sha256.Sum256(b[:]), nil
}
func VerifyPrivateStreamRevision(ctx context.Context, r *Root, name string, size int64, digest string) ([32]byte, error) {
	return verifiedRevision(ctx, r, name, size, digest, nil)
}

// VisitVerifiedPage exposes one bounded extent only after exact-content,
// revision, close and cancellation checks on the same file descriptor.
func VisitVerifiedPage(ctx context.Context, r *Root, name string, size int64, digest string, visit func([]byte) error) ([32]byte, error) {
	if size <= 0 || size > 4<<20 || visit == nil {
		return [32]byte{}, ErrBoundFilePolicy
	}
	var b bytes.Buffer
	b.Grow(int(size))
	rev, e := verifiedRevision(ctx, r, name, size, digest, &b)
	if e != nil {
		return [32]byte{}, e
	}
	return rev, visit(b.Bytes())
}
func verifiedRevision(ctx context.Context, r *Root, name string, size int64, digest string, capture io.Writer) ([32]byte, error) {
	var rev [32]byte
	err := verifyPrivateStream(ctx, r, name, size, digest, func(a, b os.FileInfo) error {
		before, e := revision(a)
		if e != nil {
			return e
		}
		rev, e = revision(b)
		if e != nil || before != rev {
			return ErrBoundFilePolicy
		}
		return nil
	}, capture)
	if err != nil {
		return [32]byte{}, err
	}
	return rev, nil
}
func currentPrivateInfo(ctx context.Context, r *Root, name string) (os.FileInfo, error) {
	if ctx == nil || ctx.Err() != nil || r == nil || r.ValidatePrivate() != nil || name == "." || name == ".." || filepath.Base(name) != name {
		return nil, ErrBoundFilePolicy
	}
	return r.handle.Lstat(name)
}
func PrivateFileRevision(ctx context.Context, r *Root, name string) ([32]byte, error) {
	i, e := currentPrivateInfo(ctx, r, name)
	if e != nil || !checkedBoundFileMetadata(r.info, i) {
		return [32]byte{}, ErrBoundFilePolicy
	}
	return revision(i)
}
func PrivateChildRevision(ctx context.Context, r *Root, name string, child *Root) ([32]byte, error) {
	i, e := currentPrivateInfo(ctx, r, name)
	if e != nil || child == nil || !i.IsDir() || !os.SameFile(i, child.info) {
		return [32]byte{}, ErrBoundFilePolicy
	}
	return revision(i)
}
