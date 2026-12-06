//go:build darwin || linux

package applicationinventory

import (
	is "lsp-trace/internal/inventorysuccessor"
	cat "lsp-trace/internal/provisionalfeaturecatalog"
)

// Reconstruct the exact pristine enumeration head, including its accounting.
func firstFolderHeadValid(h durableInventoryHead) bool {
	n := h.Native
	if h.Schema != retainedAcquisitionHeadVersion || h.Phase != "FirstFolderDiscovery" || n == nil || !n.Valid() || n.Policy != "first-folder.v1" || n.Schema != "lsp-trace.inventory-native-claim.v1" || n.RunID != h.RunID || n.Outcome != "CLAIMED" || h.Enumeration == nil || n.Binding.DenominatorDigest != "sha256:"+h.Enumeration.Last || !validDurableID(h.TaskID) || h.Deadline != n.Binding.Deadline.UnixNano() || h.Work != 32*h.Used || h.Used < 2*is.InventoryNativeControlBytesV1 || h.Packets < 1 {
		return false
	}
	if l := h.FirstFolderLink; l != nil {
		if len(l.ControllerHead) != 71 || l.ControllerHead[:7] != "sha256:" || !validDurableID(l.ControllerHead[7:]) || l.ControllerCharge[5] != 0 || l.ControllerCharge[6] != 0 || l.ControllerCharge[2] == 0 || h.Status != "LINKED" || !validDurableID(l.RunID) || !validDurableID(l.TaskID) || len(l.Producer) != 71 || l.Producer[:7] != "sha256:" || !validDurableID(l.Producer[7:]) || h.Packets < 2 {
			return false
		}
		h.Packets--
		h.FirstFolderLink = nil
	} else if h.Status != "CLAIMED" {
		return false
	}
	h.Native = nil
	h.Phase, h.Status, h.TaskID, h.Deadline = "ReadyForAcquisition", "READY", "", 0
	h.Used -= 2 * is.InventoryNativeControlBytesV1
	h.Work = h.Used * 32
	h.Packets--
	b, e := encodeInventoryHead(h)
	return e == nil && n.ParentHead == cat.NativeDigestV3(b) && retainedAcquisitionHeadValid(h)
}
