package applicationinventory

import (
	"errors"
	"testing"
)

func TestInventoryOperationBudgetBoundaries(t *testing.T) {
	for _, tc := range []struct {
		name        string
		used, limit uint64
		costs       []uint64
		want        InventoryOperationBudget
		valid       bool
	}{
		{"exact", 9, 20, []uint64{4, 7}, InventoryOperationBudget{"acquire", "H_LOGICAL_BYTES", 11, 11, 0}, true},
		{"one-short", 10, 20, []uint64{4, 7}, InventoryOperationBudget{"acquire", "H_LOGICAL_BYTES", 11, 10, 1}, true},
		{"discovery-fits-closure-does-not", 10, 20, []uint64{4, 20}, InventoryOperationBudget{"acquire", "H_LOGICAL_BYTES", 24, 10, 14}, true},
		{"empty-balance", 20, 20, []uint64{4, 7}, InventoryOperationBudget{"acquire", "H_LOGICAL_BYTES", 11, 0, 11}, true},
		{"uint64-boundary", 0, ^uint64(0), []uint64{^uint64(0)}, InventoryOperationBudget{"acquire", "H_LOGICAL_BYTES", ^uint64(0), ^uint64(0), 0}, true},
		{"sum-overflow", 0, ^uint64(0), []uint64{^uint64(0), 1}, InventoryOperationBudget{}, false},
		{"balance-underflow", 21, 20, []uint64{1}, InventoryOperationBudget{}, false},
		{"missing-cost", 0, 20, nil, InventoryOperationBudget{}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			q, valid := quoteInventoryOperation("acquire", "H_LOGICAL_BYTES", tc.used, tc.limit, tc.costs...)
			if valid != tc.valid || q != tc.want {
				t.Fatalf("checked quote: got %+v/%v, want %+v/%v", q, valid, tc.want, tc.valid)
			}
			if !valid {
				return
			}
			before := q
			err := q.requireFunding()
			var shortage *InventoryBudgetShortfall
			if tc.want.Shortfall == 0 {
				if err != nil {
					t.Fatalf("funded boundary refused: %v", err)
				}
			} else if !errors.As(err, &shortage) || shortage.Budget != tc.want {
				t.Fatalf("pre-effect shortfall: got %v, want %+v", err, tc.want)
			}
			// Reinspection is not replenishment or a debit. Reusing the same
			// spent balance must reproduce the exact same refusal or quote.
			again, ok := quoteInventoryOperation("acquire", "H_LOGICAL_BYTES", tc.used, tc.limit, tc.costs...)
			if !ok || again != before || q != before {
				t.Fatal("inspection changed budget")
			}
		})
	}
}

func TestInventoryOperationBudgetCurrencyIsolation(t *testing.T) {
	q, ok := quoteInventoryOperation("acquire", "H_LOGICAL_BYTES", 10, 20, 11)
	other, otherOK := quoteInventoryOperation("acquire", "STORAGE_BYTES", 0, 1000000, 11)
	if !ok || !otherOK || q.Shortfall != 1 || other.Shortfall != 0 || q.requireFunding() == nil {
		t.Fatal("currency isolation: unrelated surplus funded H")
	}
	if _, ok := quoteInventoryOperation("", "H_LOGICAL_BYTES", 0, 20, 1); ok {
		t.Fatal("missing operation accepted")
	}
	if _, ok := quoteInventoryOperation("acquire", "", 0, 20, 1); ok {
		t.Fatal("missing currency accepted")
	}
}
