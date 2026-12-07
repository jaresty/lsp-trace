//go:build darwin || linux

package applicationinventory

import (
	"math"
	"time"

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
	n, _ := h.acquisitionBalance(0)
	return n
}
func (h durableInventoryHead) acquisitionFunded() bool { _, ok := h.acquisitionBalance(0); return ok }
func (h durableInventoryHead) acquisitionBalance(paid uint64) (uint64, bool) {
	var cap *uint64
	if h.Enumeration != nil {
		cap = h.Enumeration.AcquisitionLifetime
		if cap != nil && h.Enumeration.Policy != scopejob.InventoryReadbackFunding {
			return 0, false
		}
	}
	return scopejob.AcquisitionBalance(h.Limit, cap, h.Used, h.acquisitionUsed(), paid)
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
	case operationFundingPolicy, splitFundingPolicy, scopejob.InventoryFolderFunding, scopejob.InventoryExtensionFunding, scopejob.InventoryReadbackFunding:
		// Default funding is per operation; cumulative spend is never reset.
	default:
		return 0, false
	}
	if lifetime != nil {
		limit = min(limit, *lifetime)
	}
	fixed := uint64(0)
	if claims == 0 {
		fixed = enumerationFixed
	}
	if used > limit || fixed > limit-used {
		return 0, false
	}
	available := limit - used - fixed
	cost := scopejob.BatchBytes
	if policy == scopejob.InventoryReadbackFunding {
		lanes, ok := scopejob.ReserveFolderBatch(available)
		if !ok {
			return 0, false
		}
		cost = lanes.Total()
	} else if cost > available {
		return 0, false
	}
	return used + fixed + cost, true
}

func (h durableInventoryHead) folderPacketAvailable(link bool) bool {
	return h.Enumeration != nil && scopejob.InventoryFolderPacketAvailable(h.Enumeration.Policy, h.Enumeration.Claims, h.Packets, link)
}

// BindFolderEnumerationFunding is a creation-only transition: use the same
// canonical traversal budget the ordinary caller selected before the legacy
// constructor clipped its aggregate. Never read or upgrade an existing head.
func BindFolderEnumerationFunding(c OwnedInventoryConfig, traversal scopejob.Budget) (OwnedInventoryConfig, error) {
	if c.ResourcePolicy != splitFundingPolicy || c.Enumeration == nil || c.AcquisitionLimits == nil || !c.AcquisitionLimits.FirstFolder || !c.AcquisitionLimits.PartitionCursorV2 || !ownedConfigValid(c) {
		return OwnedInventoryConfig{}, ErrDurableInventory
	}
	prior := traversal
	prior.LogicalBytes = min(prior.LogicalBytes, durableRunLimit)
	prior.Packets = min(prior.Packets, 64)
	prior.OperationTimeout = min(prior.OperationTimeout, 30*time.Second)
	if prior != c.Enumeration.Budget {
		return OwnedInventoryConfig{}, ErrDurableInventory
	}
	ec := *c.Enumeration
	ec.Budget.Packets = traversal.Packets
	c.Enumeration = &ec
	c.ResourcePolicy = scopejob.InventoryReadbackFunding
	if !ownedConfigValid(c) {
		return OwnedInventoryConfig{}, ErrDurableInventory
	}
	return c, nil
}
