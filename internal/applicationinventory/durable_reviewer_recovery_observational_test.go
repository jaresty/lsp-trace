//go:build darwin || linux

package applicationinventory

import (
	"context"
	"errors"
	cat "lsp-trace/internal/provisionalfeaturecatalog"
	"testing"
	"time"
)

func TestReviewerRecoveryObservationalWork(t *testing.T) {
	b, e := recoveryBudget(context.Background())
	if e != nil {
		t.Fatal(e)
	}
	if e = b.Reserve(context.Background(), 2<<30); e != nil {
		t.Fatal("P1 logical work above former cap refused", e)
	}
	used, _ := b.Usage()
	if used != 2<<30 {
		t.Fatal("P1 observation differs", used)
	}
	deadline, _, _, _ := b.FixtureReservationSnapshot()
	if !deadline.IsZero() {
		t.Fatal("P1 invented deadline", deadline)
	}
	t.Log("P1 logical work above former cap observed without allocation or invented deadline")
}
func TestReviewerRecoveryObservationalContext(t *testing.T) {
	ctx, cancel := context.WithDeadline(context.Background(), time.Now().Add(5*time.Minute))
	defer cancel()
	b, e := recoveryBudget(ctx)
	if e != nil {
		t.Fatal(e)
	}
	deadline, _, _, _ := b.FixtureReservationSnapshot()
	want, _ := ctx.Deadline()
	if deadline != want {
		t.Fatal("P5 caller deadline replaced", deadline, want)
	}
	cancel()
	if _, e = recoveryBudget(ctx); !errors.Is(e, context.Canceled) {
		t.Fatal("P5 cancellation misclassified", e)
	}
	t.Log("P5 caller deadline and cancellation preserved")
}
func TestReviewerRecoveryObservationalWire(t *testing.T) {
	if ReviewerRecoveryVersion != "lsp-trace.reviewer-publication-recovery.v4" {
		t.Fatal("P3 incompatible wire not versioned")
	}
	t.Log("P3 incompatible wire versioned")
}
func TestReviewerRecoveryObservationalLimitedContract(t *testing.T) {
	b, e := cat.NewCallerBudgetV3(time.Now().Add(time.Minute), 64<<20)
	if e != nil {
		t.Fatal(e)
	}
	if e = b.Reserve(context.Background(), (64<<20)+1); !errors.Is(e, cat.ErrCallerBudgetV3) {
		t.Fatal("P1 unrelated limited contract removed", e)
	}
}
