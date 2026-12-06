//go:build darwin || linux

package applicationinventory

import (
	"context"
	"encoding/json"
	is "lsp-trace/internal/inventorysuccessor"
	cat "lsp-trace/internal/provisionalfeaturecatalog"
	"lsp-trace/internal/publication"
	"time"
)

// Verify the first acceptance by immutable selector, never by current task.
func (s DurableStore) verifyFirstFolderLink(ctx context.Context, h durableInventoryHead) bool {
	l := h.FirstFolderLink
	if l == nil || !firstFolderHeadValid(h) {
		return false
	}
	h.FirstFolderLink = nil
	h.Packets--
	h.Status = "CLAIMED"
	claimed, e := encodeInventoryHead(h)
	if e != nil || !is.VerifyFirstFolderHistory(ctx, s.Root, *h.Native, claimed, l.Producer, l.ControllerHead, l.ControllerCharge) {
		return false
	}
	r, e := s.Root.OpenPrivateChild("durable", false)
	if e != nil {
		return false
	}
	defer r.Close()
	name := "inventory-accepted-" + l.RunID + "-" + l.TaskID
	raw, e := publication.ReadVerifiedBoundFileCheckedContext(ctx, r, name, 16384)
	var first durableInventoryHead
	if e != nil || json.Unmarshal(raw, &first) != nil || first.Schema != discoveryInventoryHeadVersion || first.Sequence != 1 || first.PreviousTaskID != "" || first.Phase != "Describe" || first.Role != "interpreter" || first.RunID != l.RunID || first.TaskID != l.TaskID || first.DiscoveryCompletion != l.Producer {
		return false
	}
	return publication.VerifyTimedCompletion(r, name, raw, time.Unix(0, first.AcceptanceDeadline)) == nil && ctx.Err() == nil
}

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
