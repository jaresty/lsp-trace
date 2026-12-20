//go:build darwin || linux

package applicationinventory

import (
	"context"
	"time"
)

// Semantic operations are authenticated by the frozen acceptance and exact CAS,
// not by forecast prices. This policy applies to legacy and record-mode semantic
// heads alike. Acquisition owners retain their separately declared contracts.
func (h durableInventoryHead) observationalSemantic() bool {
	if h.FolderPrep != nil || ownedPhase(h) || h.MixedDescribe != nil || h.OrdinaryReader != nil {
		return false
	}
	switch h.Phase {
	case "Describe", "DescriptionReview", "GroupDecision", "Reviewer", "Published":
		return true
	}
	return false
}

func (h durableInventoryHead) semanticCompletionShape() bool {
	if h.RecordsVersion != "" && (h.RecordsVersion != RecordsVersionV1 || h.Schema != discoveryInventoryHeadVersion) {
		return false
	}
	if !h.descriptionReviewShape() {
		return false
	}
	if !h.validLimits() || h.Status != "READY" && h.Status != "CLAIMED" || h.Sequence < 1 || h.CompletionCursor < 0 {
		return false
	}
	p := h.Completion
	if p.Version != durableQuoteVersion || p.PortableDiscovery && h.Schema != discoveryInventoryHeadVersion || p.StagedDescribe && h.Phase != "Describe" || len(p.Inputs) != len(p.Payloads) || len(p.Inputs) != len(p.Adapters) || h.Used < p.PreparationUsed || h.Packets < p.PreparationPackets {
		return false
	}
	eligible := 0
	for i, n := range p.Inputs {
		if n < 0 {
			return false
		}
		if n == 0 {
			if p.Payloads[i] != 0 || p.Adapters[i] != 0 {
				return false
			}
			continue
		}
		if !p.Limits.Valid() || p.Payloads[i] == 0 || p.Adapters[i] < 1 || p.Adapters[i] > p.Limits.MaxAdapterBytes {
			return false
		}
		eligible++
	}
	if h.exactDescriptionReview() {
		if h.DescriptionTransitions > int(^uint(0)>>1)-3 {
			return false
		}
		expected := h.DescriptionTransitions + 1
		if h.Phase == "Reviewer" {
			expected++
		}
		if h.Phase == "Published" {
			expected += 2
		}
		if h.Sequence != expected {
			return false
		}
	} else {
		switch h.Phase {
		case "Describe":
			if h.Sequence > eligible {
				return false
			}
		case "GroupDecision":
			if h.Sequence-1 != eligible {
				return false
			}
		case "Reviewer":
			if h.Sequence-2 != eligible {
				return false
			}
		case "Published":
			if h.Sequence-3 != eligible {
				return false
			}
		}
	}
	if c := h.ClaimedRecord; c != nil {
		if h.Status != "CLAIMED" || h.Phase != "Describe" || h.RecordsVersion != RecordsVersionV1 || c.RunID != h.RunID || !c.valid() {
			return false
		}
	}
	expected := h.Sequence - 1
	if h.RetainedDescribeRevision != nil && !h.retainedDescribeRevisionShapeV4() {
		return false
	}
	if h.Status == "CLAIMED" {
		if h.RetainedDescribeRevision == nil || h.RetainedDescribeRevision.Stage != "CLAIMED" {
			expected++
		}
	}
	if h.Phase == "Published" {
		return h.CompletionCursor == expected || h.CompletionCursor == expected+1
	}
	if h.CompletionCursor != expected {
		return false
	}
	return true
}

func (s DurableStore) reserveSemantic(ctx context.Context, h durableInventoryHead, old []byte, observed uint64, claim, required bool) (durableInventoryHead, []byte, error) {
	if ctx == nil {
		return h, nil, ErrDurableInventory
	}
	if e := ctx.Err(); e != nil {
		return h, nil, e
	}
	if h.ReviewerRecovery != nil || h.Status != "READY" || !h.completionValid() || s.accepted(h) != nil {
		return h, nil, ErrDurableInventory
	}
	if !h.durableDescribeWait() && h.Phase != "Published" {
		var cancel context.CancelFunc
		ctx, cancel = context.WithDeadline(ctx, time.Unix(0, h.operationDeadline()))
		defer cancel()
	}
	// A claim observes an attempted operation, not imaginary unread evidence or
	// a future allocation. Persist identity only after authenticating the original.
	if claim {
		observed = 0
		h.Status = "CLAIMED"
		h.ClaimedRecord = h.recordSelection
	}
	if observed > ^uint64(0)/32-h.Used || h.Packets == ^uint64(0) {
		return h, nil, ErrDurableInventory
	}
	if required {
		if h.CompletionCursor == int(^uint(0)>>1) {
			return h, nil, ErrDurableInventory
		}
		h.CompletionCursor++
	}
	h.Used += observed
	h.Work = h.Used * 32
	h.Packets++
	raw, e := s.change(ctx, old, h)
	return h, raw, e
}
