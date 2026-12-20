package acquisitionmanifest

// Preserve omission and copy caller-owned storage before execution.
func cloneRequestBudget(budget *int) *int {
	if budget == nil {
		return nil
	}
	return new(*budget)
}
