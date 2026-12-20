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
var ErrBoundFileQuotaBusy = errors.New("bound file namespace quota lock busy")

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

// CompareAndReplaceBoundFileWithNamespaceLockWait bounds CAS admission and,
// independently, the quota lock for the final namespace replacement. Neither
// bound covers storage scans, other quota acquisitions, or synchronous I/O.
// A zero wait uses caller cancellation only for both lock acquisitions.
func CompareAndReplaceBoundFileWithNamespaceLockWait(ctx context.Context, root *Root, selector string, predecessor BoundFilePredecessor, raw []byte, verify func([]byte) error, wait time.Duration) (*CompareAndReplaceReceipt, error) {
	if wait < 0 {
		return nil, errors.New("invalid bound file namespace lock wait")
	}
	return compareAndReplaceBoundFile(ctx, root, selector, predecessor, raw, verify, nil, wait, wait)
}

// readExisting is an invocation-local observation seam; production always reads
// through the held publication root while owning its existing CAS lock.
func compareAndReplaceBoundFile(ctx context.Context, root *Root, selector string, predecessor BoundFilePredecessor, raw []byte, verify func([]byte) error, readExisting func(string, int64) ([]byte, error), lockWait ...time.Duration) (result *CompareAndReplaceReceipt, returnErr error) {
	if runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
		return nil, errors.New("bound file CAS unsupported platform")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if root == nil || raw == nil || verify == nil || root.ValidatePrivate() != nil {
		return nil, errors.New("invalid bound file CAS request")
	}
	if _, err := capabilityTarget(root, selector); err != nil {
		return nil, err
	}
	var namespaceWait time.Duration
	namespaceLockSelected := len(lockWait) == 2
	if namespaceLockSelected {
		namespaceWait = lockWait[1]
		lockWait = lockWait[:1]
	}
	unlock, err := root.casLock(ctx, selector, lockWait...)
	if err != nil {
		return nil, err
	}
	defer unlock()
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
	if err := retainStorageRetirement(ctx, root, uint64(len(existing))); err != nil {
		return nil, err
	}
	temp := selector + fmt.Sprintf(".%d.tmp", time.Now().UnixNano())
	if ctx.Value(preparationQuotaLockWaitKey{}) != nil {
		defer boundFileQuotaFixture(root, selector, "claim-staging-quota-busy")()
	}
	receipt, err := publishBoundFileWithContext(ctx, root, temp, raw, verify, nil)
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return &CompareAndReplaceReceipt{BoundFileReceipt: receipt, Committed: false, Outcome: CASOutcomeNotCommitted}, err
	}
	// Serialize namespace reduction with quota scans too: a scanner must not
	// mistake a concurrently renamed owned temporary for an unknown IO failure.
	if namespaceLockSelected {
		defer boundFileQuotaFixture(root, selector, "owner-link-quota-busy")()
	}
	if wait := preparationQuotaLockWait(ctx); wait > 0 {
		namespaceWait = wait
	}
	namespace, err := reserveStorage(ctx, root, 0, namespaceWait)
	if err != nil {
		return nil, err
	}
	defer func() {
		if qe := namespace.Complete(returnErr == nil); qe != nil {
			returnErr = errors.Join(returnErr, qe)
		}
	}()
	// Final predecessor validation belongs to the same storage critical section
	// as rename. The earlier CAS-lock observation does not exclude cooperating
	// RemovePrivateFile/PublishBoundFile writers. Never use the scheduling seam
	// here: reread actual current bytes through the bounded pinned-root reader.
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
		// Keep both the published temporary and the conservative retirement
		// reservation. No cleanup/refund or post-rename callback is authorized.
		return &CompareAndReplaceReceipt{BoundFileReceipt: receipt, Outcome: CASOutcomeNotCommitted}, ErrStalePredecessor
	}
	// The public predecessor is content-addressed, not inode-addressed. An
	// intervening equal-content inode is safe: its verified actual length is
	// exactly the retirement amount already reserved by this invocation.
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
		return nil, err
	}
	lockFD, err := openStableCASLock(parentFD, r.info)
	if err != nil {
		_ = closeBoundRootFD(parentFD)
		return nil, err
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
	fd, err := unix.Openat(parentFD, ".lsp-trace-candidate-publication.lock", unix.O_RDWR|unix.O_CREAT|unix.O_CLOEXEC|unix.O_NOFOLLOW, 0o600)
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
