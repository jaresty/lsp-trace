package scopejob

// AcquisitionBalance uses logical acquisition bytes, not enumeration bytes,
// physical storage, or the separately charged capture/completion ledger.
// A nil policy is an old cumulative grant. A present zero is a fresh job
// without a lifetime cap. Operation spend includes any earlier prepayment for
// this same operation; it is already included in cumulative spend.
func AcquisitionBalance(operation uint64, lifetime *uint64, aggregate, cumulative, operationSpent uint64) (uint64, bool) {
	const maxAggregate = ^uint64(0) / 32 // durable Work = Used * 32
	if operation == 0 || aggregate > maxAggregate || cumulative > aggregate || operationSpent > cumulative || operationSpent > operation {
		return 0, false
	}
	available := min(operation-operationSpent, maxAggregate-aggregate)
	cap := operation
	if lifetime != nil {
		cap = *lifetime
	}
	if cap > maxAggregate || cap != 0 && cumulative > cap {
		return 0, false
	}
	if cap != 0 {
		available = min(available, cap-cumulative)
	}
	return available, true
}
