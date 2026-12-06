package inventorysuccessor

// folderControlBudget bounds the owner-side work for a prospective frozen-folder
// handoff. It is not an execution permit. Creating multiple budgets cannot
// authorize work; only a winning owner transition can own one. The four lanes
// partition InventoryNativeControlBytesV1 and never borrow from one another.
// Native execution, downstream source reads and Describe are not covered here.
type folderControlBudget struct {
	segment, head, config, descriptor uint64
}

func newFolderControlBudget() folderControlBudget {
	return folderControlBudget{segment: 6 * (4 << 20), head: 4 * 32 * 16384, config: 4 * 8 * 32768, descriptor: 32768}
}

// takeControl reserves count passes over at most size bytes before a bounded
// operation. Division before multiplication prevents wrap and preserves the
// previous balance on refusal. A failed operation does not restore its debit.
func takeControl(balance *uint64, count, size uint64) bool {
	if count == 0 || size == 0 || size > *balance/count {
		return false
	}
	*balance -= count * size
	return true
}
