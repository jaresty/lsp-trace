//go:build darwin || linux

package publication

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestStorageObservationAliasCASAndConflicts(t *testing.T) {
	s, r := repairAliasedStore(t)
	raw := bytes.Repeat([]byte("a"), 128<<10+1)
	next := bytes.Repeat([]byte("b"), len(raw)+1)
	verify := func([]byte) error { return nil }
	if _, err := PublishBoundFile(r, "head", raw, verify); err != nil {
		t.Fatal(err)
	}
	pred := BoundFilePredecessor{Selector: "head", Digest: DigestForTest(raw), ByteLength: uint64(len(raw))}
	if receipt, err := CompareAndReplaceBoundFile(context.Background(), r, "head", pred, next, verify); err != nil || receipt == nil || !receipt.Committed {
		t.Fatal("alias replacement", receipt, err)
	}
	if _, err := CompareAndReplaceBoundFile(context.Background(), r, "head", pred, raw, verify); !errors.Is(err, ErrStalePredecessor) {
		t.Fatal("stale predecessor admitted", err)
	}
	if _, err := PublishBoundFile(r, "head", raw, verify); !errors.Is(err, os.ErrExist) {
		t.Fatal("no replace lost", err)
	}
	got, err := r.ReadSelector("head", int64(len(next)))
	if err != nil || !bytes.Equal(got, next) {
		t.Fatal("conflict changed bytes", err)
	}
	if v := quotaStatus(t, s); v.RetirementReservedBytes != uint64(len(raw)) || v.AvailableBytes != 0 {
		t.Fatal("shared retirement lost", v)
	}
}

func TestStorageObservationLedgerInodeSwap(t *testing.T) {
	r := quotaRoot(t, 128<<10)
	q, err := ReserveStorage(context.Background(), r, 1)
	if err != nil {
		t.Fatal(err)
	}
	name := filepath.Join(r.Path(), storageLedgerName)
	raw, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Rename(name, name+".old"); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(name, raw, 0600); err != nil {
		t.Fatal(err)
	}
	if err = q.ObserveAnonymous(nil); !errors.Is(err, ErrStorageIntegrity) {
		t.Error("ledger inode substitution admitted", err)
	}
	if err = q.Complete(true); !errors.Is(err, ErrStorageIntegrity) {
		t.Error("ledger inode substitution refunded", err)
	}
	after, err := os.ReadFile(name)
	if err != nil || !bytes.Equal(after, raw) {
		t.Fatal("replacement ledger overwritten", err)
	}
}

func TestStorageObservationDebtAboveQuote(t *testing.T) {
	r := quotaRoot(t, 128<<10)
	q, err := ReserveStorage(context.Background(), r, 3*rStorageLimit())
	if err != nil {
		t.Fatal(err)
	}
	if err = q.Complete(false); err != nil {
		t.Fatal(err)
	}
	reopened := repairOpenRoot(t, r.Path())
	v := quotaStatus(t, reopened)
	if v.UncertainReservedBytes != 3*rStorageLimit() || v.AvailableBytes != 0 {
		t.Fatal("incomplete debt lost", v)
	}
	raw := bytes.Repeat([]byte("x"), 128<<10+1)
	if _, err = PublishBoundFile(reopened, "independent", raw, func([]byte) error { return nil }); err != nil {
		t.Fatal(err)
	}
	if _, err = reopened.RemovePrivateFile("independent"); err != nil {
		t.Fatal(err)
	}
	v = quotaStatus(t, reopened)
	if v.UncertainReservedBytes != 3*rStorageLimit() || v.RetirementReservedBytes != uint64(len(raw)) || v.FileBytes != storageLedgerBytes {
		t.Fatal("debt forgiven", v)
	}
}
func rStorageLimit() uint64 { return 128 << 10 }

func TestStorageObservationArithmetic(t *testing.T) {
	for _, tc := range []struct {
		name string
		f    func() error
	}{
		{"add", func() error { _, e := storageAdd(math.MaxUint64, 1); return e }},
		{"multiply", func() error { _, e := storageMultiply(math.MaxUint64, 2); return e }},
		{"subtract", func() error { _, e := storageSubtract(0, 1); return e }},
		{"caller-copy-overlap", func() error { _, e := reserveMaterializedStorage(context.Background(), nil, math.MaxUint64); return e }},
		{"negative-size", func() error { return storageObserveFile(&StorageStatus{}, -1, 0) }},
		{"negative-blocks", func() error { return storageObserveFile(&StorageStatus{}, 0, -1) }},
		{"block-multiply", func() error { return storageObserveFile(&StorageStatus{}, 0, math.MaxInt64) }},
		{"file-byte-sum", func() error { return storageObserveFile(&StorageStatus{FileBytes: math.MaxUint64}, 1, 0) }},
		{"allocated-sum", func() error { return storageObserveFile(&StorageStatus{AllocatedBytes: math.MaxUint64}, 0, 1) }},
		{"file-count", func() error { return storageObserveFile(&StorageStatus{Files: math.MaxUint64}, 0, 0) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if !errors.Is(tc.f(), ErrStorageIntegrity) {
				t.Fatal("arithmetic wrapped or negative accepted")
			}
		})
	}
	v := StorageStatus{}
	if e := storageObserveFile(&v, 1<<50+1, 1<<41+1); e != nil || v.FileBytes != 1<<50+1 || v.AllocatedBytes != (1<<41+1)*512 {
		t.Fatal("historical byte ceiling", v, e)
	}
	if got := storageView(storageRecord{Limit: 128 << 10, Debt: math.MaxUint64}, StorageStatus{FileBytes: math.MaxUint64}); got.AvailableBytes != 0 {
		t.Fatal("availability wrapped", got)
	}
}

func TestStorageObservationLedgerOverflow(t *testing.T) {
	for _, field := range []string{"debt", "reservations", "peak", "retired"} {
		t.Run(field, func(t *testing.T) {
			r := quotaRoot(t, 128<<10)
			s, err := storageOpen(context.Background(), r.Path())
			if err != nil {
				t.Fatal(err)
			}
			switch field {
			case "debt":
				s.record.Debt = math.MaxUint64
			case "reservations":
				s.record.Reservations = math.MaxUint64
			case "peak":
				s.record.Debt = math.MaxUint64 - storageLedgerBytes
			case "retired":
				s.record.Retired = 1
			}
			if err = errors.Join(storageEncode(s), s.close()); err != nil {
				t.Fatal(err)
			}
			before, err := os.ReadFile(filepath.Join(r.Path(), storageLedgerName))
			if err != nil {
				t.Fatal(err)
			}
			if q, e := ReserveStorage(context.Background(), r, 1); !errors.Is(e, ErrStorageIntegrity) {
				if q != nil {
					_ = q.Complete(false)
				}
				t.Fatal("invalid arithmetic admitted", e)
			}
			after, err := os.ReadFile(filepath.Join(r.Path(), storageLedgerName))
			if err != nil || !bytes.Equal(before, after) {
				t.Fatal("overflow mutated ledger", err)
			}
		})
	}
}

func TestStorageObservationDeepScan(t *testing.T) {
	r := quotaRoot(t, 128<<10)
	p := r.Path()
	for i := 0; i < 40; i++ {
		p = filepath.Join(p, "d")
		if err := os.Mkdir(p, 0700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(p, "leaf"), []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}
	if v := quotaStatus(t, r); v.Entries != 42 || v.Files != 2 {
		t.Fatal("deep observation", v)
	}
}

// Separate opt-in watchdog: the exact old boundary includes the ledger entry.
func TestStorageObservation65536Entries(t *testing.T) {
	if os.Getenv("PUBLICATION_SLOW_SCAN") != "1" {
		t.Skip("run with PUBLICATION_SLOW_SCAN=1 and a separate test timeout")
	}
	r := quotaRoot(t, 128<<10)
	for i := 0; i < 65535; i++ {
		f, e := os.OpenFile(filepath.Join(r.Path(), fmt.Sprintf("f%05d", i)), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if e != nil {
			t.Fatal(e)
		}
		if e = f.Close(); e != nil {
			t.Fatal(e)
		}
	}
	if v := quotaStatus(t, r); v.Entries != 65536 {
		t.Fatal(v)
	}
	if _, e := PublishBoundFile(r, "cross-boundary", []byte("x"), func([]byte) error { return nil }); e != nil {
		t.Fatal(e)
	}
	if v := quotaStatus(t, r); v.Entries != 65537 {
		t.Fatal(v)
	}
}

func TestStorageObservationExplicitWaitAndCallerCancel(t *testing.T) {
	for _, explicit := range []bool{false, true} {
		t.Run(fmt.Sprint(explicit), func(t *testing.T) {
			r := quotaRoot(t, 128<<10)
			held, e := ReserveStorage(context.Background(), r, 0)
			if e != nil {
				t.Fatal(e)
			}
			defer func() {
				if e := held.Complete(true); e != nil {
					t.Error(e)
				}
			}()
			base, cancel := context.WithCancel(context.Background())
			defer cancel()
			ctx := context.Context(base)
			if explicit {
				ctx = WithPreparationQuotaLockWait(ctx, 10*time.Millisecond)
			} else {
				cancel()
			}
			_, e = publishBoundFileWithContext(ctx, r, "cancelled", []byte("x"), func([]byte) error { return nil }, nil)
			want := error(context.Canceled)
			if explicit {
				want = ErrBoundFileQuotaBusy
			}
			if !errors.Is(e, want) {
				t.Fatal("lock classification", e)
			}
			if _, e = os.Stat(filepath.Join(r.Path(), "cancelled")); !os.IsNotExist(e) {
				t.Fatal("cancelled publication created content", e)
			}
		})
	}
}

func TestStorageObservationNoInventedDeadline(t *testing.T) {
	r := quotaRoot(t, 128<<10)
	q, e := ReserveStorage(context.Background(), r, 0)
	if e != nil {
		t.Fatal(e)
	}
	done := make(chan error, 1)
	go func() {
		_, e := PublishBoundFile(r, "waited", []byte("x"), func([]byte) error { return nil })
		done <- e
	}()
	timer := time.NewTimer(1100 * time.Millisecond)
	defer timer.Stop()
	select {
	case e := <-done:
		_ = q.Complete(true)
		t.Fatal("contextless publication imposed deadline or bypassed lock", e)
	case <-timer.C:
	}
	if e = q.Complete(true); e != nil {
		t.Fatal(e)
	}
	select {
	case e := <-done:
		if e != nil {
			t.Fatal(e)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("publication did not resume")
	}
}
