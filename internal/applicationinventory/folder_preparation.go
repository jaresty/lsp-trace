//go:build darwin || linux

package applicationinventory

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	dw "lsp-trace/internal/describeworker"
	sc "lsp-trace/internal/inventorysuccessor/sourcecontinuation"
	"lsp-trace/internal/publication"
	"time"
)

type preparationSlot struct {
	Lead             string
	Source, Evidence publication.StoredObject
	Payload          uint64
}

// Domain separation binds both sides of the sequence reset to the random first
// task ID. These selectors establish identity, not authority to use a task.
func resetTaskID(origin, phase string) string {
	sum := sha256.Sum256([]byte("lsp-trace.prepared-reset.v1:" + phase + ":" + origin))
	return hex.EncodeToString(sum[:])
}

type folderPreparation struct {
	RecordsVersion string `json:",omitempty"`
	Origin         string `json:",omitempty"`
	Captured, Paid uint64
	RangePackets   uint64 `json:",omitempty"`
	Next           int
	Slots          []preparationSlot
	Pins           dw.HostPinsV2
	Limits         dw.SuppliedResponseLimits
}

func (h durableInventoryHead) preparationValid() bool {
	p := h.FolderPrep
	if p != nil && p.RecordsVersion != "" && p.RecordsVersion != RecordsVersionV1 {
		return false
	}
	if p == nil || !h.incremental() || !h.validLimits() || !h.packetAdmission(0) || h.Phase != "PrepareInputs" || h.Role != "controller" || h.DiscoveryCompletion == "" || !h.State.Valid() || !validDurableID(h.RunID) || !validDurableID(h.TaskID) || h.Work != 32*h.Used || h.Status != "READY" && h.Status != "CLAIMED" || h.Deadline != h.RunDeadline || h.Window <= 0 || h.Window > int64(30*time.Second) || h.AcceptanceDeadline != h.RunDeadline || !p.Limits.Valid() || len(p.Slots) == 0 || len(p.Slots) > 10000 || p.Next < 0 || p.Next > len(p.Slots) || h.Sequence != p.Next+1 {
		return false
	}
	for i, v := range p.Slots {
		if !v.Source.Valid() {
			if v != (preparationSlot{}) {
				return false
			}
			continue
		}
		if v.Lead == "" || v.Source.Bytes > 1<<20 {
			return false
		}
		if i < p.Next {
			if !v.Evidence.Valid() || v.Payload == 0 || v.Payload > 8<<20 {
				return false
			}
		} else if v.Evidence != (publication.StoredObject{}) || v.Payload != 0 {
			return false
		}
	}
	if p.Captured == 0 || p.Captured > h.Used || p.Paid != h.Used-p.Captured {
		return false
	}
	packets := uint64(p.Next)
	if h.Status == "CLAIMED" {
		packets++
	}
	return h.Packets >= p.RangePackets && h.Packets-p.RangePackets == packets
}

func (s DurableStore) startFolderPreparation(ctx context.Context, h durableInventoryHead, v durableInventoryState, q Request, p *folderPreparation, b *sc.CallerBudgetV3) (DurableTask, error) {
	var e error
	p.RecordsVersion = RecordsVersionV1 // Only newly created preparations opt in.
	h.FolderPrep = p
	h.Phase = "PrepareInputs"
	h.Sequence = 1
	h.Role = "controller"
	h.Actor = v.Interpreter
	h.Status = "READY"
	h.Deadline = h.RunDeadline
	h.AcceptanceDeadline = h.RunDeadline
	h.TaskID, e = newDurableID()
	if e != nil {
		return DurableTask{}, e
	}
	if h.PreparedPartitionOwner != "" {
		p.Origin = h.TaskID
	}
	h.Limit = q.BudgetBytes
	h.StepByteLimit = durableRunLimit
	h.CompletionPacketLimit = q.CompletionPacketLimit
	if e = b.Reserve(ctx, 4*16384+4096); e != nil {
		return DurableTask{}, e
	}
	h.State, e = s.saveState(ctx, v, b)
	if e != nil {
		return DurableTask{}, e
	}
	// Size the first CAS and acceptance from the actual frozen head. The dry
	// encoding is paid above; only numeric ledger fields change before commit.
	h.Acceptance = "inventory-accepted-" + h.RunID + "-" + h.TaskID
	sized, err := encodeInventoryHead(h)
	if err != nil || len(sized)+128 > inventoryHeadLimit(h) {
		return DurableTask{}, ErrDurableInventory
	}
	if err = b.Reserve(ctx, 64*uint64(len(sized)+128)); err != nil {
		return DurableTask{}, err
	}
	h.Used, _ = b.Usage()
	h.Work = h.Used * 32
	p.Captured = h.Used
	return s.commitPreparation(ctx, nil, h)
}

// Includes bounded head encoding, CAS/readback and the immutable acceptance.
func prepControlQuote(n int) uint64 { return 32 * uint64(4096+384*n) }
func (s DurableStore) commitPreparation(ctx context.Context, old []byte, h durableInventoryHead) (DurableTask, error) {
	h.Acceptance = "inventory-accepted-" + h.RunID + "-" + h.TaskID
	if h.PreparedPartitionOwner != "" {
		ctx = publication.WithPreparationQuotaLockWait(ctx, 0)
		if old == nil {
			defer preparedTaskFixtureLock(s.Directory, "task-head-lock-busy")()
		}
	}
	if _, e := s.change(ctx, old, h); e != nil {
		return DurableTask{}, e
	}
	if old == nil && h.PreparedPartitionOwner != "" {
		defer preparedTaskFixtureLock(s.Directory, "acceptance-lock-busy")()
	}
	var e error
	if h.AcceptanceDeadline == 0 {
		e = publication.PublishUntimedCompletionWithLockWait(ctx, s.Root, h.Acceptance, inventoryAcceptance(h), 0)
	} else {
		e = publication.PublishTimedCompletion(ctx, s.Root, h.Acceptance, inventoryAcceptance(h), time.Unix(0, h.AcceptanceDeadline))
	}
	if e != nil {
		return DurableTask{}, e
	}
	if old == nil && h.PreparedPartitionOwner != "" {
		return s.preparationTask(ctx, h, "") // private first issuance, before the owner link
	}
	return s.Task(ctx, h.RunID, "")
}
func (s DurableStore) acceptedPreparation(ctx context.Context, h durableInventoryHead) error {
	end := time.Time{}
	if h.AcceptanceDeadline != 0 {
		end = time.Unix(0, h.AcceptanceDeadline)
	}
	return publication.VerifyCompletionContext(ctx, s.Root, h.Acceptance, inventoryAcceptance(h), end)
}

func (s DurableStore) preparationTask(ctx context.Context, h durableInventoryHead, task string) (DurableTask, error) {
	if ctx == nil || ctx.Err() != nil || task != "" && task != h.TaskID {
		return DurableTask{}, ErrDurableInventory
	}
	status := "PENDING"
	if h.Status == "CLAIMED" || s.acceptedPreparation(ctx, h) != nil {
		status = "UNCERTAIN_SPENT"
	} else if h.RunDeadline != 0 && time.Now().UnixNano() >= h.RunDeadline {
		status = "EXPIRED"
	}
	ops := map[string][]string{"current_task": {"lsp-trace", "census", "durable", "task", h.RunID}}
	if status == "PENDING" {
		ops["prepare"] = []string{"lsp-trace", "census", "durable", "prepare", h.RunID, h.TaskID}
	}
	return DurableTask{Schema: "lsp-trace.durable-inventory-task.v1", RunID: h.RunID, TaskID: h.TaskID, PreviousTaskID: h.PreviousTaskID, Sequence: h.Sequence, Phase: h.Phase, Role: h.Role, Status: status, Used: h.Used, Work: h.Work, Packets: h.Packets, Completeness: "UNKNOWN", DeadlineUnixNano: h.RunDeadline, RunDeadlineUnixNano: h.RunDeadline, Contract: TaskContract{Version: "lsp-trace.census-task-contract.v1", Operations: ops, StepByteLimit: h.StepByteLimit, RunByteLimit: h.Limit, RunPacketLimit: h.CompletionPacketLimit, StepPacketLimit: completionPacketWindow, Rules: "Prepare the next frozen source input once; no response body or judgment. After lost output observe current_task. Never retry an uncertain spent claim. Preparation is not publication."}}, nil
}

func (s DurableStore) PrepareFolderInput(ctx context.Context, run, task string) (DurableTask, error) {
	bad := func(e error) (DurableTask, error) { return DurableTask{}, e }
	h, old, e := s.headContext(ctx, run)
	if e != nil {
		return bad(e)
	}
	if h.ReviewGate != nil {
		return s.activateReview(ctx, h, old, task)
	}
	p := h.FolderPrep
	if p == nil || task != h.TaskID || h.Status != "READY" || s.acceptedPreparation(ctx, h) != nil {
		return bad(ErrDurableInventory)
	}
	if h.PreparedPartitionOwner != "" {
		ctx = publication.WithPreparationQuotaLockWait(ctx, 0)
	}
	if ctx.Err() != nil {
		return bad(ctx.Err())
	}
	i := p.Next
	control := 3 * prepControlQuote(len(p.Slots)) // claim CAS, successor CAS, acceptance
	if p.Origin != "" {
		// Extend each existing control quote by the actual additional JSON bytes.
		control += 3 * 32 * uint64(len(`,"Origin":""`)+len(p.Origin))
	}
	quote := control
	if i < len(p.Slots) {
		if p.Slots[i].Source.Valid() {
			quote += 128*uint64(p.Slots[i].Source.Bytes) + 262144
		}
	} else {
		var first publication.StoredObject
		for _, v := range p.Slots {
			if v.Evidence.Valid() {
				first = v.Evidence
				break
			}
		}
		build, e := chunkBuildQuote(first.Bytes)
		if e != nil {
			return bad(e)
		}
		quote += 32*uint64(h.State.Bytes) + build + 262144 + durablePlanningQuote(len(p.Slots))
	}
	if quote > h.remainingBytes() {
		if h.Limit != 0 {
			return bad(capacityRefusal(CapacityBytes, "bytes", h.Used, quote, h.Limit))
		}
		return bad(ErrDurableInventory)
	}
	if !h.packetAdmission(1) {
		if h.CompletionPacketLimit != 0 {
			return bad(capacityRefusal(CapacityPackets, "packets", h.Packets, 1, h.CompletionPacketLimit))
		}
		return bad(ErrDurableInventory)
	}
	prior := h.Used
	p.Paid += quote
	h.Used += quote
	h.Work = h.Used * 32
	h.Packets++
	h.Status = "CLAIMED"
	claimed, e := s.change(ctx, old, h)
	if e != nil {
		return bad(e)
	}
	b, e := h.sliceBudget(time.Time{}, quote, prior, 0)
	if e != nil {
		return bad(e)
	}
	if e = b.Reserve(ctx, control); e != nil {
		return bad(e)
	}
	if i < len(p.Slots) {
		v := &p.Slots[i]
		if v.Source.Valid() {
			v.Evidence, v.Payload, e = sc.PrepareStagedFolderInput(ctx, s.Root, v.Source, run, v.Lead, h.Actor, p.Pins, p.Limits, b)
			if e != nil {
				return bad(e)
			}
		}
		p.Next++
		h.Status = "READY"
		h.PreviousTaskID = h.TaskID
		if p.Origin != "" && p.Next == len(p.Slots) {
			h.TaskID = resetTaskID(p.Origin, "PrepareInputs")
		} else {
			h.TaskID, e = newDurableID()
			if e != nil {
				return bad(e)
			}
		}
		h.Sequence++
		return s.commitPreparation(ctx, claimed, h)
	}
	// Only a completed cursor can consume all the prepared references. Preserve
	// its paid prefix; semantic sequence numbers count semantic tasks only.
	v, e := s.state(ctx, h, b)
	if e != nil || len(v.Prepared) != len(p.Slots) {
		return bad(ErrDurableInventory)
	}
	payloads := make([]uint64, len(p.Slots))
	adapters := make([]int, len(p.Slots))
	for j, slot := range p.Slots {
		if !slot.Source.Valid() {
			if v.Report.Dispositions[j].Status != "UNAVAILABLE" {
				return bad(ErrDurableInventory)
			}
			continue
		}
		if slot.Lead != v.Report.Census[j].ID || v.Report.Dispositions[j].Status != "PREPARATION_PENDING" {
			return bad(ErrDurableInventory)
		}
		v.Prepared[j] = slot.Evidence
		payloads[j], adapters[j] = slot.Payload, p.Limits.MaxAdapterBytes
		v.Report.Dispositions[j] = Disposition{slot.Lead, "PREPARED", "DESCRIBE_PENDING"}
		recordInventoryStage(&v.Report, "native_preparation", true)
	}
	nextPrepared(&v)
	if v.Cursor >= len(v.Prepared) {
		return bad(ErrDurableInventory)
	}
	v.RecordsVersion = p.RecordsVersion
	h.RecordsVersion = p.RecordsVersion
	h.FolderPrep = nil
	h.Phase = "Describe"
	h.Sequence = 0
	// The final plan below already issues DurableWait. Establish that same
	// wait mode before allocating the first task identity, rather than requiring
	// a temporary run timer solely to survive issueNext's old expiry check.
	if h.RunDeadline == 0 {
		h.Completion.DurableWait = true
		h.Completion.PortableDiscovery = true
		h.Completion.StagedDescribe = true
	}
	// Keep the preparation task as the actual predecessor.
	if e = s.issueNext(&h, v); e != nil {
		return bad(fmt.Errorf("prepare issue: %w", e))
	}
	if p.Origin != "" {
		if h.PreviousTaskID != resetTaskID(p.Origin, "PrepareInputs") {
			return bad(ErrDurableInventory)
		}
		h.TaskID = resetTaskID(p.Origin, "Describe")
	}
	if e = s.buildDelivery(ctx, &h, b); e != nil {
		return bad(fmt.Errorf("prepare delivery: %w", e))
	}
	h.State, e = s.saveState(ctx, v, b)
	if e != nil {
		return bad(e)
	}
	if e = b.Reserve(ctx, durablePlanningQuote(len(v.Prepared))); e != nil {
		return bad(e)
	}
	h.Completion, e = firstDescribePlan(v.Prepared, v.Cursor, h.Input, h.State.Bytes, p.Limits)
	h.Deadline = h.RunDeadline
	if e != nil {
		return bad(e)
	}
	h.Completion.Payloads, h.Completion.Adapters = payloads, adapters
	h.Completion.Manifest = v.ManifestCost
	h.Completion.PreparationUsed = h.Used
	h.Completion.PreparationPackets = h.Packets
	h.Completion.DurableWait = true
	h.SuccessorReserve, h.SuccessorPackets, e = successorEscrow(h)
	if e != nil {
		return bad(fmt.Errorf("prepare escrow: %w", e))
	}
	if e = h.startCapacityRefusal(); e != nil {
		// The handoff claim already advanced the ledger. Its rejected
		// successor is not a pre-effect refusal of this task.
		return bad(ErrDurableInventory)
	}
	h.AcceptanceDeadline = h.Deadline // deadline for this publication, not for the reader
	h.Completion.DurableWait = true
	h.Deadline, h.RunDeadline = 0, 0
	result, err := s.commitPreparation(ctx, claimed, h)
	if err != nil {
		return bad(fmt.Errorf("prepare commit: %w", err))
	}
	return result, nil
}
