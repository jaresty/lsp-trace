//go:build darwin || linux

package applicationinventory

import (
	"context"
	"encoding/json"
	"errors"
	is "lsp-trace/internal/inventorysuccessor"
	"lsp-trace/internal/publication"
	"path/filepath"
	"time"
)

var ErrPreparedDescribeLinkBusy = errors.New("prepared Describe handoff spent: final owner-link lock busy; no replay")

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
	if h.Candidate != nil && (!h.Candidate.SealSpent || f.proof.PreparedOwner() != run) {
		return ErrDurableInventory
	}
	if h.TerminalHandoff != nil && (!h.TerminalHandoffSpent || f.proof.PreparedOwner() != run) {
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
	if h.TerminalHandoff != nil {
		defer preparedTaskFixtureLock(s.Directory, "owner-link-lock-busy")()
		ctx = publication.WithPreparationQuotaLockWait(ctx, 0)
		_, e = s.changeWithLockWait(ctx, b, h, 0, true)
		return e
	}
	_, e = s.change(ctx, b, h)
	return e
}

// The accepted child is private until its parent owner atomically links it.
// Check before returning any child head to public readers or mutators.
func (s DurableStore) preparedPartitionActivated(ctx context.Context, child durableInventoryHead) bool {
	if child.PreparedPartitionOwner == "" {
		return true
	}
	if !validDurableID(child.PreparedPartitionOwner) || child.Schema != discoveryInventoryHeadVersion || !filepath.IsAbs(s.Directory) || filepath.Base(s.Directory) != "durable" || ctx == nil || ctx.Err() != nil {
		return false
	}
	dir := filepath.Dir(s.Directory)
	root, err := publication.OpenRoot(dir)
	if err != nil {
		return false
	}
	defer root.Close()
	owner := DurableStore{Root: root, Directory: dir}
	h, _, err := owner.headContext(ctx, child.PreparedPartitionOwner)
	if err != nil || h.Status != "LINKED" || (!(h.TerminalHandoff != nil && h.TerminalHandoffSpent) && !(h.Candidate != nil && h.Candidate.SealSpent)) || h.FirstFolderLink == nil {
		return false
	}
	l := h.FirstFolderLink
	if l.RunID != child.RunID || l.Producer != child.DiscoveryCompletion {
		return false
	}
	if child.Sequence == 1 && child.TaskID != l.TaskID && !child.matchesPreparedReset(l.TaskID) {
		return false
	}
	return owner.verifyPartitionTaskForChild(ctx, h, &child)
}

func (s DurableStore) verifyPartitionTask(ctx context.Context, h durableInventoryHead) bool {
	return s.verifyPartitionTaskForChild(ctx, h, nil)
}

func (s DurableStore) verifyPartitionTaskForChild(ctx context.Context, h durableInventoryHead, child *durableInventoryHead) bool {
	l := h.FirstFolderLink
	if l == nil || h.Enumeration == nil || !retainedAcquisitionHeadValid(h) {
		return false
	}
	debit, ok := is.FolderPartitionDebit(h.Enumeration.Policy, h.Enumeration.MetadataBytes)
	if h.FolderIndexBytes != 0 {
		debit, ok = is.IndexedOwnerDebit(h.Enumeration.Policy, h.Enumeration.Claims, h.Enumeration.ReadbackReserved, h.FolderIndexBytes)
		debit, ok = h.IndexWindows.AddPageDebit(debit, ok)
	}
	if h.TerminalReceipt != nil {
		if !ok || h.PreparedAudit == nil || h.NativePrep == nil || !is.VerifyPreparedReviewHistory(ctx, s.Root, h.RunID, "sha256:"+h.Enumeration.Last, h.NativePrep.Plan.Identity, h.NativePrep.Plan.Ranges, *h.TerminalReceipt, h.PreparedAudit.Root, l.Producer, l.ControllerHead, l.ControllerCharge) {
			return false
		}
	} else if !ok || !is.VerifyPartitionReviewHistory(ctx, s.Root, h.RunID, "sha256:"+h.Enumeration.Last, l.Producer, l.ControllerHead, l.ControllerCharge, h.FolderIndexBytes != 0 || debit > is.InventoryNativeControlBytesV1, h.FolderIndexBytes, h.IndexWindows) {
		return false
	}
	r, e := s.Root.OpenPrivateChild("durable", false)
	if e != nil {
		return false
	}
	defer r.Close()
	name := "inventory-accepted-" + l.RunID + "-" + l.TaskID
	raw, e := publication.ReadVerifiedBoundFileCheckedContext(ctx, r, name, ownedBootstrapMaxBytes)
	var first durableInventoryHead
	if e != nil || json.Unmarshal(raw, &first) != nil || len(raw) > inventoryHeadLimit(first) || first.Schema != discoveryInventoryHeadVersion || first.Sequence != 1 || first.PreviousTaskID != "" || (first.Phase != "GroupDecision" && first.Phase != "Describe" && first.Phase != "PrepareInputs") || (first.Role != "interpreter" && !(first.Phase == "PrepareInputs" && first.Role == "controller" && first.FolderPrep != nil && first.FolderPrep.Next == 0 && first.incremental())) || first.RunID != l.RunID || first.TaskID != l.TaskID || first.DiscoveryCompletion != l.Producer {
		return false
	}
	if (h.TerminalHandoff != nil || h.Candidate != nil) && first.PreparedPartitionOwner != h.RunID {
		return false
	}
	if first.AcceptanceDeadline == 0 && h.TerminalHandoffEnd != is.PreparedDescribeUntimedEnd {
		// Acceptance strips mutable status/usage; it is not a live head.
		// New untimed preparation must retain the exact absent lifetime tuple.
		if h.TerminalHandoff == nil || !h.TerminalHandoffSpent || h.TerminalHandoffEnd != 0 || first.PreparedPartitionOwner != h.RunID || first.Deadline != 0 || first.RunDeadline != 0 || (first.FolderPrep == nil && !first.durableDescribeWait()) || !s.verifyUntimedHandoffBinding(ctx, h, l.Producer) {
			return false
		}
	}
	end := time.Time{}
	if first.AcceptanceDeadline != 0 {
		end = time.Unix(0, first.AcceptanceDeadline)
	}
	if publication.VerifyCompletionContext(ctx, r, name, raw, end) != nil || ctx.Err() != nil {
		return false
	}
	if child == nil {
		return true
	}
	return first.activatesPreparedChild(*child)
}

func (child durableInventoryHead) matchesPreparedReset(origin string) bool {
	return child.Sequence == 1 && child.Phase == "Describe" && child.Role == "interpreter" && child.FolderPrep == nil && child.TaskID == resetTaskID(origin, "Describe") && child.PreviousTaskID == resetTaskID(origin, "PrepareInputs") && child.Acceptance == "inventory-accepted-"+child.RunID+"-"+child.TaskID
}

// As for initial issuance, activation verifies identity and accepted verifies
// permission to use the exact current contents. Never derive from child input.
func (first durableInventoryHead) activatesPreparedChild(child durableInventoryHead) bool {
	if child.PreparedPartitionOwner != first.PreparedPartitionOwner || child.RunID != first.RunID || child.DiscoveryCompletion != first.DiscoveryCompletion {
		return false
	}
	origin := ""
	if first.FolderPrep != nil {
		origin = first.FolderPrep.Origin
	}
	if origin != "" && (origin != first.TaskID || first.Role != "controller" || first.Phase != "PrepareInputs") {
		return false
	}
	if p := child.FolderPrep; p != nil {
		if p.Origin != origin {
			return false
		}
		if origin != "" && (len(p.Slots) != len(first.FolderPrep.Slots) || (p.Next == len(p.Slots)) != (child.TaskID == resetTaskID(origin, "PrepareInputs"))) {
			return false
		}
	}
	if origin != "" && (child.TaskID == resetTaskID(origin, "Describe") || child.PreviousTaskID == resetTaskID(origin, "PrepareInputs")) {
		return child.matchesPreparedReset(origin)
	}
	if child.TaskID == first.TaskID {
		return child.Sequence == 1 && child.PreviousTaskID == "" && child.Phase == first.Phase && child.Role == first.Role
	}
	return child.Sequence != 1
}
