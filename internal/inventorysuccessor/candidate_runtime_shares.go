package inventorysuccessor

import "lsp-trace/sessionruntime"

// Both windows use the same absolute expiry and per-frame safety bounds. Only
// consumable balances are divided. No share is a permit to start a process.
type candidateRuntimeShares struct {
	First, Successor sessionruntime.PrivateDiscoveryLimits
}

func splitCandidateRuntime(l sessionruntime.PrivateDiscoveryLimits) candidateRuntimeShares {
	return partitionCandidateRuntime(l, 4)
}
func partitionCandidateRuntime(l sessionruntime.PrivateDiscoveryLimits, divisor uint64) candidateRuntimeShares {
	pair := candidateRuntimeShares{l, l}
	a, b := &pair.First, &pair.Successor
	split := func(x, y *uint64) { *y = *x / divisor; *x -= *y }
	split(&a.SourceBytes, &b.SourceBytes)
	split(&a.RequestBytes, &b.RequestBytes)
	split(&a.ResponseBytes, &b.ResponseBytes)
	split(&a.WireBytes, &b.WireBytes)
	split(&a.RetainedBytes, &b.RetainedBytes)
	split(&a.Work, &b.Work)
	split(&a.Messages, &b.Messages)
	split(&a.Requests, &b.Requests)
	return pair
}
