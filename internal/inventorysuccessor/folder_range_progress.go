package inventorysuccessor

// ConfirmedRangeProgress reports only this invocation's acknowledged transitions.
// A lost CAS reply may leave disk ahead; these counters authorize no replay.
type ConfirmedRangeProgress struct{ Next, Spent, Captured uint64 }
