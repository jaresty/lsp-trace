package retainedpath

import (
	"context"
	"math"
	"testing"
)

func TestObservationBudgetCountsWithoutSpendingLimit(t *testing.T) {
	b := NewObservationBudget(context.Background())
	for i := 1; i <= 100; i++ {
		if !b.Tick() || b.Work != i || b.Left != 0 || b.Reason != "" {
			t.Fatalf("tick %d: %+v", i, b)
		}
	}
}

func TestObservationBudgetCancellationDoesNotCount(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	b := NewObservationBudget(ctx)
	if !b.Tick() {
		t.Fatal("initial tick refused")
	}
	cancel()
	if b.Tick() || b.Work != 1 || b.Reason != "CANCELLED" {
		t.Fatalf("cancelled tick: %+v", b)
	}
}

func TestPathBudgetOverflowDoesNotWrapOrSpend(t *testing.T) {
	for _, observation := range []bool{false, true} {
		b := &Budget{Context: context.Background(), Left: 2, Work: math.MaxInt - 1, observationOnly: observation}
		if !b.Tick() || b.Work != math.MaxInt {
			t.Fatalf("last representable tick: %+v", b)
		}
		left := b.Left
		if b.Tick() || b.Work != math.MaxInt || b.Left != left || b.Reason != "OVERFLOW" {
			t.Fatalf("overflow tick: %+v", b)
		}
	}
}

func TestBoundedPathBudgetStillEnforcesLimit(t *testing.T) {
	b := &Budget{Context: context.Background(), Left: 1}
	if !b.Tick() || b.Left != 0 || b.Work != 1 {
		t.Fatalf("allowed tick: %+v", b)
	}
	if b.Tick() || b.Left != 0 || b.Work != 1 || b.Reason != "LIMIT" {
		t.Fatalf("exhausted tick: %+v", b)
	}
}

func TestPathBudgetCancellationPrecedesLimitAndOverflow(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	b := &Budget{Context: ctx, Left: 0, Work: math.MaxInt}
	if b.Tick() || b.Reason != "CANCELLED" || b.Work != math.MaxInt || b.Left != 0 {
		t.Fatalf("cancellation precedence: %+v", b)
	}
}
