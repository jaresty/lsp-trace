//go:build darwin || linux

package publication

import (
	"context"
	"encoding/hex"
	"errors"
	"golang.org/x/sys/unix"
	"os"
	"path/filepath"
)

// ReviewerOperationLock is independent of the parent-wide CAS lock: callers may
// perform ordinary bound-file CAS while holding it. The lock file is never
// removed. Old binaries do not honor it; it is not proof of legacy quiescence.
type ReviewerOperationLock struct {
	root       *Root
	parent, fd int
	name       string
	closed     bool
}

func LockReviewerOperation(ctx context.Context, root *Root, run string) (*ReviewerOperationLock, error) {
	raw, err := hex.DecodeString(run)
	if ctx == nil || ctx.Err() != nil || root == nil || len(raw) != 32 || err != nil || hex.EncodeToString(raw) != run || root.ValidatePrivate() != nil {
		return nil, ErrBoundFileBusy
	}
	name := ".inventory-review-operation-" + run + ".lock"
	parent, _, err := boundParentFD(root, name)
	if err != nil {
		return nil, err
	}
	fd, err := unix.Openat(parent, name, unix.O_RDWR|unix.O_CREAT|unix.O_CLOEXEC|unix.O_NOFOLLOW, 0600)
	if err != nil {
		unix.Close(parent)
		return nil, err
	}
	lock := &ReviewerOperationLock{root: root, parent: parent, fd: fd, name: name}
	if err = lock.Validate(); err == nil {
		err = unix.Flock(fd, unix.LOCK_EX|unix.LOCK_NB)
	}
	if err == nil {
		err = lock.Validate()
	}
	if err != nil {
		_ = lock.Close()
		if errors.Is(err, unix.EWOULDBLOCK) || errors.Is(err, unix.EAGAIN) {
			return nil, ErrBoundFileBusy
		}
		return nil, err
	}
	return lock, nil
}

func (lock *ReviewerOperationLock) Validate() error {
	if lock == nil || lock.closed || lock.root.ValidatePrivate() != nil {
		return ErrLockSubstitution
	}
	// Publication uses an application-derived pathname. Refuse if it no longer
	// denotes this exact pinned root or if any ancestor has become an alias.
	resolved, err := filepath.EvalSymlinks(lock.root.path)
	if err != nil || resolved != lock.root.path {
		return ErrLockSubstitution
	}
	info, err := os.Lstat(lock.root.path)
	if err != nil || !os.SameFile(info, lock.root.info) {
		return ErrLockSubstitution
	}
	var path, fd unix.Stat_t
	if unix.Fstatat(lock.parent, lock.name, &path, unix.AT_SYMLINK_NOFOLLOW) != nil || unix.Fstat(lock.fd, &fd) != nil || path.Dev != fd.Dev || path.Ino != fd.Ino || !validCASLockMetadata(lock.root.info, &path) || !validCASLockMetadata(lock.root.info, &fd) || path.Mode&0777 != 0600 {
		return ErrLockSubstitution
	}
	return nil
}

func (lock *ReviewerOperationLock) Close() error {
	if lock == nil || lock.closed {
		return nil
	}
	err := lock.Validate()
	lock.closed = true
	return errors.Join(err, unix.Flock(lock.fd, unix.LOCK_UN), unix.Close(lock.fd), unix.Close(lock.parent))
}
