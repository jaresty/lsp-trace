//go:build darwin || linux

package publication

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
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
	})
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
