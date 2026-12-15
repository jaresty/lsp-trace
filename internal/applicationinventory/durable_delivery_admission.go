//go:build darwin || linux

package applicationinventory

import (
	"context"
	"fmt"
	is "lsp-trace/internal/inventorysuccessor"
	cat "lsp-trace/internal/provisionalfeaturecatalog"
	"os"
	"strings"

	"lsp-trace/internal/publication"
)

func durablePlanningQuote(n int) uint64 { return uint64(n)*512 + 32768 }

func successorInputUpper(h durableInventoryHead) int {
	switch h.Phase {
	case "Describe":
		ordinal := 0
		for _, n := range h.Completion.Inputs {
			if n > 0 {
				ordinal++
				if ordinal == h.Sequence+1 {
					return n
				}
			}
		}
		return h.Completion.BaseUpper
	case "GroupDecision":
		return h.Completion.ProposedUpper
	}
	return 0
}

// A durable folder tracks cumulative work separately; a sum of forecast
// operands needs overflow protection, not a default single-operation cap.
func (h durableInventoryHead) forecastLimit() uint64 {
	if h.incremental() && h.Completion.DurableWait {
		return ^uint64(0) / 32
	}
	return durableRunLimit
}

func successorEscrow(h durableInventoryHead) (uint64, uint64, error) {
	n := successorInputUpper(h)
	if n == 0 {
		return 0, 0, nil
	}
	build, e := chunkBuildQuote(n)
	if e != nil {
		return 0, 0, e
	}
	delivery, packets, e := chunkDeliveryQuote(n, int(chunkIndexUpper(n)), 0)
	total, ok := sumWithin(h.forecastLimit(), build, delivery)
	if e != nil || !ok {
		return 0, 0, ErrDurableInventory
	}
	return total, packets, nil
}

func proposalDeliveryUpper(base, answer, worst int) int {
	// ApplyNativeDecisionV3 reuses the base evidence and changes only the
	// supplied decision fields, membership counts and fixed lineage metadata.
	// Allow 3x for replacement UTF-8 and 6x JSON escaping; field punctuation
	// is already present in the submitted decision. The fixed slack covers
	// digests, status and decimal counters. Never narrow the semantic review.
	if base < 1 || base > 8<<20 || answer < 1 || answer > 65536 {
		return worst
	}
	return min(worst, base+18*answer+4096)
}

// submitPlan is length-only preflight, funded by the prior claim. It neither parses a judgment nor opens an
// evidence object. The canonical adapter's actual byte length bounds its future
// record, including escaping, exactly as the original adapter ceiling did.
// Invalid responses are NOT accepted by this sizing: the original parser still
// runs after the permanent claim with its unchanged allocation and grammar.
func submitPlan(h durableInventoryHead, answerBytes int) (durableCompletionPlan, uint64, uint64, error) {
	p := h.Completion
	if p.StagedDescribe {
		if !h.stagedDescribeValid() || h.CompletionCursor != h.Sequence-1 || answerBytes < 1 || answerBytes > p.Limits.MaxAdapterBytes {
			return p, 0, 0, ErrDurableInventory
		}
		p.Adapters = append([]int(nil), p.Adapters...)
		ordinal := 0
		for i, n := range p.Inputs {
			if n == 0 {
				continue
			}
			ordinal++
			if ordinal == h.Sequence {
				p.Adapters[i] = answerBytes
			}
			if ordinal != h.Sequence+1 {
				continue
			}
			build, e := chunkBuildQuote(n)
			if e != nil {
				return p, 0, 0, e
			}
			delivery, packets, e := chunkDeliveryQuote(n, int(chunkIndexUpper(n)), 0)
			if e != nil {
				return p, 0, 0, e
			}
			future := h
			future.Sequence++
			esc, pk, e := successorEscrow(future)
			if e != nil {
				return p, 0, 0, e
			}
			delivery, ok := capacitySum(delivery, esc)
			if !ok {
				return p, 0, 0, ErrDurableInventory
			}
			paid, ok := capacitySum(p.Stages[h.CompletionCursor], build)
			if !ok {
				return p, 0, 0, ErrDurableInventory
			}
			evidence := uint64(n) + uint64(p.Limits.MaxAdapterBytes) + 2048
			if evidence > 8<<20 {
				return p, 0, 0, ErrDurableInventory
			}
			q := describeStageWork(16*p.StateUpper+65536+durablePlanningQuote(len(p.Inputs)), uint64(n), evidence, p.Limits)
			p.Stages = append([]uint64(nil), p.Stages...)
			p.Stages[h.CompletionCursor] = paid
			p.Stages = append(p.Stages, q)
			return p, delivery, packets + pk, nil
		}
		// All Describe answers now have measured lengths; plan the catalog.
		if ordinal != h.Sequence {
			return p, 0, 0, ErrDurableInventory
		}
	}
	if len(p.Inputs) != len(p.Payloads) || len(p.Inputs) != len(p.Adapters) || len(p.Inputs) > 10000 {
		return p, 0, 0, ErrDurableInventory
	}
	adapters := append([]int(nil), p.Adapters...)
	if h.Phase == "Describe" && answerBytes > 0 && answerBytes <= p.Limits.MaxAdapterBytes {
		ordinal := 0
		for i, n := range p.Inputs {
			if n > 0 {
				ordinal++
				if ordinal == h.Sequence {
					adapters[i] = answerBytes
					break
				}
			}
		}
	}
	refs := make([]publication.StoredObject, len(p.Inputs))
	for i, n := range p.Inputs {
		if n > 0 {
			refs[i] = publication.StoredObject{ID: strings.Repeat("0", 64), Bytes: n}
		}
	}
	limit := h.forecastLimit()
	next, e := completionBoundsWithin(refs, p.InitialStateBytes, p.Manifest, p.Limits, p.Payloads, adapters, h.incremental(), limit)
	if e != nil || (!p.StagedDescribe && len(next.Stages) != len(p.Stages)) || (p.StagedDescribe && len(next.Stages) != len(p.Stages)+3) {
		return p, 0, 0, ErrDurableInventory
	}
	next.DurableWait = p.DurableWait
	var projectionWrite uint64
	if p.PortableDiscovery {
		proposalUpper := next.ProposedUpper
		var reopen uint64
		if h.incremental() && h.Phase == "GroupDecision" {
			var valid bool
			proposalUpper, valid = decisionViewUpper(answerBytes)
			if !valid {
				return p, 0, 0, ErrDurableInventory
			}
			projectionWrite = decisionViewWrite(proposalUpper)
			reopen = decisionViewRead(proposalUpper)
		}
		if h.Schema != discoveryInventoryHeadVersion || next.fundDiscoveryViewWithin(h.incremental(), proposalUpper, reopen, limit) != nil {
			return p, 0, 0, ErrDurableInventory
		}
	}
	h.referenceCompletion(&next)
	next.StreamUpper = p.StreamUpper
	if next.StreamUpper > 0 {
		idx := len(next.Stages) - 1
		if next.Stages[idx] == overStepQuote || next.Stages[idx] < 8*localInventoryBytes {
			return p, 0, 0, ErrDurableInventory
		}
		n, ok := capacitySum(next.Stages[idx]-8*localInventoryBytes, 8*uint64(next.StreamUpper))
		if !ok {
			return p, 0, 0, ErrDurableInventory
		}
		next.Stages[idx] = n
	}
	next.CommitmentReview = p.CommitmentReview
	next.OrdinaryV1Review = p.OrdinaryV1Review
	if next.OrdinaryV1Review != nil {
		next.ReviewerFundingFixture = p.ReviewerFundingFixture
	}
	ordinaryUpper := p.OrdinaryV1Upper
	if arm := os.Getenv("V6_REVIEW_FUNDING_FIXTURE"); h.Phase == "GroupDecision" && h.incremental() && (os.Getenv("ORDINARY_V1_SYNTHETIC_STREAM") == "1" || os.Getenv("ORDINARY_V1_SYNTHETIC_STREAM") == "grammar") && (arm == "exact" || arm == "short") {
		// Keep the original fixture and admit only the exact-arm dense shape.
		smallFixture := len(p.Inputs) == 4 && len(p.Stages) == 7
		denseExactFixture := arm == "exact" && len(p.Inputs) == 8 && len(p.Stages) == 11
		if is.PreparedRouteThreshold() != 3 || !(smallFixture || denseExactFixture) || (os.Getenv("ORDINARY_V1_SYNTHETIC_STREAM") == "grammar" && !denseExactFixture) {
			return p, 0, 0, ErrDurableInventory
		}
		ordinaryUpper = ordinaryV1SyntheticUpper
	}
	if ordinaryUpper != 0 && next.fundOrdinaryV1(ordinaryUpper) != nil {
		return p, 0, 0, ErrDurableInventory
	}
	next.PreparationUsed = p.PreparationUsed
	next.PreparationPackets = p.PreparationPackets
	// Spent stages are never requoted/refunded. The current semantic stage keeps
	// its original full allocation too; only its successor construction is added.
	for i := 0; i <= h.CompletionCursor; i++ {
		if p.StagedDescribe && i == h.CompletionCursor {
			// Only add catalog creation to the current paid Describe allocation.
			n := uint64(h.Input.Bytes)
			semantic := describeStageWork(16*next.StateUpper+65536+durablePlanningQuote(len(next.Inputs)), n, n+uint64(answerBytes)+2048, next.Limits)
			if next.Stages[i] < semantic {
				return p, 0, 0, ErrDurableInventory
			}
			var ok bool
			next.Stages[i], ok = sumWithin(limit, p.Stages[i], next.Stages[i]-semantic)
			if !ok {
				return p, 0, 0, ErrDurableInventory
			}
			break
		}
		next.Stages[i] = p.Stages[i]
	}
	nextBytes := 0
	switch h.Phase {
	case "Describe":
		ordinal := 0
		for _, n := range p.Inputs {
			if n > 0 {
				ordinal++
				if ordinal == h.Sequence+1 {
					nextBytes = n
					break
				}
			}
		}
		if nextBytes == 0 {
			nextBytes = next.BaseUpper
		}
	case "GroupDecision":
		nextBytes = next.ProposedUpper
		if h.incremental() {
			nextBytes = proposalDeliveryUpper(h.Input.Bytes, answerBytes, nextBytes)
		}
	case "Reviewer": // Published has no required caller evidence pass.
	default:
		return p, 0, 0, ErrDurableInventory
	}
	var build, delivery, packets uint64
	if nextBytes > 0 {
		build, e = chunkBuildQuote(nextBytes)
		if e != nil {
			return p, 0, 0, e
		}
		delivery, packets, e = chunkDeliveryQuote(nextBytes, int(chunkIndexUpper(nextBytes)), 0)
		if e != nil {
			return p, 0, 0, e
		}
	}
	allocation, ok := sumWithin(min(limit, h.remainingBytes()), next.Stages[h.CompletionCursor], build, projectionWrite)
	if !ok {
		return p, 0, 0, ErrDurableInventory
	}
	next.Stages[h.CompletionCursor] = allocation
	future := h
	future.Completion = next
	future.Sequence++
	switch h.Phase {
	case "Describe":
		if h.Sequence == len(next.Stages)-3 {
			future.Phase = "GroupDecision"
		}
	case "GroupDecision":
		future.Phase = "Reviewer"
	case "Reviewer":
		future.Phase = "Published"
	}
	escrow, escrowPackets, e := successorEscrow(future)
	if e != nil {
		return p, 0, 0, e
	}
	delivery, ok = sumWithin(limit, delivery, escrow)
	if !ok {
		return p, 0, 0, ErrDurableInventory
	}
	return next, delivery, packets + escrowPackets, nil
}

// Check only the decoded exact READY predecessor. No state, catalog, delivery
// index or publication artifact is opened here. Result funding is independent
// of successor input escrow. The original paid planner and CAS still run.
func reviewerFundingFits(h durableInventoryHead) bool {
	q := h.Completion.ReviewerFundingFixture
	if h.Phase != "Reviewer" {
		return true
	}
	if q == nil {
		return h.Completion.OrdinaryV1Upper == 0
	}
	i := h.CompletionCursor
	p := h.Completion.Stages
	if i < 0 || len(p) < 2 || i != len(p)-2 || q.Reviewer == 0 || q.Result == 0 || q.Reviewer > p[i] || q.Result > p[i+1] {
		return false
	}
	read, packets, ok := h.deliveryRemaining()
	review, summed := capacitySum(p[i], read)
	if !ok || !summed || review > h.StepByteLimit || p[i+1] > h.StepByteLimit || h.Work > h.workLimit() {
		return false
	}
	left := min(h.remainingBytes(), (h.workLimit()-h.Work)/32)
	return review <= left && p[i+1] <= left-review && packets <= ^uint64(0)-2 && h.packetAdmission(packets+2)
}

func (s DurableStore) claimSubmit(ctx context.Context, h durableInventoryHead, old []byte, answerBytes int, sizingAllowance ...*int) (durableInventoryHead, []byte, uint64, error) {
	logging := h.Phase == "GroupDecision" && os.Getenv("CENSUS_FIRST_DESCRIBE_CHILD") == "consumer" && denseFixtureDiagnosticEnabled()
	diag := func(format string, args ...any) {
		if logging {
			fmt.Fprintf(os.Stderr, "dense-group-decision claimSubmit "+format+"\n", args...)
		}
	}
	bad := func() (durableInventoryHead, []byte, uint64, error) { return h, nil, 0, ErrDurableInventory }
	if ctx == nil || ctx.Err() != nil || h.Status != "READY" || !h.completionValid() || !reviewerFundingFits(h) || s.accepted(h) != nil {
		diag("first_return=initial_admission")
		return bad()
	}
	original := h
	baseAllocation := h.Completion.Stages[h.CompletionCursor]
	// Fund sizing/array construction before doing it. A lost process here leaves
	// the ordinary CLAIMED state and cannot renew this planning allowance.
	upper, sizing, quoteErr := fixtureSizingPrepay(h, answerBytes)
	if quoteErr != nil {
		diag("first_return=whole_sizing_quote err=%v", quoteErr)
		return bad()
	}
	if len(sizingAllowance) == 1 {
		*sizingAllowance[0] = upper
	}
	var e error
	diag("reserve demand=%d available_bytes=%d work=%d work_limit=%d step_limit=%d", baseAllocation, h.remainingBytes(), h.Work, h.workLimit(), h.StepByteLimit)
	h, old, e = s.reserveWithSizingPrepay(ctx, h, old, baseAllocation, true, true, sizing)
	if e != nil {
		diag("first_return=reserve err=%v", e)
		return bad()
	}
	// Replan from the original cursor, using the paid current stage from
	// the exact CAS. submitPlan preserves it and only adds successor build.
	baseAllocation = h.Completion.Stages[original.CompletionCursor]
	original.Completion.Stages = h.Completion.Stages
	diag("reserve ok allocation=%d sizing_prepaid=%d", baseAllocation, sizing)
	next, delivery, packets, e := submitPlan(original, answerBytes)
	if e != nil {
		diag("first_return=submitPlan answer_bytes=%d err=%v", answerBytes, e)
		return bad()
	}
	diag("submitPlan ok delivery=%d packets=%d", delivery, packets)
	currentRead, currentPackets, ok := h.deliveryRemaining()
	if !ok {
		diag("first_return=deliveryRemaining bytes=%d packets=%d", currentRead, currentPackets)
		return bad()
	}
	diag("deliveryRemaining ok bytes=%d packets=%d", currentRead, currentPackets)
	allocation := next.Stages[original.CompletionCursor]
	if allocation < baseAllocation {
		diag("first_return=allocation_underflow allocation=%d base=%d", allocation, baseAllocation)
		return bad()
	}
	topup := allocation - baseAllocation
	futureStages := next.Stages[h.CompletionCursor:]
	// On the incremental route only the immediately advertised successor needs
	// admission. Do not escrow the remainder of the census at every submit.
	if h.incremental() && len(futureStages) > 0 {
		futureStages = futureStages[:1]
	}
	if original.incremental() && original.Completion.DurableWait {
		// Only this claim spends the top-up and any unread current pages.
		// The next operation checks its own grant before doing work.
		futureStages, delivery, packets = nil, 0, 0
	}
	tail, ok := capacitySum(futureStages...)
	required, sumOK := sumWithin(original.forecastLimit(), topup, currentRead, tail, delivery)

	diag("arithmetic topup=%d current_read=%d tail=%d delivery=%d required=%d tail_ok=%t sum_ok=%t", topup, currentRead, tail, delivery, required, ok, sumOK)

	if !sumOK && ok && original.incremental() && original.Completion.PortableDiscovery && original.Phase == "GroupDecision" {
		// Materialize the complete proposal and its delivery index in this claim.
		// The separately advertised activation must fit *together with* full review
		// and delivery. Lifetime limits still protect both operations, not just one.
		_, cOK := capacitySum(allocation, currentRead) // include the base CAS already paid on this submit
		current := topup + currentRead                 // only unpaid bytes against the lifetime ledger
		future, fOK := capacitySum(tail, delivery, reviewActivationQuote)
		if !fOK && cOK && next.OrdinaryV1Upper == 0 && tail != overStepQuote && next.BaseUpper >= 4096 {
			// Only the unspent reviewer may switch reconciliation strategies. Preserve
			// owner validation and publication; replace description reopens/copies and
			// the redundant corrected catalog decode with exact commitment verification.
			sum := uint64(next.BaseUpper - 4096)
			p := uint64(len(next.Stages) - 3)
			grown := uint64(next.ProposedUpper)
			oldJoin := 8*sum + p*(16384+4096) + 9*grown + 4097
			newJoin := cat.ReviewedBindingQuote(grown, sum, p) + normalizedDisplayQuote(p)
			// Use the actual sealed base length as this operation's funded stream window,
			// not a format limit. Exact length is checked before any file effect.
			streamUpper := original.Input.Bytes
			oldJoin += localInventoryBytes // replace only the unspent output allowance
			newJoin += uint64(streamUpper)
			if oldJoin <= tail && newJoin < oldJoin {
				tail = tail - oldJoin + newJoin
				future, fOK = capacitySum(tail, delivery, reviewActivationQuote)
				next.Stages[h.CompletionCursor] = tail
				next.CommitmentReview = true
				next.StreamUpper = streamUpper
			}
		}
		if !cOK || !fOK || !h.packetAdmission(currentPackets+uint64(len(futureStages))+packets+1) {
			if logging {
				diag("first_return=split_funding current_ok=%t future_ok=%t current=%d future=%d tail=%d delivery=%d activation=%d packet_demand=%d available_bytes=%d", cOK, fOK, current, future, tail, delivery, reviewActivationQuote, currentPackets+uint64(len(futureStages))+packets+1, h.remainingBytes())
			}
			return bad()
		}
		required = current + future
		sumOK = true
		h.splitReview = true
	}
	if logging {
		diag("remaining demand=%d available_bytes=%d available_work_bytes=%d packet_demand=%d packets_spent=%d", required, h.remainingBytes(), (h.workLimit()-h.Work)/32, currentPackets+uint64(len(futureStages))+packets, h.Packets)
	}
	if !ok || !sumOK || required > h.remainingBytes() || required > (h.workLimit()-h.Work)/32 || !h.packetAdmission(currentPackets+uint64(len(futureStages))+packets) {
		if logging {
			reason := "remaining_packets"
			switch {
			case !ok:
				reason = "tail_arithmetic"
			case !sumOK:
				reason = "required_arithmetic"
			case required > h.remainingBytes():
				reason = "remaining_bytes"
			case required > (h.workLimit()-h.Work)/32:
				reason = "remaining_work"
			}
			diag("first_return=%s", reason)
		}
		return bad()
	}
	h.Completion = next
	h.SuccessorReserve, h.SuccessorPackets = 0, 0
	// Skipping evidence does not create a refund or free packet credits. This is
	// conservative accounting, not an assertion that the caller read the input.
	h.Delivery.Next = h.Input.Bytes
	h.DeliverySpent += currentRead
	h.Used += topup + currentRead
	h.Work = h.Used * 32
	h.Packets += currentPackets
	h.Status = "CLAIMED"
	diag("final_reservation attempt allocation=%d topup=%d current_read=%d", allocation, topup, currentRead)
	raw, e := s.change(ctx, old, h)
	if e != nil {
		diag("first_return=final_reservation err=%v", e)
	} else {
		diag("final_reservation ok")
	}
	return h, raw, allocation, e
}
