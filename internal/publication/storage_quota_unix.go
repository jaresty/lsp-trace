//go:build darwin || linux

package publication

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime/trace"
	"sync"
	"time"

	"golang.org/x/sys/unix"
)

// One fixed inode is both flock owner and checksummed persistent reservation
// record. A torn update is unavailable, never interpreted as zero debt. Neither
// process death nor an empty directory scan authorizes refund of prior debt.
type storageReservationState struct {
	mu       sync.Mutex
	root     *Root
	file     *os.File
	record   storageRecord
	upper    uint64
	ctx      context.Context
	finished bool
}

func storageLock(ctx context.Context, f *os.File) error {
	if ctx == nil {
		return ErrStorageIntegrity
	}
	for {
		if err := ctx.Err(); err != nil {
			return errors.Join(ErrStorageIntegrity, err)
		}
		e := unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB)
		if e == nil {
			return nil
		}
		if e != unix.EWOULDBLOCK && e != unix.EAGAIN {
			return e
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Millisecond):
		}
	}
}
func (s *storageReservationState) close() error {
	return errors.Join(unix.Flock(int(s.file.Fd()), unix.LOCK_UN), s.file.Close(), s.root.Close())
}
func storageDecode(f *os.File) (storageRecord, error) {
	var r storageRecord
	info, e := f.Stat()
	if e != nil || info.Size() != storageLedgerBytes {
		return r, ErrStorageIntegrity
	}
	b := make([]byte, storageLedgerBytes)
	if _, e = f.ReadAt(b, 0); e != nil {
		return r, e
	}
	payload := bytes.TrimRight(b[64:], "\x00")
	sum := sha256.Sum256(payload)
	if string(b[:64]) != hex.EncodeToString(sum[:]) {
		return r, ErrStorageIntegrity
	}
	d := json.NewDecoder(bytes.NewReader(payload))
	d.DisallowUnknownFields()
	if d.Decode(&r) != nil || r.Schema != "lsp-trace.storage-content-quota.v1" || r.Limit < 128<<10 || r.Limit > 1<<50 || r.Retired > r.Debt {
		return r, ErrStorageIntegrity
	}
	return r, nil
}
func storageEncode(s *storageReservationState) error {
	if err := storageIdentity(s); err != nil {
		return err
	}
	payload, e := json.Marshal(s.record)
	if e != nil || len(payload) > storageLedgerBytes-64 {
		return ErrStorageIntegrity
	}
	b := make([]byte, storageLedgerBytes)
	sum := sha256.Sum256(payload)
	copy(b, hex.EncodeToString(sum[:]))
	copy(b[64:], payload)
	n, e := s.file.WriteAt(b, 0)
	if n != len(b) {
		e = errors.Join(e, io.ErrShortWrite)
	}
	return errors.Join(e, s.file.Sync())
}
func storageOpen(ctx context.Context, path string, wait ...time.Duration) (*storageReservationState, error) {
	root, e := OpenRoot(path)
	if e != nil {
		return nil, e
	}
	if e = root.ValidatePrivate(); e != nil {
		root.Close()
		return nil, e
	}
	fd, e := unix.Openat(int(root.file.Fd()), storageLedgerName, unix.O_RDWR|unix.O_NOFOLLOW|unix.O_CLOEXEC|unix.O_NONBLOCK, 0)
	if e != nil {
		root.Close()
		return nil, e
	}
	s := &storageReservationState{root: root, file: os.NewFile(uintptr(fd), storageLedgerName)}
	var st unix.Stat_t
	if unix.Fstat(fd, &st) != nil || st.Mode&unix.S_IFMT != unix.S_IFREG || st.Mode&0777 != 0600 || st.Nlink != 1 || st.Uid != uint32(os.Geteuid()) {
		s.close()
		return nil, ErrStorageIntegrity
	}
	lockCtx := ctx
	cancel := func() {}
	if len(wait) == 1 && wait[0] > 0 && ctx != nil {
		lockCtx, cancel = context.WithTimeoutCause(ctx, wait[0], ErrBoundFileQuotaBusy)
	}
	e = storageLock(lockCtx, s.file)
	var cause error
	if lockCtx != nil {
		cause = context.Cause(lockCtx)
	}
	cancel()
	if e != nil {
		s.close()
		if cause == ErrBoundFileQuotaBusy && ctx.Err() == nil && errors.Is(e, context.DeadlineExceeded) {
			return nil, ErrBoundFileQuotaBusy
		}
		return nil, e
	}
	if e = storageIdentity(s); e != nil {
		return nil, errors.Join(e, s.close())
	}
	s.record, e = storageDecode(s.file)
	if e != nil {
		s.close()
		return nil, e
	}
	return s, nil
}

// Recheck the named ledger after waiting for flock and before updates. A replaced
// inode must never become a second independent lock owner for this operation.
func storageIdentity(s *storageReservationState) error {
	if s.root == nil || s.root.ValidatePrivate() != nil {
		return ErrStorageIntegrity
	}
	namedRoot, err := os.Lstat(s.root.path)
	if err != nil || !os.SameFile(namedRoot, s.root.info) {
		return errors.Join(ErrStorageIntegrity, err)
	}
	var held, named unix.Stat_t
	if err := unix.Fstat(int(s.file.Fd()), &held); err != nil {
		return errors.Join(ErrStorageIntegrity, err)
	}
	if err := unix.Fstatat(int(s.root.file.Fd()), storageLedgerName, &named, unix.AT_SYMLINK_NOFOLLOW); err != nil {
		return errors.Join(ErrStorageIntegrity, err)
	}
	if held.Dev != named.Dev || held.Ino != named.Ino || held.Mode&unix.S_IFMT != unix.S_IFREG || held.Mode&0777 != 0600 || held.Nlink != 1 || held.Uid != uint32(os.Geteuid()) {
		return ErrStorageIntegrity
	}
	return nil
}

// Discovery checks canonical ancestry before legacy fallback. Stable ancestor
// aliases share the configured ledger; configured writes require the current
// names to match the pinned directory. Genuinely unconfigured roots retain the
// legacy descriptor-only contract, including pathname replacement.
func storageFind(root *Root) (string, error) {
	if root == nil {
		return "", ErrStorageIntegrity
	}
	p, e := filepath.EvalSymlinks(root.path)
	if e != nil {
		return "", errors.Join(ErrStorageIntegrity, e)
	}
	if !root.storageExpected && !storageNamespaceExpected(root.path) && !storageNamespaceExpected(p) {
		return "", nil
	}
	if root.ValidatePrivate() != nil {
		return "", ErrStorageIntegrity
	}
	info, e := os.Lstat(root.path)
	if e != nil || !os.SameFile(info, root.info) {
		return "", ErrStorageIntegrity
	}
	canonicalInfo, e := os.Lstat(p)
	if e != nil || !os.SameFile(canonicalInfo, root.info) {
		return "", ErrStorageIntegrity
	}
	for {
		_, e = os.Lstat(filepath.Join(p, storageLedgerName))
		if e == nil {
			return p, nil
		}
		if !os.IsNotExist(e) {
			return "", e
		}
		if canonicalFinalComponent(filepath.Base(p)) == StorageDirectoryName {
			return "", ErrStorageIntegrity
		}
		parent := filepath.Dir(p)
		if parent == p {
			return "", ErrStorageIntegrity
		}
		p = parent
	}
}

// scanStorage uses descriptor-relative no-follow traversal and bounded batches.
// It reads metadata only, not arbitrary orphan bodies; content custody remains
// the responsibility of existing exact readers. No evidence is deleted.
// Recursion holds one descriptor and one 128-name batch per ancestor, not an
// upfront tree listing. Genuine OS descriptor/resource failures are returned;
// depth, entry counts and byte totals are not admission policies.
func scanStorage(ctx context.Context, root *Root) (StorageStatus, error) {
	var out StorageStatus
	// Each walk consumes a fresh directory description at offset zero. The
	// parent has already opened and identity-checked a child, so do not open
	// the same directory a second time simply to enumerate it.
	var walk func(int) error
	walk = func(fd int) (resultErr error) {
		f := os.NewFile(uintptr(fd), "quota-scan")
		defer func() { resultErr = errors.Join(resultErr, f.Close()) }()
		if err := storageContextError(ctx); err != nil {
			return err
		}
		for {
			names, e := f.Readdirnames(128)
			if e != nil && e != io.EOF {
				return e
			}
			for _, name := range names {
				if err := storageContextError(ctx); err != nil {
					return err
				}
				var countErr error
				out.Entries, countErr = storageAdd(out.Entries, 1)
				if countErr != nil {
					return countErr
				}
				var st unix.Stat_t
				if e := unix.Fstatat(fd, name, &st, unix.AT_SYMLINK_NOFOLLOW); e != nil {
					return e
				}
				if st.Uid != uint32(os.Geteuid()) || st.Mode&0077 != 0 {
					return ErrStorageIntegrity
				}
				switch st.Mode & unix.S_IFMT {
				case unix.S_IFDIR:
					child, e := unix.Openat(fd, name, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
					if e != nil {
						return e
					}
					var actual unix.Stat_t
					if unix.Fstat(child, &actual) != nil || st.Dev != actual.Dev || st.Ino != actual.Ino {
						unix.Close(child)
						return ErrStorageIntegrity
					}
					e = walk(child)
					// walk owns and closes child.
					if e != nil {
						return e
					}
				case unix.S_IFREG:
					if st.Nlink != 1 {
						return ErrStorageIntegrity
					}
					if err := storageObserveFile(&out, st.Size, st.Blocks); err != nil {
						return err
					}
				default:
					return ErrStorageIntegrity
				}
			}
			if e == io.EOF {
				return nil
			}
		}
	}
	if err := storageContextError(ctx); err != nil {
		return out, err
	}
	defer trace.StartRegion(ctx, "storage.quota.fresh-scan").End()
	fd, e := unix.Openat(int(root.file.Fd()), ".", unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if e != nil {
		return out, e
	}
	e = walk(fd)
	return out, e
}
func storageContextError(ctx context.Context) error {
	if ctx == nil {
		return ErrStorageIntegrity
	}
	if err := ctx.Err(); err != nil {
		return errors.Join(ErrStorageIntegrity, err)
	}
	return nil
}

// Keep signed OS metadata validation before conversion. Commit the observation
// only after every counter and multiplication has been checked.
func storageObserveFile(v *StorageStatus, size, blocks int64) error {
	if size < 0 || blocks < 0 {
		return ErrStorageIntegrity
	}
	allocated, mulErr := storageMultiply(uint64(blocks), 512)
	fileBytes, byteErr := storageAdd(v.FileBytes, uint64(size))
	allocatedBytes, allocErr := storageAdd(v.AllocatedBytes, allocated)
	files, countErr := storageAdd(v.Files, 1)
	if err := errors.Join(mulErr, byteErr, allocErr, countErr); err != nil {
		return err
	}
	v.FileBytes, v.AllocatedBytes, v.Files = fileBytes, allocatedBytes, files
	return nil
}

func storageView(r storageRecord, v StorageStatus) StorageStatus {
	v.Schema = r.Schema
	v.Limit = r.Limit
	v.ControlReserve = StorageControlBytes
	v.ReservedBytes = r.Debt
	v.RetirementReservedBytes = r.Retired
	// storageDecode validates Retired <= Debt; keep subtraction checked here too.
	v.UncertainReservedBytes, _ = storageSubtract(r.Debt, r.Retired)
	v.PeakReservedBytes = r.PeakReserved
	v.SampledPeakFileBytes = r.PeakFile
	v.SampledPeakAllocatedBytes = r.PeakAllocated
	if v.FileBytes > v.SampledPeakFileBytes {
		v.SampledPeakFileBytes = v.FileBytes
	}
	if v.AllocatedBytes > v.SampledPeakAllocatedBytes {
		v.SampledPeakAllocatedBytes = v.AllocatedBytes
	}
	v.Reservations = r.Reservations
	// Subtract successively so an overflowing sum cannot invent availability.
	v.AvailableBytes = r.Limit
	for _, n := range []uint64{v.FileBytes, r.Debt, StorageControlBytes} {
		remaining, err := storageSubtract(v.AvailableBytes, n)
		if err != nil {
			v.AvailableBytes = 0
			break
		}
		v.AvailableBytes = remaining
	}
	return v
}
func ReadStorageStatus(ctx context.Context, root *Root) (*StorageStatus, error) {
	p, e := storageFind(root)
	if e != nil || p == "" {
		return nil, e
	}
	s, e := storageOpen(ctx, p)
	if e != nil {
		return nil, e
	}
	v, e := scanStorage(ctx, s.root)
	e = errors.Join(e, s.close())
	if e != nil {
		return nil, e
	}
	v = storageView(s.record, v)
	return &v, nil
}

// ConfigureStorage accepts only a genuinely empty new store or an identical
// existing policy. Historical populated stores cannot be silently upgraded.
func ConfigureStorage(ctx context.Context, root *Root, limit uint64) error {
	if root == nil || root.ValidatePrivate() != nil || limit < 128<<10 || limit > 1<<50 || storageNamespaceExpected(filepath.Dir(root.path)) {
		return ErrStorageIntegrity
	}
	if _, e := os.Lstat(filepath.Join(root.path, storageLedgerName)); e == nil {
		s, e := storageOpen(ctx, root.path)
		if e != nil {
			return e
		}
		same := s.record.Limit == limit
		_, se := scanStorage(ctx, s.root)
		ce := s.close()
		if !same {
			return errors.Join(ErrStorageIntegrity, se, ce)
		}
		return errors.Join(se, ce)
	} else if !os.IsNotExist(e) {
		return e
	}
	v, e := scanStorage(ctx, root)
	if e != nil || v.Entries != 0 {
		return errors.Join(ErrStorageIntegrity, e)
	}
	fd, e := unix.Openat(int(root.file.Fd()), storageLedgerName, unix.O_RDWR|unix.O_CREAT|unix.O_EXCL|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0600)
	if e != nil {
		return e
	}
	f := os.NewFile(uintptr(fd), storageLedgerName)
	defer f.Close()
	if e = storageLock(ctx, f); e != nil {
		return e
	}
	defer unix.Flock(fd, unix.LOCK_UN)
	// A concurrent initializer can observe only incomplete (refused) or complete
	// configuration. Never repair/delete an incomplete exclusive creation.
	v, e = scanStorage(ctx, root)
	if e != nil || v.Entries != 1 {
		return errors.Join(ErrStorageIntegrity, e)
	}
	s := &storageReservationState{root: root, file: f, record: storageRecord{Schema: "lsp-trace.storage-content-quota.v1", Limit: limit, PeakFile: storageLedgerBytes}}
	e = storageEncode(s)
	_, se := root.SyncDirectory()
	root.storageExpected = true
	return errors.Join(e, se)
}
func ReserveStorage(ctx context.Context, root *Root, upper uint64) (*StorageReservation, error) {
	return reserveStorage(ctx, root, upper, preparationQuotaLockWait(ctx))
}

func reserveStorage(ctx context.Context, root *Root, upper uint64, lockWait time.Duration) (*StorageReservation, error) {
	p, e := storageFind(root)
	if e != nil {
		return nil, e
	}
	if p == "" {
		return &StorageReservation{}, nil
	}
	s, e := storageOpen(ctx, p, lockWait)
	if e != nil {
		return nil, e
	}
	v, e := scanStorage(ctx, s.root)
	if e != nil {
		s.close()
		return nil, e
	}
	debt, debtErr := storageAdd(s.record.Debt, upper)
	reservations, countErr := storageAdd(s.record.Reservations, 1)
	peak, peakErr := storageAdd(v.FileBytes, debt)
	if e = errors.Join(debtErr, countErr, peakErr); e != nil {
		return nil, errors.Join(e, s.close())
	}
	s.upper = upper
	s.ctx = ctx
	s.record.Debt = debt
	s.record.Reservations = reservations
	if peak > s.record.PeakReserved {
		s.record.PeakReserved = peak
	}
	if v.FileBytes > s.record.PeakFile {
		s.record.PeakFile = v.FileBytes
	}
	if v.AllocatedBytes > s.record.PeakAllocated {
		s.record.PeakAllocated = v.AllocatedBytes
	}
	if e = storageEncode(s); e != nil {
		s.close()
		return nil, e
	}
	return &StorageReservation{state: s}, nil
}
func observeStorage(r *StorageReservation, f *os.File) error {
	if r == nil || r.state == nil {
		return nil
	}
	s := r.state
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.finished {
		return ErrStorageIntegrity
	}
	if err := storageIdentity(s); err != nil {
		return err
	}
	v, e := scanStorage(s.ctx, s.root)
	if e != nil {
		return e
	}
	if f != nil {
		var st unix.Stat_t
		if unix.Fstat(int(f.Fd()), &st) != nil || st.Mode&unix.S_IFMT != unix.S_IFREG || st.Uid != uint32(os.Geteuid()) || st.Mode&0077 != 0 || st.Nlink > 1 || st.Size < 0 || st.Blocks < 0 {
			return ErrStorageIntegrity
		}
		if st.Nlink == 0 {
			if err := storageObserveFile(&v, st.Size, st.Blocks); err != nil {
				return err
			}
		}
	}
	if v.FileBytes > s.record.PeakFile {
		s.record.PeakFile = v.FileBytes
	}
	if v.AllocatedBytes > s.record.PeakAllocated {
		s.record.PeakAllocated = v.AllocatedBytes
	}
	return nil
}

// Retired inode lifetimes cannot be proved across processes. Reserve before
// unlink/replacement and keep the charge; a namespace scan is not close proof.
func retainStorageRetirement(ctx context.Context, root *Root, n uint64) error {
	if n == 0 {
		return nil
	}
	r, e := ReserveStorage(ctx, root, n)
	if e != nil {
		return e
	}
	if r.state == nil {
		return nil
	}
	r.state.mu.Lock()
	retired, err := storageAdd(r.state.record.Retired, n)
	if err == nil && retired > r.state.record.Debt {
		err = ErrStorageIntegrity
	}
	if err == nil {
		r.state.record.Retired = retired
	}
	r.state.mu.Unlock()
	return errors.Join(err, r.Complete(false))
}
func completeStorage(r *StorageReservation, success bool) error {
	if r == nil || r.state == nil {
		return nil
	}
	s := r.state
	e := observeStorage(r, nil)
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.finished {
		return ErrStorageIntegrity
	}
	s.finished = true
	if success && e == nil {
		debt, err := storageSubtract(s.record.Debt, s.upper)
		if err == nil && debt < s.record.Retired {
			err = ErrStorageIntegrity
		}
		if err == nil {
			s.record.Debt = debt
		}
		e = errors.Join(e, err)
	}
	e = errors.Join(e, storageEncode(s))
	return errors.Join(e, s.close())
}
