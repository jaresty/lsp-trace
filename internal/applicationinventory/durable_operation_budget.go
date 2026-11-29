package applicationinventory

import "fmt"

// InventoryOperationBudget is an inspection result, not a reservation or an
// allowance. Each currency is checked separately; this scalar view never grants
// native, storage, or semantic authority. Repeating inspection changes no state.
type InventoryOperationBudget struct {
	Operation string
	Currency  string
	Required  uint64
	Remaining uint64
	Shortfall uint64
}

// InventoryBudgetShortfall reports a pre-effect refusal. It grants no top-up,
// retry, refund, or replacement deadline. The caller can inspect the same head.
type InventoryBudgetShortfall struct {
	Budget InventoryOperationBudget
}

func (e *InventoryBudgetShortfall) Error() string {
	return fmt.Sprintf("%s paused: %s requires %d, remaining %d, shortfall %d", e.Budget.Operation, e.Budget.Currency, e.Budget.Required, e.Budget.Remaining, e.Budget.Shortfall)
}

// quoteInventoryOperation rejects invalid balances and overflow, rather than
// letting wrapped arithmetic turn an unfunded operation into a funded one.
func quoteInventoryOperation(operation, currency string, used, limit uint64, costs ...uint64) (InventoryOperationBudget, bool) {
	if operation == "" || currency == "" || used > limit || len(costs) == 0 {
		return InventoryOperationBudget{}, false
	}
	q := InventoryOperationBudget{Operation: operation, Currency: currency, Remaining: limit - used}
	for _, cost := range costs {
		if cost > ^uint64(0)-q.Required {
			return InventoryOperationBudget{}, false
		}
		q.Required += cost
	}
	if q.Required > q.Remaining {
		q.Shortfall = q.Required - q.Remaining
	}
	return q, true
}

func (q InventoryOperationBudget) requireFunding() error {
	if q.Shortfall != 0 {
		return &InventoryBudgetShortfall{Budget: q}
	}
	return nil
}
