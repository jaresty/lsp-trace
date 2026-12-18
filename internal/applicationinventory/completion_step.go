//go:build darwin || linux

package applicationinventory

// A zero run ceiling is meaningful only on the explicitly marked discovery
// head. The arithmetic bound below protects the cumulative 32x work counter;
// it is not credit issued to the run.
func (h durableInventoryHead) incremental() bool {
	return h.StepByteLimit == durableRunLimit && h.Schema == discoveryInventoryHeadVersion
}
func (h durableInventoryHead) validLimits() bool {
	if h.observationalSemantic() {
		return h.Used <= ^uint64(0)/32 && h.Work == h.Used*32
	}
	if h.StepByteLimit != 0 {
		return h.incremental() && h.Limit <= ^uint64(0)/32 && (h.Limit == 0 || h.Used <= h.Limit) && h.Used <= ^uint64(0)/32
	}
	return h.Limit > 0 && h.Limit <= h.runLimit() && h.Used <= h.Limit
}
func (h durableInventoryHead) remainingBytes() uint64 {
	limit := h.Limit
	if h.incremental() && limit == 0 {
		limit = ^uint64(0) / 32
	}
	if h.Used > limit {
		return 0
	}
	return limit - h.Used
}
func pastCharges(h durableInventoryHead) uint64 {
	v := h.Completion.PreparationUsed
	for _, n := range h.Completion.Stages[:h.CompletionCursor] {
		if n > ^uint64(0)-v {
			return ^uint64(0)
		}
		v += n
	}
	if h.DeliverySpent > ^uint64(0)-v {
		return ^uint64(0)
	}
	v += h.DeliverySpent
	if h.ReviewActivationSpent > ^uint64(0)-v {
		return ^uint64(0)
	}
	return v + h.ReviewActivationSpent
}

// packetAdmission bounds the whole protected forward window, independently of
// lifetime usage. Subtract before adding so even an uncapped counter cannot wrap.
const completionPacketWindow uint64 = 64

func (h durableInventoryHead) packetAdmission(need uint64) bool {
	if h.observationalSemantic() {
		return need <= ^uint64(0)-h.Packets
	}
	if (need > completionPacketWindow && !h.durableDescribeWait()) || need > ^uint64(0)-h.Packets {
		return false
	}
	limit := uint64(completionPacketWindow)
	if h.incremental() {
		limit = h.CompletionPacketLimit
		if limit == 0 {
			return true
		}
	} else if h.CompletionPacketLimit != 0 {
		return false
	}
	return h.Packets <= limit && need <= limit-h.Packets
}
