package scopejob

// Inventory funding is distinct from traversal grammar. These bounds apply
// before any claim-derived multiplication, directory visit or segment read.
const InventoryOperationFunding = "lsp-trace.inventory-enumeration-resource.v3"

func InventoryClaimBound(policy string) int {
	switch policy {
	case InventoryOperationFunding:
		return (64 - 2) / 2 // creation + fixed closure + two packets per claim
	case "lsp-trace.inventory-enumeration-resource.v1", "lsp-trace.inventory-enumeration-resource.v2":
		return int((64 << 20) / BatchBytes)
	default:
		return -1
	}
}
func InventorySegmentSchema(policy string, selected bool) string {
	switch {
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
