package publication

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const DefaultStorageBytes uint64 = 2 << 30
const StorageControlBytes uint64 = 64 << 10
const storageLedgerBytes = 4096
const storageLedgerName = ".storage-quota-v1"
const StorageDirectoryName = "durable-quota-v1"

// ErrStorageCapacity remains for source compatibility; observational accounting
// does not return it on the basis of historical numeric limits.
var ErrStorageCapacity = errors.New("owned-store content-length capacity exhausted")
var ErrStorageIntegrity = errors.New("owned-store quota integrity/configuration unavailable")

// StorageStatus is observational file-content accounting, NOT admission control.
// Limit and ControlReserve are historical configuration quotes. AvailableBytes
// is their saturating remainder, not permission to publish or replace content.
// Storage reservations retain uncertainty and serialize cooperating writers;
// neither outstanding debt nor a zero AvailableBytes vetoes independent work.
// This is NOT allocated-block enforcement.
// AllocatedBytes is a separate sum of st_blocks*512, not exclusive physical use
// on clone/snapshot filesystems. Debt is never inferred free after interruption.
type StorageStatus struct {
	ReservedBytes, RetirementReservedBytes                                          uint64
	Schema                                                                          string
	Limit, ControlReserve, FileBytes, AllocatedBytes, Files, Entries                uint64
	UncertainReservedBytes, AvailableBytes, PeakReservedBytes, SampledPeakFileBytes uint64
	SampledPeakAllocatedBytes, Reservations                                         uint64
}
type storageRecord struct {
	Retired                                                          uint64
	Schema                                                           string
	Limit, Debt, PeakReserved, PeakFile, PeakAllocated, Reservations uint64
}
type StorageReservation struct{ state *storageReservationState }

func (r *StorageReservation) Complete(success bool) error       { return completeStorage(r, success) }
func (r *StorageReservation) ObserveAnonymous(f *os.File) error { return observeStorage(r, f) }

// RefuseUnaccountedStorage is for write owners not qualified for quota stores.
func RefuseUnaccountedStorage(path string) error {
	if storageNamespaceExpected(path) {
		return ErrStorageIntegrity
	}
	return nil
}

// StorageReservedSelector protects the stable lock/ledger namespace from the
// generic publisher, CAS-temporary and deletion APIs.
func StorageReservedSelector(selector string) bool {
	for _, part := range strings.Split(filepath.ToSlash(selector), "/") {
		part = canonicalFinalComponent(part)
		if part == storageLedgerName || strings.HasPrefix(part, storageLedgerName+".") {
			return true
		}
	}
	return false
}
func storageNamespaceExpected(path string) bool {
	for {
		if _, e := os.Lstat(filepath.Join(path, storageLedgerName)); e == nil || !os.IsNotExist(e) {
			return true
		}
		if canonicalFinalComponent(filepath.Base(path)) == StorageDirectoryName {
			return true
		}
		parent := filepath.Dir(path)
		if parent == path {
			return false
		}
		path = parent
	}
}

// Arithmetic failure is integrity failure, never a price or capacity refusal.
func storageAdd(a, b uint64) (uint64, error) {
	if b > ^uint64(0)-a {
		return 0, ErrStorageIntegrity
	}
	return a + b, nil
}

func storageMultiply(a, b uint64) (uint64, error) {
	if b != 0 && a > ^uint64(0)/b {
		return 0, ErrStorageIntegrity
	}
	return a * b, nil
}

func storageSubtract(a, b uint64) (uint64, error) {
	if b > a {
		return 0, ErrStorageIntegrity
	}
	return a - b, nil
}

// reserveMaterializedStorage checks the copy-overlap quote before it can wrap.
// Contextless callers deliberately use Background, not an invented deadline.
func reserveMaterializedStorage(ctx context.Context, root *Root, length uint64) (*StorageReservation, error) {
	upper, err := storageMultiply(length, 2)
	if err != nil {
		return nil, err
	}
	if ctx == nil {
		ctx = context.Background()
	}
	return ReserveStorage(ctx, root, upper)
}

type preparationQuotaLockWaitKey struct{}

// WithPreparationQuotaLockWait scopes a fresh lock wait to each quota
// acquisition. It does not set an operation, scan, or filesystem deadline.
// A zero wait selects caller-context-only waiting, overriding any inherited
// positive wait without changing lock identity checks or quota accounting.
func WithPreparationQuotaLockWait(ctx context.Context, wait time.Duration) context.Context {
	return context.WithValue(ctx, preparationQuotaLockWaitKey{}, wait)
}

func preparationQuotaLockWait(ctx context.Context) time.Duration {
	if ctx == nil {
		return 0
	}
	wait, _ := ctx.Value(preparationQuotaLockWaitKey{}).(time.Duration)
	return wait
}

func reserveRootStorage(root *Root, upper uint64) (*StorageReservation, error) {
	if root == nil {
		return nil, ErrStorageIntegrity
	}
	return ReserveStorage(context.Background(), root, upper)
}
