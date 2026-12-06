package scopejob

import "testing"

func TestInventorySplitFundingBoundaries(t *testing.T) {
	const size = 100
	const creation = uint64(32*(65536+16384) + 32768 + 8*size)
	const full = creation + 4*(HeadBytes+StopBytes) + 31*BatchBytes
	const invalid = ^uint64(0)
	for _, tc := range []struct {
		claims      int
		total, want uint64
	}{{0, creation, 0}, {0, creation - 1, invalid}, {31, full, 0}, {31, full + 1, 1}, {31, full - 1, invalid}, {32, full + BatchBytes, invalid}, {-1, 0, invalid}, {1, invalid/32 + 1, invalid}} {
		if got := InventoryAcquisitionUsed(InventorySplitFunding, size, tc.claims, tc.total); got != tc.want {
			t.Fatalf("claims=%d aggregate=%d got=%d want=%d", tc.claims, tc.total, got, tc.want)
		}
	}
	if got := InventoryAcquisitionUsed(InventoryOperationFunding, size, 3, full); got != full {
		t.Fatal("v3 repriced")
	}
}
