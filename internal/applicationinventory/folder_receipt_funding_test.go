package applicationinventory

import "testing"

func TestCaptureReceiptFunding(t *testing.T) {
	for _, size := range []int{1, 16384, 18105, maxCaptureReceiptBytes} {
		grant := 4 * uint64(size)
		if !captureReceiptFits(size, grant) || captureReceiptFits(size, grant-1) {
			t.Fatalf("receipt size %d: exact or one-short funding not respected", size)
		}
	}
	for _, size := range []int{-1, 0, maxCaptureReceiptBytes + 1} {
		if captureReceiptFits(size, ^uint64(0)) {
			t.Fatalf("invalid receipt size admitted: %d", size)
		}
	}
}
