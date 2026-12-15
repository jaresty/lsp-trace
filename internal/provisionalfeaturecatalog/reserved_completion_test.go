package provisionalfeaturecatalog

import (
	"context"
	"testing"
	"time"
)

func TestReservedCompletionUsesOnlyFundedAmount(t *testing.T) {
	end := time.Now().Add(time.Minute)
	const amount = 164818951
	const prior = 999
	b, err := NewReservedCompletionStep(end, amount, prior, 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := b.Reserve(context.Background(), amount); err != nil {
		t.Fatal(err)
	}
	if err := b.Reserve(context.Background(), 1); err == nil {
		t.Fatal("spent prior credit again")
	}
	if _, err := NewCallerBudgetV3(end, amount); err == nil {
		t.Fatal("unreserved grant admitted")
	}
	if _, err := NewReservedCompletionStep(end, ^uint64(0), 0, 0); err == nil {
		t.Fatal("overflow admitted")
	}
}
