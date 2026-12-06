package scopejob

// Inventory funding is distinct from traversal grammar. These bounds apply
// before any claim-derived multiplication, directory visit or segment read.
const InventoryOperationFunding = "lsp-trace.inventory-enumeration-resource.v3"

const InventorySplitFunding = "lsp-trace.inventory-enumeration-resource.v4"

// InventoryAcquisitionUsed resolves the acquisition-side spend from an aggregate.
// Invalid inputs return the maximum value so a bounded grant always refuses.
func InventoryAcquisitionUsed(policy string, configBytes, claims int, used uint64) uint64 {
	if policy != InventorySplitFunding {
		return used
	}
	if configBytes < 1 || configBytes > 65536 || claims < 0 || claims > InventoryClaimBound(policy) || used > ^uint64(0)/32 {
		return ^uint64(0)
	}
	e := uint64(32*(65536+16384)+32768) + 8*uint64(configBytes)
	if claims != 0 {
		e += 4*(HeadBytes+StopBytes) + uint64(claims)*BatchBytes
	}
	if used < e {
		return ^uint64(0)
	}
	return used - e
}
func InventoryClaimBound(policy string) int {
	switch policy {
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
