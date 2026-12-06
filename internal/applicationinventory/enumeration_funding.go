//go:build darwin || linux

package applicationinventory

import (
	"math"

	"lsp-trace/internal/scopejob"
)

// Reserved for new ordinary jobs. Creation and replay must agree before emission.
const operationFundingPolicy = "lsp-trace.inventory-enumeration-resource.v3"

// enumerationCharge quotes exactly one batch against its cumulative logical-byte
// ledger. nil means no explicit lifetime byte ceiling, not zero remaining credit.
// It does not authorize a claim: ownership, work, steps, packets, retention and
// time remain independent gates. A caller must never use it to retry a spent claim.
func enumerationCharge(policy string, claims int, used uint64, lifetime *uint64) (uint64, bool) {
	if claims < 0 {
		return 0, false
	}
	limit := uint64(math.MaxUint64)
	switch policy {
	case enumerationResourcePolicy, selectionResourcePolicy:
		if claims >= enumerationMaxBatches {
			return 0, false
		}
		limit = durableRunLimit
	case operationFundingPolicy:
		// Default funding is per operation; cumulative spend is never reset.
	default:
		return 0, false
	}
	if lifetime != nil {
		limit = min(limit, *lifetime)
	}
	cost := scopejob.BatchBytes
	if claims == 0 {
		cost += enumerationFixed
	}
	if used > limit || cost > limit-used {
		return 0, false
	}
	return used + cost, true
}
