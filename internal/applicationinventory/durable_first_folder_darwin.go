package applicationinventory

import (
	"context"
	"errors"
	is "lsp-trace/internal/inventorysuccessor"
	cat "lsp-trace/internal/provisionalfeaturecatalog"
	"lsp-trace/internal/publication"
	"lsp-trace/internal/scopejob"
	"lsp-trace/sessionruntime"
	"time"
)

var ErrFolderClaimSpent = errors.New("folder owner claimed; no replay")
var ErrFolderClaimUnconfirmed = errors.New("partition owner CAS unconfirmed")

// FirstFolderPartitionOwnerV2 consumes the ordinary READY owner before any
// independent range can be claimed. Older configurations are not upgraded.
func (s DurableStore) FirstFolderPartitionOwnerV2(ctx context.Context, run, expected string) (p is.FolderPartitionsV2, proof publication.BoundFileCommit, err error) {
	return s.partitionOwner(ctx, run, expected, nil)
}
func (s InventoryJobStatus) NeedsMembershipPages() bool { return s.folderIndex.NeedsMembershipPages() }
func (s DurableStore) IndexedFolderOwner(ctx context.Context, st InventoryJobStatus) (is.FolderPartitionsV2, publication.BoundFileCommit, error) {
	if st.folderIndex == nil {
		return is.FolderPartitionsV2{}, publication.BoundFileCommit{}, ErrDurableInventory
	}
	return s.partitionOwner(ctx, st.RunID, st.Head, st.folderIndex)
}
func (s DurableStore) partitionOwner(ctx context.Context, run, expected string, index *is.FolderMembershipIndex) (p is.FolderPartitionsV2, proof publication.BoundFileCommit, err error) {
	h, b, e := s.headContext(ctx, run)
	if e != nil || cat.NativeDigestV3(b) != expected {
		return p, proof, ErrDurableInventory
	}
	cfg, e := s.ownedConfigContext(ctx, h)
	if e != nil {
		return p, proof, e
	}
	if cfg.AcquisitionLimits == nil || !cfg.AcquisitionLimits.PartitionCursorV2 {
		return p, proof, nil
	}
	if h.Enumeration == nil {
		return p, proof, ErrDurableInventory
	}
	debit, ok := is.FolderPartitionDebit(h.Enumeration.Policy, h.Enumeration.MetadataBytes)
	if index != nil {
		en := h.Enumeration
		if _, bound := index.Closure(run, en.Last, en.Batches, en.Steps, en.PolicyWork, en.MetadataBytes); !bound || h.Phase != "ReadyForAcquisition" || h.Status != "READY" || !en.Closed || en.Claims != en.Batches {
			return p, proof, ErrDurableInventory
		}
		if en.Policy == scopejob.InventoryReadbackFunding {
			plan, valid := index.WindowPlan()
			if !valid {
				return p, proof, ErrDurableInventory
			}
			h.IndexWindows = &plan
		}
		h.FolderIndexBytes = en.MetadataBytes
		debit, ok = is.IndexedOwnerDebit(en.Policy, en.Claims, en.ReadbackReserved, h.FolderIndexBytes)
		debit, ok = h.IndexWindows.AddPageDebit(debit, ok)
	}
	if !ok {
		return p, proof, ErrDurableInventory
	}
	if index != nil {
		// Metadata handoff has no product timer. The caller context governs
		// the reads and one-shot claim; later native leases are separate.
		p = is.PendingIndexedFolder(s.Root, run, b, index, time.Time{})
	} else if debit > is.InventoryNativeControlBytesV1 {
		p = is.PendingPartitionReplay(s.Root, run, b)
	} else {
		p, e = is.PreviewFolderPartitionsV2(ctx, s.Root, run, b)
		if e != nil || p.Count() < 2 {
			return p, proof, e
		}
	}
	if h.acquisitionRemaining() < debit || !h.folderPacketAvailable(false) {
		return p, proof, ErrDurableInventory
	}
	h.Phase = "FirstFolderPartitionsV2"
	h.Status = "CLAIMED"
	h.TaskID = expected[7:]
	h.Packets++
	h.Used += debit
	h.Work = h.Used * 32
	if !retainedAcquisitionHeadValid(h) {
		return p, proof, ErrDurableInventory
	}
	raw, e := encodeInventoryHead(h)
	if e != nil {
		return p, proof, e
	}
	proof, e = publication.CommitBoundFile(ctx, s.Root, inventoryHeadName(run), b, raw)
	if e != nil {
		return p, proof, errors.Join(ErrFolderClaimUnconfirmed, e)
	}
	return p, proof, nil
}

func (s DurableStore) FreshFirstFolderPreview(ctx context.Context, st InventoryJobStatus) (is.FirstFolderPlan, error) {
	return s.firstFolderPreview(ctx, st.RunID, st.Head, st.folderIndex)
}
func (s DurableStore) FirstFolderPreview(ctx context.Context, run, expected string) (is.FirstFolderPlan, error) {
	return s.firstFolderPreview(ctx, run, expected, nil)
}
func (s DurableStore) firstFolderPreview(ctx context.Context, run, expected string, index *is.FolderMembershipIndex) (is.FirstFolderPlan, error) {
	h, b, e := s.headContext(ctx, run)
	if e != nil || cat.NativeDigestV3(b) != expected || h.Acquisition != nil || h.Enumeration == nil || h.Enumeration.Batches != 1 && !scopejob.FolderTraversalPolicy(h.Enumeration.Policy) {
		return is.FirstFolderPlan{}, ErrDurableInventory
	}
	return is.PreviewIndexedFirstFolder(ctx, s.Root, run, b, index)
}
func (s DurableStore) ReserveFirstFolder(ctx context.Context, run, expected string, p is.FirstFolderPlan, c sessionruntime.PrivateDiscoveryConstruction) (is.FirstFolderPermit, error) {
	bad := func() (is.FirstFolderPermit, error) { return is.FirstFolderPermit{}, ErrDurableInventory }
	h, old, e := s.headContext(ctx, run)
	if e != nil || cat.NativeDigestV3(old) != expected || h.Status != "READY" || h.Phase != "ReadyForAcquisition" || h.Native != nil || h.Acquisition != nil || !h.folderPacketAvailable(false) {
		return bad()
	}
	claim, e := p.Claim(c)
	if e != nil || claim.RunID != run || claim.ParentHead != expected {
		return bad()
	}
	cfg, e := s.ownedConfigContext(ctx, h)
	if e != nil || cfg.AcquisitionLimits == nil || cfg.AcquisitionLimits.DefaultUnit != is.InventoryFirstUnitV1 || cfg.AcquisitionBytesExplicit {
		return bad()
	}
	const debit = 2 * is.InventoryNativeControlBytesV1
	if h.acquisitionRemaining() < debit {
		return bad()
	}
	for i, n := range claim.Allocated {
		if n > cfg.AcquisitionLimits.Vector[i] {
			return bad()
		}
	}
	h.Phase = "FirstFolderDiscovery"
	h.Status = "CLAIMED"
	h.Deadline = c.Deadline.UnixNano()
	h.TaskID, e = newDurableID()
	if e != nil || !time.Now().Before(c.Deadline) {
		return bad()
	}
	h.Native = &claim
	h.Used += debit
	h.Work = h.Used * 32
	h.Packets++
	if !firstFolderHeadValid(h) {
		return bad()
	}
	raw, e := encodeInventoryHead(h)
	if e != nil || len(raw) > inventoryHeadLimit(h) {
		return bad()
	}
	proof, e := publication.CommitBoundFile(ctx, s.Root, inventoryHeadName(run), old, raw)
	if e != nil {
		return is.FirstFolderPermit{}, errors.Join(ErrFolderClaimUnconfirmed, e)
	}
	child, cancel := context.WithDeadline(ctx, c.Deadline)
	defer cancel()
	permit, e := p.Consume(child, proof, c)
	if e != nil {
		return is.FirstFolderPermit{}, errors.Join(ErrFolderClaimSpent, e)
	}
	return permit, nil
}
func (s DurableStore) LinkFirstFolder(ctx context.Context, permit is.FirstFolderPermit, op is.PrivateDiscoveryOperationV2, task DurableTask) error {
	issued := task.issuedFolder
	if issued == nil || issued.proof != op.CompletionEvidence() {
		return ErrDurableInventory
	}
	run, expected, charges, ok := permit.CompletedOwner(op)
	if !ok {
		return ErrDurableInventory
	}
	h, b, e := s.headContext(ctx, run)
	if e != nil || cat.NativeDigestV3(b) != expected || h.Status != "CLAIMED" || !h.folderPacketAvailable(true) {
		return ErrDurableInventory
	}
	link := issued.link
	link.ControllerHead = charges.ControllerHead
	link.ControllerCharge = charges.Controller
	h.FirstFolderLink = &link
	h.Status = "LINKED"
	h.Packets++
	if !s.verifyFirstFolderLink(ctx, h) {
		return ErrDurableInventory
	}
	_, e = s.change(ctx, b, h)
	return e
}
