//go:build darwin || linux

package applicationinventory

// CapacityRefusal contains only bounded accounting scalars, never a head, run
// locator, source content or identity. Preparation effects precede this refusal;
// no durable head has been published. It grants no permission to retry.
type CapacityRefusal struct {
	Reason  string
	Metrics *CapacityMetrics
}

type CapacityMetrics struct {
	Unit                                        string
	Spent, Protected, Limit, Available, Deficit uint64
}

const (
	CapacityInvalidQuote = "CAPACITY_INVALID_QUOTE"
	CapacityBytes        = "CAPACITY_BYTES"
	CapacityWork         = "CAPACITY_WORK"
	CapacityPackets      = "CAPACITY_PACKETS"
)

func (e *CapacityRefusal) Error() string { return e.Reason }
func (e *CapacityRefusal) Unwrap() error { return ErrDurableInventory }

func capacityRefusal(reason, unit string, spent, protected, limit uint64) error {
	// Callers establish spent <= limit and protected > available. Subtraction
	// rather than addition avoids overflow, including on hostile scalar states.
	available := limit - spent
	return &CapacityRefusal{reason, &CapacityMetrics{unit, spent, protected, limit, available, protected - available}}
}

// startCapacityRefusal is the actual Start preadmission guard, not a second
// policy. The existing quote/byte/work/packet precedence and equality admission
// are preserved. Malformed counters cannot turn subtraction into underflow.
func (h durableInventoryHead) startCapacityRefusal() error {
	if h.observationalSemantic() {
		if !h.validLimits() || !h.completionValid() {
			return ErrDurableInventory
		}
		return nil
	}
	protected, packets, ok := h.protectedCapacity()
	if !ok || !h.validLimits() || h.Work > h.workLimit() {
		return &CapacityRefusal{Reason: CapacityInvalidQuote}
	}
	if protected > h.remainingBytes() {
		return capacityRefusal(CapacityBytes, "bytes", h.Used, protected, h.Limit)
	}
	if protected > (h.workLimit()-h.Work)/32 {
		// A valid protectedCapacity quote is <=64 MiB, so *32 is bounded.
		return capacityRefusal(CapacityWork, "work_units", h.Work, protected*32, h.workLimit())
	}
	// Start has not spent a packet. Both the forward window and any
	// explicitly smaller cumulative ceiling must cover this first delivery.
	limit := completionPacketWindow
	if h.incremental() && h.CompletionPacketLimit != 0 {
		limit = min(limit, h.CompletionPacketLimit)
	}
	if h.incremental() && h.Packets != 0 {
		if !h.packetAdmission(packets) {
			if packets > completionPacketWindow {
				return capacityRefusal(CapacityPackets, "packets", 0, packets, completionPacketWindow)
			}
			if h.CompletionPacketLimit != 0 && h.Packets <= h.CompletionPacketLimit {
				return capacityRefusal(CapacityPackets, "packets", h.Packets, packets, h.CompletionPacketLimit)
			}
			return &CapacityRefusal{Reason: CapacityInvalidQuote}
		}
		return nil
	}
	if packets > limit {
		return capacityRefusal(CapacityPackets, "packets", 0, packets, limit)
	}
	return nil
}
