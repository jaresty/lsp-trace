package provisionalfeaturecatalog

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestObservationalAccounting(t *testing.T) {
	ctx := context.Background()
	end := time.Now().Add(time.Minute)
	b, e := NewObservationalCallerBudgetV3(end, 0)
	if e != nil {
		t.Fatal(e)
	}
	for i := 0; i < 3; i++ {
		if e = b.Reserve(ctx, 65<<20); e != nil {
			t.Fatal("internal estimate denied valid observation", e)
		}
	}
	n, _ := b.Usage()
	if n != 3*(65<<20) {
		t.Fatal("observation lost", n)
	}
	limited, e := NewCallerBudgetV3(end, 10)
	if e != nil {
		t.Fatal(e)
	}
	if e = limited.Reserve(ctx, 11); e == nil {
		t.Fatal("genuine caller contract discarded")
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if e = b.Reserve(canceled, 1); e == nil {
		t.Fatal("cancellation discarded")
	}
	overflow, e := NewObservationalCallerBudgetV3(end, ^uint64(0)/32)
	if e != nil {
		t.Fatal(e)
	}
	if e = overflow.Reserve(ctx, 1); !errors.Is(e, ErrObservationOverflowV3) {
		t.Fatal("unrepresentable work counter", e)
	}
	n, _ = overflow.Usage()
	if n != ^uint64(0)/32 {
		t.Fatal("overflow mutated observation")
	}
}
