//go:build darwin

package adr0011acquisition

import (
	"errors"
	"math"
	"os"
	"path/filepath"
	"testing"

	"lsp-trace/internal/adr0011work"
)

func TestOwnerBytesScannedCausalBoundary(t *testing.T) {
	t.Run("fail-closed acquisition charges exact retained raw scan", func(t *testing.T) {
		fixture := newOwnerAcquisitionFixture(t)
		account := adr0011work.New(fixture.Query.OccurrenceID)

		receipt, err := fixture.Owner.Acquire(adr0011work.WithAccount(fixture.Context, account), fixture.Query)
		if err != ErrAcquisition || receipt != nil {
			t.Fatalf("ASSERT_OWNER_BYTES_SCANNED_FAIL_CLOSED: receipt=%+v err=%v", receipt, err)
		}
		matches, err := filepath.Glob(filepath.Join(fixture.Root.Path(), "adr0011-references-raw-payload-v1-*.bin"))
		if err != nil || len(matches) != 1 {
			t.Fatalf("ASSERT_OWNER_BYTES_SCANNED_RAW_PAYLOAD: matches=%v err=%v", matches, err)
		}
		payload, err := os.ReadFile(matches[0])
		if err != nil {
			t.Fatal(err)
		}
		// Ordinary acquisition scans the retained payload five times; no proposal,
		// candidate, or final publication is attempted after its method checkpoint.
		const productionScannerTraversals = 5
		perTraversal := uint64(scanRawTopLevel(payload).workUnits)
		if perTraversal != 199 {
			t.Fatalf("ASSERT_OWNER_BYTES_SCANNED_PER_TRAVERSAL: got=%d want=199", perTraversal)
		}
		want := perTraversal * productionScannerTraversals
		got := account.Snapshot()
		if got.Identity != fixture.Query.OccurrenceID || got.BytesScanned != 995 || got.BytesScanned != want {
			t.Fatalf("ASSERT_OWNER_BYTES_SCANNED_EXACT_ACCOUNT: snapshot=%+v want_identity=%q traversal_bytes=%d traversal_occurrences=%d want_bytes=995", got, fixture.Query.OccurrenceID, perTraversal, productionScannerTraversals)
		}
	})

	t.Run("default off preserves acquisition result", func(t *testing.T) {
		fixture := newOwnerAcquisitionFixture(t)

		receipt, err := fixture.Owner.Acquire(fixture.Context, fixture.Query)
		if err != ErrAcquisition || receipt != nil {
			t.Fatalf("ASSERT_OWNER_BYTES_SCANNED_DEFAULT_OFF_PARITY: receipt=%+v err=%v", receipt, err)
		}
		if _, attached := adr0011work.AccountFromContext(fixture.Context); attached {
			t.Fatal("ASSERT_OWNER_BYTES_SCANNED_DEFAULT_OFF_CONTEXT: fixture context unexpectedly has an account")
		}
	})

	t.Run("identity mismatch refuses before scan", func(t *testing.T) {
		fixture := newOwnerAcquisitionFixture(t)
		account := adr0011work.New(fixture.Query.OccurrenceID + "-wrong")

		receipt, err := fixture.Owner.Acquire(adr0011work.WithAccount(fixture.Context, account), fixture.Query)
		if receipt != nil || !errors.Is(err, adr0011work.ErrIdentityMismatch) {
			t.Fatalf("ASSERT_OWNER_BYTES_SCANNED_IDENTITY_PREFLIGHT: receipt=%+v err=%v", receipt, err)
		}
		got := account.Snapshot()
		if got.BytesScanned != 0 || !got.Terminal {
			t.Fatalf("ASSERT_OWNER_BYTES_SCANNED_IDENTITY_ZERO_EFFECT: snapshot=%+v", got)
		}
	})

	t.Run("account is terminal when acquisition returns", func(t *testing.T) {
		fixture := newOwnerAcquisitionFixture(t)
		account := adr0011work.New(fixture.Query.OccurrenceID)

		receipt, err := fixture.Owner.Acquire(adr0011work.WithAccount(fixture.Context, account), fixture.Query)
		if err != ErrAcquisition || receipt != nil {
			t.Fatalf("ASSERT_OWNER_BYTES_SCANNED_TERMINAL_FAIL_CLOSED: receipt=%+v err=%v", receipt, err)
		}
		got := account.Snapshot()
		if !got.Terminal || got.Failure != nil {
			t.Fatalf("ASSERT_OWNER_BYTES_SCANNED_TERMINAL_SEAL: snapshot=%+v", got)
		}
		if err := account.ChargeBytesScanned(fixture.Query.OccurrenceID, 1); !errors.Is(err, adr0011work.ErrTerminal) {
			t.Fatalf("ASSERT_OWNER_BYTES_SCANNED_POST_RETURN_REFUSAL: err=%v", err)
		}
	})

	t.Run("scanner overflow fails and seals account", func(t *testing.T) {
		fixture := newOwnerAcquisitionFixture(t)
		account := adr0011work.New(fixture.Query.OccurrenceID)
		if err := account.ChargeBytesScanned(fixture.Query.OccurrenceID, math.MaxUint64-199); err != nil {
			t.Fatal(err)
		}

		receipt, err := fixture.Owner.Acquire(adr0011work.WithAccount(fixture.Context, account), fixture.Query)
		if receipt != nil || !errors.Is(err, ErrAcquisition) || !errors.Is(err, adr0011work.ErrOverflow) {
			t.Fatalf("ASSERT_OWNER_BYTES_SCANNED_OVERFLOW: receipt=%+v err=%v", receipt, err)
		}
		got := account.Snapshot()
		if !got.Terminal || got.BytesScanned != math.MaxUint64 || !errors.Is(got.Failure, adr0011work.ErrOverflow) {
			t.Fatalf("ASSERT_OWNER_BYTES_SCANNED_OVERFLOW_TERMINAL: snapshot=%+v", got)
		}
	})

	t.Run("later panic seals account", func(t *testing.T) {
		fixture := newOwnerAcquisitionFixture(t)
		account := adr0011work.New(fixture.Query.OccurrenceID)
		fixture.Owner.afterRawPayloadTestHook = func() { panic("late scanner panic") }

		deferred := false
		func() {
			defer func() {
				if recover() == nil {
					t.Fatal("ASSERT_OWNER_BYTES_SCANNED_PANIC_MISSING")
				}
				deferred = true
			}()
			_, _ = fixture.Owner.Acquire(adr0011work.WithAccount(fixture.Context, account), fixture.Query)
		}()
		got := account.Snapshot()
		if !deferred || !got.Terminal {
			t.Fatalf("ASSERT_OWNER_BYTES_SCANNED_PANIC_TERMINAL: recovered=%v snapshot=%+v", deferred, got)
		}
	})
}
