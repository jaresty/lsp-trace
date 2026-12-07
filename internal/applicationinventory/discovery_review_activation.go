//go:build darwin || linux

package applicationinventory

import (
	"context"
	"time"
)

// Three bounded head passes (claim, install and acceptance), plus verified
// delivery-index reopen. Never a payment for applying a semantic decision.
const reviewActivationQuote uint64 = 3*32*16384 + 16*16384

func activationPackets(h durableInventoryHead) uint64 {
	if h.ReviewActivationSpent != 0 {
		return 1
	}
	return 0
}

// The sealed delivery index already names its future Reviewer. Only this
// controller ID is advertised until the index is verified under its claim.
// The controller occupies no semantic sequence number or additional lease.
type reviewGate struct {
	ID      string
	Claimed bool
}

func (h durableInventoryHead) validReviewActivation() bool {
	g := h.ReviewGate
	if h.ProposalTaskID == "" {
		return g == nil && h.ReviewActivationSpent == 0
	}
	if !h.incremental() || !h.Completion.PortableDiscovery || !validDurableID(h.ProposalTaskID) {
		return false
	}
	if g == nil {
		return h.ReviewActivationSpent == reviewActivationQuote && (h.Phase == "Reviewer" || h.Phase == "Published")
	}
	if h.Phase != "Reviewer" || h.Role != "reviewer" || h.Status != "READY" || !validDurableID(g.ID) || g.ID != h.PreviousTaskID || g.ID == h.TaskID || g.ID == h.ProposalTaskID {
		return false
	}
	if h.Delivery.Next != 0 || !h.Input.Valid() || !h.Delivery.Index.Valid() || h.Delivery.Index.Bytes > 16384 {
		return false
	}
	if g.Claimed {
		return h.ReviewActivationSpent == reviewActivationQuote
	}
	return h.ReviewActivationSpent == 0
}
func (s DurableStore) reviewGateTask(ctx context.Context, h durableInventoryHead, task string) (DurableTask, error) {
	g := h.ReviewGate
	if ctx == nil || ctx.Err() != nil || task != "" && task != g.ID {
		return DurableTask{}, ErrDurableInventory
	}
	status := "PENDING"
	ops := map[string][]string{"current_task": {"lsp-trace", "census", "durable", "task", h.RunID}}
	switch {
	case g.Claimed || s.accepted(h) != nil:
		status = "UNCERTAIN_SPENT"
	case time.Now().UnixNano() >= h.Deadline:
		status = "EXPIRED"
	default:
		ops["prepare"] = []string{"lsp-trace", "census", "durable", "prepare", h.RunID, g.ID}
	}
	return DurableTask{
		Schema: "lsp-trace.durable-inventory-task.v1", RunID: h.RunID, TaskID: g.ID, PreviousTaskID: h.ProposalTaskID,
		Phase: "ActivateReview", Sequence: h.Sequence, Status: status, Role: "controller", Completeness: "UNKNOWN",
		DeadlineUnixNano: h.Deadline, RunDeadlineUnixNano: h.RunDeadline, SemanticReservedNS: h.SemanticNS,
		Used: h.Used, Work: h.Work, Packets: h.Packets,
		Contract: TaskContract{Version: "lsp-trace.census-task-contract.v1", Operations: ops,
			StepByteLimit: h.StepByteLimit, RunByteLimit: h.Limit, StepPacketLimit: completionPacketWindow, RunPacketLimit: h.CompletionPacketLimit,
			Rules: "Activate the sealed proposal for full review. No answer body. After lost output observe current_task; do not replay a spent activation."},
	}, nil
}
func (s DurableStore) activateReview(ctx context.Context, h durableInventoryHead, old []byte, task string) (DurableTask, error) {
	g := h.ReviewGate
	if task != g.ID || g.Claimed || s.accepted(h) != nil || reviewActivationQuote > h.remainingBytes() || !h.packetAdmission(1) {
		return DurableTask{}, ErrDurableInventory
	}
	ctx, cancel := context.WithDeadline(ctx, time.Unix(0, h.Deadline))
	defer cancel()
	g.Claimed = true
	h.ReviewActivationSpent = reviewActivationQuote
	h.Used += reviewActivationQuote
	h.Work = h.Used * 32
	h.Packets++
	claimed, e := s.change(ctx, old, h)
	if e != nil {
		return DurableTask{}, e
	}
	if _, e = s.readChunkIndex(h); e != nil {
		return DurableTask{}, e
	}
	h.ReviewGate = nil
	h.AcceptanceDeadline = h.Deadline
	return s.commitPreparation(ctx, claimed, h)
}
