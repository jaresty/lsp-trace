//go:build darwin || linux

package applicationinventory

import (
	"context"
	"fmt"
	sc "lsp-trace/internal/inventorysuccessor/sourcecontinuation"
	cat "lsp-trace/internal/provisionalfeaturecatalog"
	"os"
)

// Diagnostic-only: report the recorded refusal without reserving more work.
func fixtureBoundDiag(b *sc.CallerBudgetV3, at string, err error) {
	if os.Getenv("DENSE_GROUP_DECISION_DIAGNOSTIC") != "1" {
		return
	}
	if err != nil {
		spent, demand, limit, ok := b.DeniedRecordedDebit()
		if ok {
			fmt.Fprintf(os.Stderr, "BOUND_DIAG %s err=%v demand=%d remaining=%d spent=%d limit=%d\n", at, err, demand, limit-spent, spent, limit)
			return
		}
	}
	fmt.Fprintf(os.Stderr, "BOUND_DIAG %s err=%v\n", at, err)
}

// Work on a separate in-memory reopen of the frozen proposal. The native
// transition consumes its own handle, not the proposal handle used to issue
// this task. Only the byte count escapes; no predicted artifact is stored.
func (s DurableStore) fixtureWholeOutputUpper(ctx context.Context, b *sc.CallerBudgetV3, h durableInventoryHead, v durableInventoryState, allowance int) (int, error) {
	if h.Phase != "Reviewer" || h.RunID != v.RunID || h.Input != v.Proposed || v.ProposalView == nil || h.Completion.CommitmentReview || len(h.Completion.Inputs) != 8 || len(h.Completion.Stages) != 11 || v.Report.PartitionAccounting == nil || len(v.Report.PartitionAccounting.Ranges) != 4 {
		fixtureBoundDiag(b, "entry.validation", ErrDurableInventory)
		return 0, ErrDurableInventory
	}
	c, err := cat.ReopenStoredNativeV3(ctx, s.Root, v.Proposed, b, v.Interpreter, false)
	fixtureBoundDiag(b, "reopen", err)
	if err != nil {
		return 0, fmt.Errorf("fixture bound reopen proposal: %w", err)
	}
	raw, err := c.Bytes(ctx)
	fixtureBoundDiag(b, "bytes", err)
	if err != nil {
		return 0, err
	}
	var frozen cat.NativeCatalogWireV3
	reserveErr := b.Reserve(ctx, 8*uint64(len(raw))+4096)
	fixtureBoundDiag(b, "decode.reserve", reserveErr)
	if reserveErr != nil {
		return 0, fmt.Errorf("fixture bound decode proposal: %w", ErrDurableInventory)
	}
	decodeErr := cat.DecodeNativeV3(raw, &frozen)
	fixtureBoundDiag(b, "decode", decodeErr)
	if decodeErr != nil || len(frozen.Evidence) != 8 {
		fixtureBoundDiag(b, "decode.validation", ErrDurableInventory)
		return 0, fmt.Errorf("fixture bound decode proposal: %w", ErrDurableInventory)
	}
	if err := b.Reserve(ctx, fixtureAnswerEncodeQuote); err != nil {
		return 0, fmt.Errorf("fixture bound answer encode: %w", err)
	}
	answer, err := fixtureReviewAnswer(frozen, v.Reviewer)
	fixtureBoundDiag(b, "answer", err)
	if err != nil {
		return 0, err
	}
	predicted, err := applyInventoryDecision(ctx, b, c, answer, true, v.Reviewer)
	fixtureBoundDiag(b, "predict", err)
	if err != nil {
		return 0, fmt.Errorf("fixture bound predict review: %w", err)
	}
	ds, err := s.descriptions(ctx, v, b)
	fixtureBoundDiag(b, "descriptions", err)
	if err != nil {
		return 0, fmt.Errorf("fixture bound descriptions: %w", err)
	}
	report, final, err := reconcileInventory(ctx, b, v.Report, ds, predicted)
	fixtureBoundDiag(b, "reconcile", err)
	if err != nil {
		return 0, fmt.Errorf("fixture bound reconcile: %w", err)
	}
	// Only Dispositions, UntouchedGaps and PartitionAccounting enter v1 from
	// Report. They are frozen or reconciled above; ledger counters do not enter.
	// The true issued task ID and the native predicted revision need no padding.
	// Use the same lineage validation and writer/oracle as actual publication.
	rawMax, err := fixtureAdmittedRawMax(frozen)
	if err != nil || rawMax != h.Completion.fixtureRawMax() || rawMax > allowance/6 {
		return 0, fmt.Errorf("fixture admission raw bound: frozen=%d bound=%d prepaid=%d: %w", rawMax, h.Completion.fixtureRawMax(), allowance, ErrDurableInventory)
	}
	stream := &portableStream{ctx: ctx, upper: allowance, ordinaryV1: true, rawMax: rawMax}
	_, err = s.projectFromProposalView(ctx, b, h, v, report, final, stream, allowance)
	fixtureBoundDiag(b, "project", err)
	if err != nil {
		return 0, fmt.Errorf("fixture bound projection: %w", err)
	}
	model, ok := stream.model.(discoveryInventory)
	if !ok || len(model.DecisionSteps) != 2 || len(model.EvidenceIDs) != 8 || len(model.MixedTraces) != 8 || len(model.Explanation.Items) != 8 || len(model.Groups) != 1 || len(model.Explanation.ProposedGroups) != 1 || !validFixtureSizingBytes(stream.bytes, allowance) {
		fixtureBoundDiag(b, "project.validation", ErrDurableInventory)
		return 0, ErrDurableInventory
	}
	fmt.Printf("fixture prospective upper=%d raw_max=%d dispositions=%d traces=%d evidence=%d ranges=%d steps=%d\n", stream.bytes, rawMax, len(model.Dispositions), len(model.MixedTraces), len(model.EvidenceIDs), len(model.PartitionAccounting.Ranges), len(model.DecisionSteps))
	return stream.bytes, nil
}

// Swap only the old experimental stream allowance for the computed allowance.
// Do not raise the per-step or lifetime limits and do not change spent stages.
func updateFixtureUpper(h *durableInventoryHead, upper, checkedAllowance int) error {
	plan := h.Completion
	old := plan.OrdinaryV1Upper
	i := h.CompletionCursor
	if !plan.ordinaryFixtureUpperValid(old) || i != 9 || len(plan.Stages) != 11 || h.Phase != "Reviewer" {
		return ErrDurableInventory
	}
	if checkedAllowance != 0 {
		q := plan.OrdinaryV1Review
		if q == nil || q.SizingAllowance != 0 {
			return ErrDurableInventory
		}
		binding := *q
		binding.SizingAllowance = checkedAllowance
		plan.OrdinaryV1Review = &binding
	}
	if !plan.ordinaryFixtureUpperValid(upper) {
		return ErrDurableInventory
	}
	stages := append([]uint64(nil), h.Completion.Stages...)
	oldReview := ordinaryV1ProjectionQuote(old) + 4*uint64(old)
	oldResult := ordinaryV1ResultQuote(old)
	if stages[i] == overStepQuote || stages[i+1] == overStepQuote || stages[i] < oldReview || stages[i+1] < oldResult {
		return ErrDurableInventory
	}
	reviewer, ok := capacitySum(stages[i]-oldReview, ordinaryV1ProjectionQuote(upper), 4*uint64(upper))
	result, ok2 := capacitySum(stages[i+1]-oldResult, ordinaryV1ResultQuote(upper))
	if !ok || !ok2 {
		return ErrDurableInventory
	}
	stages[i], stages[i+1] = reviewer, result
	plan.Stages, plan.OrdinaryV1Upper = stages, upper
	h.Completion = plan
	return nil
}

func fixtureStageFit(h durableInventoryHead) error {
	i := h.CompletionCursor
	read, packets, _ := h.deliveryRemaining()
	review, sum := capacitySum(h.Completion.Stages[i], read)
	result := h.Completion.Stages[i+1]
	var workLeft uint64
	if h.Work <= h.workLimit() {
		workLeft = (h.workLimit() - h.Work) / 32
	}
	left := min(h.remainingBytes(), workLeft)
	fit := sum && reviewerFundingFits(h)
	fmt.Printf("fixture stage fit=%t review_required=%d result_required=%d step_available=%d ledger_available=%d delivery_packets=%d\n", fit, review, result, h.StepByteLimit, left, packets)
	if !fit {
		return fmt.Errorf("fixture stage fit: %w", ErrDurableInventory)
	}
	return nil
}

const fixtureAnswerEncodeQuote = 2 * fixtureReviewAnswerLimit

// Price the whole predictive sizing operation from the exact READY head and
// submitted byte length only. Reuse the same description, proposal and view
// bounds as the frozen issuer/submit planner; no stored object is opened here.
func validFixtureSizingBytes(n, allowance int) bool { return n > 0 && n <= allowance }

func fixtureWholeSizingPrepay(h durableInventoryHead, answerBytes int) (uint64, error) {
	_, quote, err := fixtureSizingPrepay(h, answerBytes)
	return quote, err
}

func fixtureSizingPrepay(h durableInventoryHead, answerBytes int) (int, uint64, error) {
	p := h.Completion
	if h.Phase != "GroupDecision" || !h.incremental() || !p.PortableDiscovery || p.CommitmentReview || len(p.Inputs) != 8 || len(p.Stages) != 11 || os.Getenv("V6_REVIEW_FUNDING_FIXTURE") != "exact" || os.Getenv("ORDINARY_V1_SYNTHETIC_STREAM") != "grammar" {
		return 0, 0, nil
	}
	bad := func() (int, uint64, error) { return 0, 0, ErrDurableInventory }
	view, ok := decisionViewUpper(answerBytes)
	if !ok || len(p.Adapters) != len(p.Inputs) || !h.Input.Valid() || h.Input.Bytes > p.BaseUpper || p.ProposedUpper < h.Input.Bytes || p.ProposedUpper > 8<<20 {
		return bad()
	}
	proposal := uint64(proposalDeliveryUpper(h.Input.Bytes, answerBytes, p.ProposedUpper))
	m := uint64(view)
	a := uint64(fixtureReviewAnswerLimit)
	n := uint64(len(p.Inputs))
	descRead := n*1024 + 4096
	var evidenceCopies uint64
	for i, in := range p.Inputs {
		adapter := p.Adapters[i]
		if in < 1 || in > 8<<20 || adapter < 1 || adapter > 8<<20 || adapter > p.Limits.MaxAdapterBytes {
			return bad()
		}
		// Same frozen description upper as completionBounds. Include the possible
		// OriginalReferences validation debit even for the ordinary eight inputs.
		d := uint64(in) + uint64(adapter) + 2048
		if d > 8<<20 {
			return bad()
		}
		descRead += 6*d + 16384 + 32*8192
		evidenceCopies += 2*d + 4096
	}
	// The retained sizing witness's terms, replacing observed object sizes
	// with GroupDecision bounds. Fixed fixture cardinality and <=8MiB object
	// operands bound every multiplication; the combined sum is checked.
	corrected := proposal + 18*a + 4096
	seal := 24*proposal + n*(32768+24*1024) + 16384 + 12*a + 1024
	reopen := 8*proposal + 16384
	proposalCopy := proposal + 1
	proposalDecode := 8*proposal + 4096
	predictionDecode := 24*a + 20480
	reconcile := n*192 + n*1024 + 8192 + corrected + 1 + 8*corrected + 4096 + evidenceCopies
	project := 6*m + 4096 + 16*(m+corrected) + 16384
	fixed, ok := capacitySum(reopen, proposalCopy, proposalDecode, fixtureAnswerEncodeQuote, predictionDecode, seal, descRead, reconcile, project)
	if !ok || h.CompletionCursor < 0 || h.CompletionCursor >= len(p.Stages) {
		return bad()
	}
	floor, ok := capacitySum(p.Stages[h.CompletionCursor], fixed, 4*portableWindow)
	if !ok || floor >= h.StepByteLimit {
		return bad()
	}
	// Proposal is at most 8 MiB above, so the sixfold policy envelope,
	// conversion to int, and tenfold projection quote cannot overflow.
	allowance := int(min(6*proposal, (h.StepByteLimit-floor)/10))
	q, ok := capacitySum(fixed, ordinaryV1ProjectionQuote(allowance))
	if !ok || allowance <= 0 {
		return bad()
	}
	return allowance, q, nil
}
