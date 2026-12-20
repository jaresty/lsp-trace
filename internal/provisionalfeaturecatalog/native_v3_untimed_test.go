package provisionalfeaturecatalog

import (
	"context"
	"testing"
	"time"
)

func TestReservedCompletionUntimed(t *testing.T) {
	b, err := NewReservedCompletionStep(time.Time{}, 64, 16, 0)
	if err != nil {
		t.Fatalf("UNTIMED_COMPLETION: %v", err)
	}
	if !b.deadline.IsZero() {
		t.Fatal("deadline metadata manufactured")
	}
	if err := b.Reserve(context.Background(), 32); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if b.Reserve(ctx, 1) == nil {
		t.Fatal("cancellation ignored")
	}
	if b.Reserve(context.Background(), 1) == nil {
		t.Fatal("spent/canceled budget replayed")
	}
}

func TestReservedCompletionUntimedAccounting(t *testing.T) {
	maxTotal := ^uint64(0) / 32
	for _, p := range [][2]uint64{{0, 0}, {1, maxTotal}, {maxTotal, 1}} {
		if _, err := NewReservedCompletionStep(time.Time{}, p[0], p[1], 0); err == nil {
			t.Fatalf("accepted invalid amount/prior %v", p)
		}
	}
	b, err := NewReservedCompletionStep(time.Time{}, 2, 3, 0)
	if err != nil {
		t.Fatal(err)
	}
	if b.Reserve(context.Background(), 3) == nil {
		t.Fatal("numeric overdraw accepted")
	}
}
