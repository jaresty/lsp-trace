//go:build linux || darwin

package publication

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"runtime"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

var ErrStalePredecessor = errors.New("bound file stale predecessor")
var ErrLockSubstitution = errors.New("bound file CAS lock substitution")
var ErrBoundFileBusy = errors.New("bound file CAS lock busy")

const (
	CASOutcomeNotCommitted                = "NOT_COMMITTED"
	CASOutcomeCommitted                   = "COMMITTED"
	CASOutcomeCommittedVerificationFailed = "COMMITTED_VERIFICATION_FAILED"
)

type BoundFilePredecessor struct {
	Absent     bool
	Selector   string
	Digest     string
	ByteLength uint64
}

type CompareAndReplaceReceipt struct {
	*BoundFileReceipt
	Committed bool
	Outcome   string
}

func DigestForTest(raw []byte) string {
	sum := sha256.Sum256(raw)
	return "sha256:" + hex.EncodeToString(sum[:])
}

func CompareAndReplaceBoundFile(ctx context.Context, root *Root, selector string, predecessor BoundFilePredecessor, raw []byte, verify func([]byte) error) (*CompareAndReplaceReceipt, error) {
	return compareAndReplaceBoundFile(ctx, root, selector, predecessor, raw, verify, nil)
}

// CompareAndReplaceBoundFileWithLockWait bounds contention only, not the CAS
// once admitted. Busy means no replacement was attempted.
func CompareAndReplaceBoundFileWithLockWait(ctx context.Context, root *Root, selector string, predecessor BoundFilePredecessor, raw []byte, verify func([]byte) error, wait time.Duration) (*CompareAndReplaceReceipt, error) {
	if wait <= 0 {
		return nil, errors.New("invalid bound file lock wait")
	}
	return compareAndReplaceBoundFile(ctx, root, selector, predecessor, raw, verify, nil, wait)
}

// CompareAndReplaceBoundFileWithNamespaceLockWait bounds admission to the shared
// mutable parent namespace lock, not synchronous I/O. A zero wait selects only
// caller cancellation. There is no numerical storage-accounting lock.
func CompareAndReplaceBoundFileWithNamespaceLockWait(ctx context.Context, root *Root, selector string, predecessor BoundFilePredecessor, raw []byte, verify func([]byte) error, wait time.Duration) (*CompareAndReplaceReceipt, error) {
	if wait < 0 {
		return nil, errors.New("invalid bound file namespace lock wait")
	}
	return compareAndReplaceBoundFile(ctx, root, selector, predecessor, raw, verify, nil, wait)
}

// readExisting is an invocation-local observation seam; production always reads
// through the held publication root; final revalidation owns the CAS lock.
func compareAndReplaceBoundFile(ctx context.Context, root *Root, selector string, predecessor BoundFilePredecessor, raw []byte, verify func([]byte) error, readExisting func(string, int64) ([]byte, error), lockWait ...time.Duration) (result *CompareAndReplaceReceipt, returnErr error) {
	if runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
		return nil, errors.New("bound file CAS unsupported platform")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if root == nil || raw == nil || verify == nil {
		return nil, errors.New("invalid bound file CAS request")
	}
	if err := RefuseStrictStorage(root); err != nil {
		return nil, err
	}
	if root.ValidatePrivate() != nil {
		return nil, errors.New("invalid bound file CAS request")
	}
	if _, err := capabilityTarget(root, selector); err != nil {
		return nil, err
	}
	if readExisting == nil {
		readExisting = root.ReadSelectorWithAbsence
	}
	// A predecessor already declares its exact length. Do not read a larger
	// replacement merely to discover that its digest/length is stale. Retain
	// the generic ceiling, and use a minimal existence probe for absent/empty.
	readLimit := uint64(1 << 20)
	if predecessor.Absent || predecessor.ByteLength == 0 {
		readLimit = 1
	} else if predecessor.ByteLength < readLimit {
		readLimit = predecessor.ByteLength
	}
	existing, err := readExisting(selector, int64(readLimit))
	if err != nil {
		if !predecessor.Absent || !errors.Is(err, os.ErrNotExist) {
			return &CompareAndReplaceReceipt{}, ErrStalePredecessor
		}
	} else {
		if predecessor.Absent || predecessor.Selector != selector || predecessor.Digest != DigestForTest(existing) || predecessor.ByteLength != uint64(len(existing)) {
			return &CompareAndReplaceReceipt{}, ErrStalePredecessor
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	// The preliminary observation is not authority to replace. Hold the shared
	// mutable namespace lock through staging, final predecessor check and rename.
	unlock, err := root.casLock(ctx, selector, lockWait...)
	if err != nil {
		return nil, err
	}
	defer unlock()
	temp := selector + fmt.Sprintf(".%d.tmp", time.Now().UnixNano())
	receipt, err := publishBoundFileInNamespace(ctx, root, temp, raw, verify, nil)
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return &CompareAndReplaceReceipt{BoundFileReceipt: receipt, Committed: false, Outcome: CASOutcomeNotCommitted}, err
	}
	// Final predecessor validation and rename share the mutable parent lock with
	// RemovePrivateFile/PublishBoundFile. The initial unlocked observation is not
	// replacement authority. Reread actual bytes, not the scheduling seam.
	// BEGIN FINAL_STORAGE_PREDECESSOR_CHECK
	current, currentErr := root.ReadSelectorWithAbsence(selector, int64(readLimit))
	matches := currentErr == nil && !predecessor.Absent && predecessor.Selector == selector &&
		predecessor.ByteLength == uint64(len(current)) && predecessor.Digest == DigestForTest(current) && bytes.Equal(current, existing)
	if predecessor.Absent {
		matches = errors.Is(currentErr, os.ErrNotExist)
	}
	if err := ctx.Err(); err != nil {
		return &CompareAndReplaceReceipt{BoundFileReceipt: receipt, Outcome: CASOutcomeNotCommitted}, err
	}
	if !matches {
		// Keep the published temporary. No replacement or post-rename callback
		// is authorized after a stale predecessor.
		return &CompareAndReplaceReceipt{BoundFileReceipt: receipt, Outcome: CASOutcomeNotCommitted}, ErrStalePredecessor
	}
	// The public predecessor is content-addressed, not inode-addressed. An
	// intervening equal-content inode is safe only after exact length and bytes
	// have been independently revalidated in the final critical section.
	// END FINAL_STORAGE_PREDECESSOR_CHECK
	renameCommitted, directoryStatus, err := renameBoundFileSibling(root, temp, selector)
	if err != nil && !renameCommitted {
		return nil, err
	}
	if renameCommitted && directoryStatus != "" {
		receipt.DirectorySyncStatus = directoryStatus
		receipt.CrashDurability = directoryStatus
	}
	receipt.FinalSelector = selector
	verifyErr := error(nil)
	if got, err := root.ReadSelector(selector, int64(len(raw))+1); err != nil || !bytes.Equal(got, raw) {
		verifyErr = errors.New("bound file CAS final verification failed")
	} else if err := verify(got); err != nil {
		verifyErr = err
	}
	if cerr := ctx.Err(); cerr != nil {
		verifyErr = errors.Join(verifyErr, cerr)
	}
	if verifyErr != nil {
		receipt.VerificationStatus = CASOutcomeCommittedVerificationFailed
		return &CompareAndReplaceReceipt{BoundFileReceipt: receipt, Committed: true, Outcome: CASOutcomeCommittedVerificationFailed}, errors.Join(err, verifyErr)
	}
	return &CompareAndReplaceReceipt{BoundFileReceipt: receipt, Committed: true, Outcome: CASOutcomeCommitted}, err
}

func (r *Root) casLock(ctx context.Context, selector string, lockWait ...time.Duration) (func(), error) {
	parentFD, _, err := boundParentFD(r, selector)
	if err != nil {
		return nil, fmt.Errorf("CAS parent descriptor: %w", err)
	}
	lockFD, err := openStableCASLock(parentFD, r.info)
	if err != nil {
		return nil, errors.Join(fmt.Errorf("CAS lock descriptor: %w", err), closeBoundRootFD(parentFD))
	}
	var waitEnd time.Time
	for {
		if err := ctx.Err(); err != nil {
			_ = unix.Close(lockFD)
			_ = closeBoundRootFD(parentFD)
			return nil, err
		}
		if !waitEnd.IsZero() && !time.Now().Before(waitEnd) {
			_ = unix.Close(lockFD)
			_ = closeBoundRootFD(parentFD)
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			return nil, ErrBoundFileBusy
		}
		if substituted, err := casLockSubstituted(parentFD, lockFD, r.info); err != nil || substituted {
			_ = unix.Close(lockFD)
			_ = closeBoundRootFD(parentFD)
			if err == nil {
				err = ErrLockSubstitution
			}
			return nil, err
		}
		if err := unix.Flock(lockFD, unix.LOCK_EX|unix.LOCK_NB); err == nil {
			if substituted, err := casLockSubstituted(parentFD, lockFD, r.info); err != nil || substituted {
				_ = unix.Flock(lockFD, unix.LOCK_UN)
				_ = unix.Close(lockFD)
				_ = closeBoundRootFD(parentFD)
				if err == nil {
					err = ErrLockSubstitution
				}
				return nil, err
			}
			return func() {
				_, _ = casLockSubstituted(parentFD, lockFD, r.info)
				_ = unix.Flock(lockFD, unix.LOCK_UN)
				_ = unix.Close(lockFD)
				_ = closeBoundRootFD(parentFD)
			}, nil
		} else if !errors.Is(err, unix.EWOULDBLOCK) && !errors.Is(err, unix.EAGAIN) {
			_ = unix.Close(lockFD)
			_ = closeBoundRootFD(parentFD)
			return nil, err
		}
		if waitEnd.IsZero() && len(lockWait) != 0 && lockWait[0] > 0 {
			waitEnd = time.Now().Add(lockWait[0])
		}
		select {
		case <-ctx.Done():
		case <-time.After(time.Millisecond):
		}
	}
}

func renameBoundFileSibling(root *Root, tempSelector, finalSelector string) (bool, string, error) {
	tempFD, tempName, err := boundParentFD(root, tempSelector)
	if err != nil {
		return false, DirectorySyncNotAttemptedPostCommit, err
	}
	defer closeBoundRootFD(tempFD)
	finalFD, finalName, err := boundParentFD(root, finalSelector)
	if err != nil {
		return false, DirectorySyncNotAttemptedPostCommit, err
	}
	defer closeBoundRootFD(finalFD)
	if tempFD != finalFD {
		// Descriptor numbers differ even for the same directory; require stable same parent by fstat.
		var a, b unix.Stat_t
		if unix.Fstat(tempFD, &a) != nil || unix.Fstat(finalFD, &b) != nil || a.Dev != b.Dev || a.Ino != b.Ino {
			return false, DirectorySyncNotAttemptedPostCommit, errors.New("bound file CAS rename requires same pinned parent")
		}
	}
	if err := unix.Renameat(tempFD, tempName, finalFD, finalName); err != nil {
		return false, DirectorySyncNotAttemptedPostCommit, err
	}
	if err := syncBoundDirectory(finalFD); err != nil {
		return true, DirectorySyncFailed, errors.Join(errors.New("bound file CAS committed directory sync failed"), err)
	}
	return true, DirectorySyncComplete, nil
}

func openStableCASLock(parentFD int, rootInfo os.FileInfo) (int, error) {
	// Establish one stable inode, then open an existing winner without another
	// create operation. Never unlink or replace a competing lock.
	fd, err := unix.Openat(parentFD, ".lsp-trace-candidate-publication.lock", unix.O_RDWR|unix.O_CREAT|unix.O_EXCL|unix.O_CLOEXEC|unix.O_NOFOLLOW, 0o600)
	if errors.Is(err, unix.EEXIST) {
		fd, err = unix.Openat(parentFD, ".lsp-trace-candidate-publication.lock", unix.O_RDWR|unix.O_CLOEXEC|unix.O_NOFOLLOW, 0)
	}
	if err != nil {
		return -1, err
	}
	if substituted, err := casLockSubstituted(parentFD, fd, rootInfo); err != nil || substituted {
		_ = unix.Close(fd)
		if err == nil {
			err = ErrLockSubstitution
		}
		return -1, err
	}
	return fd, nil
}

func casLockSubstituted(parentFD, lockFD int, rootInfo os.FileInfo) (bool, error) {
	var path, fd unix.Stat_t
	if err := unix.Fstatat(parentFD, ".lsp-trace-candidate-publication.lock", &path, unix.AT_SYMLINK_NOFOLLOW); err != nil {
		return false, errors.Join(ErrLockSubstitution, err)
	}
	if err := unix.Fstat(lockFD, &fd); err != nil {
		return false, errors.Join(ErrLockSubstitution, err)
	}
	if path.Dev != fd.Dev || path.Ino != fd.Ino {
		return true, nil
	}
	if !validCASLockMetadata(rootInfo, &fd) || !validCASLockMetadata(rootInfo, &path) {
		return false, errors.Join(ErrLockSubstitution, errors.New("unsafe lock metadata"))
	}
	return false, nil
}

func validCASLockMetadata(rootInfo os.FileInfo, st *unix.Stat_t) bool {
	rootStat, ok := rootInfo.Sys().(*syscall.Stat_t)
	if !ok || st == nil {
		return false
	}
	if st.Mode&unix.S_IFMT != unix.S_IFREG || st.Mode&0o022 != 0 || st.Nlink != 1 || st.Size != 0 {
		return false
	}
	return st.Uid == uint32(os.Geteuid()) || st.Uid == rootStat.Uid
}

func maxLen(a, b uint64) uint64 {
	if a > b {
		return a
	}
	return b
}
