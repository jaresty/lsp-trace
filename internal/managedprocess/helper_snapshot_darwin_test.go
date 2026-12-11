package managedprocess

import (
	"context"
	"testing"
	"time"
)

func TestDarwinHelperSnapshotOwnership(t *testing.T) {
	ctx := context.Background()
	if h := DarwinHelperSnapshot(ctx); h != (DarwinHelperEvidence{}) {
		t.Fatal("unbound snapshot claims activity")
	}
	b := &privateProviderWindow{profile: PrivateProviderWindowProfile{LocalDarwin: true}, deadline: time.Now().Add(time.Minute), censusInvocations: 2}
	ctx = context.WithValue(ctx, privateProviderWindowKey{}, b)
	if h := DarwinHelperSnapshot(ctx); h.Disposition != "not_entered_at_snapshot" || h.DeadlineAvailable {
		t.Fatal(h)
	}
	var first, last DarwinHelperEvidence
	_, cancel, _ := b.beginCensusObserved(&first)
	defer cancel()
	_, cancel2, _ := b.beginCensusObserved(&last)
	defer cancel2()
	b.helperState(&last, "started")
	b.helperState(&first, "empty")
	if h := DarwinHelperSnapshot(ctx); h.Disposition != "started" {
		t.Fatal("older completion replaced newer observation", h)
	}
}
