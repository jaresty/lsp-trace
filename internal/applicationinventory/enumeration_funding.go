//go:build darwin || linux

package applicationinventory

import (
	"math"

	"lsp-trace/internal/scopejob"
)

// New ordinary jobs use operation funding; historical configs retain their policy.
const operationFundingPolicy = scopejob.InventoryOperationFunding
const splitFundingPolicy = scopejob.InventorySplitFunding

func (h durableInventoryHead) acquisitionUsed() uint64 {
	if h.Enumeration == nil {
		return h.Used
	}
	return scopejob.InventoryAcquisitionUsed(h.Enumeration.Policy, h.Enumeration.Config.Bytes, h.Enumeration.Claims, h.Used)
}
func (h durableInventoryHead) acquisitionRemaining() uint64 {
	a := h.acquisitionUsed()
	if a > h.Limit {
		return 0
	}
	return h.Limit - a
}

// OrdinaryEnumerationFunding binds the new policy only at ordinary creation.
// The caller knows whether the scope configuration was explicitly supplied;
// the effective numeric traversal budget cannot recover that fact after defaulting.
func OrdinaryEnumerationFunding(c OwnedInventoryConfig, explicitScopeBudget, explicitAcquisitionBytes bool) (OwnedInventoryConfig, error) {
	if c.Enumeration == nil || c.AcquisitionLimits == nil || c.ResourcePolicy != selectionResourcePolicy || !ownedConfigValid(c) {
		return OwnedInventoryConfig{}, ErrDurableInventory
	}
	c.ResourcePolicy = splitFundingPolicy
	c.AcquisitionBytesExplicit = explicitAcquisitionBytes
	if explicitScopeBudget {
		n := c.Enumeration.Budget.LogicalBytes
		c.EnumerationLifetime = &n
	}
	if !ownedConfigValid(c) {
		return OwnedInventoryConfig{}, ErrDurableInventory
	}
	return c, nil
}

// enumerationCharge quotes exactly one batch against its cumulative logical-byte
// ledger. nil means no explicit lifetime byte ceiling, not zero remaining credit.
// It does not authorize a claim: ownership, work, steps, packets, retention and
// time remain independent gates. A caller must never use it to retry a spent claim.
func enumerationCharge(policy string, claims int, used uint64, lifetime *uint64) (uint64, bool) {
	if claims < 0 {
		return 0, false
	}
	limit := uint64(math.MaxUint64 / 32) // the resulting owner's Work is exactly Used*32
	switch policy {
	case enumerationResourcePolicy, selectionResourcePolicy:
		if claims >= enumerationMaxBatches {
			return 0, false
		}
		limit = durableRunLimit
	case operationFundingPolicy, splitFundingPolicy:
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
