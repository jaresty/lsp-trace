//go:build darwin || linux

package applicationinventory

import (
	"errors"
	"testing"
)

func TestFolderRangeTransferByteQuote(t *testing.T) {
	for _, tc := range []struct {
		name, scope                         string
		used, ceiling, amount, spent, limit uint64
		uncertain                           bool
	}{
		{"hard ceiling wins", "per_transfer", 32, 64, 123737184, 0, 67108864, false},
		{"aggregate remaining", "capture_total", 7, 40, 34, 7, 40, false},
		{"exact aggregate equality", "", 7, 40, 33, 0, 0, false},
		{"exact hard equality", "", 0, 0, 67108864, 0, 0, false},
		{"invalid counter", "", 41, 40, 1, 0, 0, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := FolderRangeCapture{ByteLimit: tc.ceiling, used: tc.used}
			e := c.checkTransferBytes(3, tc.amount)
			if tc.uncertain {
				if e != ErrDurableInventory {
					t.Fatalf("invalid counter became confirmed: %v", e)
				}
				return
			}
			if tc.scope == "" {
				if e != nil {
					t.Fatalf("equality refused: %v", e)
				}
				return
			}
			r, ok := e.(*RangeTransferByteRefusal)
			if !ok {
				t.Fatalf("expected confirmed transfer byte refusal, got %T: %v", e, e)
			}
			var previous *CapacityRefusal
			if !errors.As(e, &previous) || previous.Reason != CapacityBytes || !errors.Is(e, ErrDurableInventory) {
				t.Fatalf("previous error classification lost: %v", e)
			}
			m := r.ByteMetrics()
			if r.Ordinal != 3 || r.Scope != tc.scope || m.Unit != "bytes" || m.Spent != tc.spent || m.Protected != tc.amount || m.Limit != tc.limit {
				t.Fatalf("wrong transfer operands: ordinal=%d scope=%q metrics=%+v", r.Ordinal, r.Scope, m)
			}
		})
	}
}
