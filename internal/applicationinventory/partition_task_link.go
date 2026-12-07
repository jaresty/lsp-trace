//go:build darwin || linux

package applicationinventory

import (
	"context"
	"encoding/json"
	is "lsp-trace/internal/inventorysuccessor"
	"lsp-trace/internal/publication"
	"time"
)

func (s DurableStore) LinkPartitionTask(ctx context.Context, run string, task DurableTask) error {
	f := task.issuedFolder
	if f == nil {
		return ErrDurableInventory
	}
	account := f.proof.PartitionAccounting()
	ctrl, charge, ok := f.proof.PartitionController()
	if !ok || account == nil || account.Run != run {
		return ErrDurableInventory
	}
	h, b, e := s.headContext(ctx, run)
	if e != nil || h.Status != "CLAIMED" || h.Phase != "FirstFolderPartitionsV2" || !h.folderPacketAvailable(true) {
		return ErrDurableInventory
	}
	link := f.link
	link.ControllerHead = ctrl
	link.ControllerCharge = charge
	h.FirstFolderLink = &link
	h.Packets++
	h.Status = "LINKED"
	if !s.verifyPartitionTask(ctx, h) {
		return ErrDurableInventory
	}
	_, e = s.change(ctx, b, h)
	return e
}
func (s DurableStore) verifyPartitionTask(ctx context.Context, h durableInventoryHead) bool {
	l := h.FirstFolderLink
	if l == nil || h.Enumeration == nil || !retainedAcquisitionHeadValid(h) {
		return false
	}
	debit, ok := is.FolderPartitionDebit(h.Enumeration.Policy, h.Enumeration.MetadataBytes)
	if h.FolderIndexBytes != 0 {
		debit, ok = is.IndexedOwnerDebit(h.Enumeration.Policy, h.Enumeration.Claims, h.Enumeration.ReadbackReserved, h.FolderIndexBytes)
		debit, ok = h.IndexWindows.AddPageDebit(debit, ok)
	}
	if !ok || !is.VerifyPartitionReviewHistory(ctx, s.Root, h.RunID, "sha256:"+h.Enumeration.Last, l.Producer, l.ControllerHead, l.ControllerCharge, h.FolderIndexBytes != 0 || debit > is.InventoryNativeControlBytesV1, h.FolderIndexBytes, h.IndexWindows) {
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
	if e != nil || json.Unmarshal(raw, &first) != nil || first.Schema != discoveryInventoryHeadVersion || first.Sequence != 1 || first.PreviousTaskID != "" || (first.Phase != "GroupDecision" && first.Phase != "Describe" && first.Phase != "PrepareInputs") || (first.Role != "interpreter" && !(first.Phase == "PrepareInputs" && first.Role == "controller" && first.FolderPrep != nil && first.FolderPrep.Next == 0 && first.incremental())) || first.RunID != l.RunID || first.TaskID != l.TaskID || first.DiscoveryCompletion != l.Producer {
		return false
	}
	return publication.VerifyTimedCompletion(r, name, raw, time.Unix(0, first.AcceptanceDeadline)) == nil && ctx.Err() == nil
}
