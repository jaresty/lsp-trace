package inventorysuccessor

import "lsp-trace/internal/publication"

// Lookup reads have a separate bounded allowance. The original all-member
// source quote conservatively covers verification of any one ordinal, apart
// from the native window's separately reserved wire/supply allocation.
const PreparedLookupAllowance uint64 = 1 << 20

type PreparedPeerHead struct {
	Next, Debit uint64
	Spent       bool
	Prefix      publication.StoredObject
}

func PreparedPeerCost(ordinal, source uint64) uint64 {
	control := uint64(4 << 20)
	if ordinal > 0 {
		control = 1 << 20
	}
	return control + PreparedLookupAllowance + source
}
func (q PreparedPeerHead) Valid(ranges, source uint64) bool {
	if source > 1<<40 || q.Next >= ranges || q.Next >= 1<<40 || (q.Next == 0) != (q.Prefix == (publication.StoredObject{})) || q.Next > 0 && (!q.Prefix.Valid() || q.Prefix.Bytes > 4<<10) {
		return false
	}
	steps := q.Next
	if q.Spent {
		steps++
	}
	if steps == 0 {
		return false
	}
	first, step := PreparedPeerCost(0, source), PreparedPeerCost(1, source)
	return first <= 1<<40 && steps-1 <= ((1<<40)-first)/step && q.Debit == first+(steps-1)*step
}
