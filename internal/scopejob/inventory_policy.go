package scopejob

// Inventory funding is distinct from traversal grammar. These bounds apply
// before any claim-derived multiplication, directory visit or segment read.
const InventoryOperationFunding = "lsp-trace.inventory-enumeration-resource.v3"

const InventorySplitFunding = "lsp-trace.inventory-enumeration-resource.v4"

// Fresh first-folder owners keep cumulative enumeration receipts separate from
// acquisition admission. The actual traversal budget remains immutable.
const InventoryFolderFunding = "lsp-trace.inventory-enumeration-resource.v5"

const InventoryExtensionFunding = "lsp-trace.inventory-enumeration-resource.v6"

// v8 buys the later integrity read separately. v7 heads cannot mint this reservation.
const InventoryReadbackFunding = "lsp-trace.inventory-enumeration-resource.v8"

// InventoryBatchBytes is a debit, never a limit. The control allowance covers
// the claim and progress head CAS operations. No unused control or segment
// allowance is available to fund the fifth pass.
func InventoryBatchBytes(policy string) uint64 {
	if policy == InventoryReadbackFunding {
		return FolderBatchObligations().Total()
	}
	return BatchBytes
}
func ExtensionTraversal(p string) bool {
	return p == InventoryExtensionFunding || p == InventoryReadbackFunding
}
func ReadbackReserveValid(p string, claims int, reserved uint64) bool {
	if p != InventoryReadbackFunding {
		return reserved == 0
	}
	return claims >= 0 && claims <= InventoryClaimBound(p) && reserved == uint64(claims)*ReadbackBytesPerClaim
}
func FolderTraversalPolicy(p string) bool {
	return p == InventoryFolderFunding || ExtensionTraversal(p)
}
func InventorySplitLedger(p string) bool {
	return p == InventorySplitFunding || FolderTraversalPolicy(p)
}
func InventoryPacketLimit(p string, b Budget) uint64 {
	if FolderTraversalPolicy(p) {
		return b.Packets
	}
	return min(uint64(64), b.Packets)
}

// Admit the next bounded forward window against the stored cumulative limit.
func InventoryEnumerationPacketAdmission(policy string, b Budget, spent, need uint64) bool {
	limit := InventoryPacketLimit(policy, b)
	return need > 0 && need <= 64 && spent <= limit && need <= limit-spent
}

// Validate a persisted count against its actual immutable config before any
// claim-sized IO loop. The structural bound alone is never a funding grant.
func InventoryClaimsFit(policy string, b Budget, claims int) bool {
	if claims < 0 || claims > InventoryClaimBound(policy) || b.Steps == 0 || uint64(claims) > (b.Steps-1)/BatchSteps+1 {
		return false
	}
	if claims == 0 {
		return b.Packets >= 1
	}
	return 2+2*uint64(claims) <= InventoryPacketLimit(policy, b)
}

// The first-folder owner has just two transitions outside enumeration: claim
// the discovery owner, then link its verified completion. No new packet pool.
func InventoryFolderPacketAvailable(policy string, claims int, total uint64, link bool) bool {
	if !FolderTraversalPolicy(policy) {
		return total < 64
	}
	if claims < 1 || claims > InventoryClaimBound(policy) {
		return false
	}
	expected := uint64(2) + 2*uint64(claims)
	if link {
		expected++
	}
	return total == expected
}

// InventoryAcquisitionUsed resolves the acquisition-side spend from an aggregate.
// Invalid inputs return the maximum value so a bounded grant always refuses.
func InventoryAcquisitionUsed(policy string, configBytes, claims int, used uint64) uint64 {
	if !InventorySplitLedger(policy) {
		return used
	}
	if configBytes < 1 || configBytes > 65536 || claims < 0 || claims > InventoryClaimBound(policy) || used > ^uint64(0)/32 {
		return ^uint64(0)
	}
	e := uint64(32*(65536+16384)+32768) + 8*uint64(configBytes)
	if claims != 0 {
		e += 4*(HeadBytes+StopBytes) + uint64(claims)*InventoryBatchBytes(policy)
	}
	if used < e {
		return ^uint64(0)
	}
	return used - e
}
func InventoryClaimBound(policy string) int {
	switch policy {
	case InventoryFolderFunding, InventoryExtensionFunding, InventoryReadbackFunding:
		return int((1 << 30) / BatchSteps) // canonical traversal step maximum, not a grant
	case InventoryOperationFunding, InventorySplitFunding:
		return (64 - 2) / 2 // creation + fixed closure + two packets per claim
	case "lsp-trace.inventory-enumeration-resource.v1", "lsp-trace.inventory-enumeration-resource.v2":
		return int((64 << 20) / BatchBytes)
	default:
		return -1
	}
}
func InventorySegmentSchema(policy string, selected bool) string {
	switch {
	case selected && policy == InventoryReadbackFunding:
		return "lsp-trace.inventory-scope-segment.v8"
	case selected && policy == InventoryExtensionFunding:
		return "lsp-trace.inventory-scope-segment.v6"
	case selected && policy == InventoryFolderFunding:
		return "lsp-trace.inventory-scope-segment.v5"
	case selected && policy == InventorySplitFunding:
		return "lsp-trace.inventory-scope-segment.v4"
	case selected && policy == InventoryOperationFunding:
		return "lsp-trace.inventory-scope-segment.v3"
	case selected && policy == "lsp-trace.inventory-enumeration-resource.v2":
		return "lsp-trace.inventory-scope-segment.v2"
	case !selected && policy == "lsp-trace.inventory-enumeration-resource.v1":
		return "lsp-trace.inventory-scope-segment.v1"
	default:
		return ""
	}
}
