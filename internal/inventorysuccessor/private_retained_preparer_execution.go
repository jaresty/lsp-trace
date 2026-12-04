//go:build darwin || linux

package inventorysuccessor

import (
	"context"
	"errors"
	cc "lsp-trace/internal/censuscontinuation"
	"lsp-trace/internal/publication"
	"lsp-trace/internal/sourceprojection"
	tp "lsp-trace/internal/targetpacket"
	"lsp-trace/sessionruntime"
)

type retainedPreparedEvaluation struct {
	value PreparedSelectedV2
	view  sessionruntime.PrivateGroupingSourceEvidence
}

func runRetainedPreparer(ctx context.Context, root *publication.Root, p *retainedPreparationInput, g RetainedPreparerClaim, decision string, family string, consume func(context.Context, PrivateSelectedSourceOperationV2, string) error) (retainedPreparedEvaluation, func() error, error) {
	var empty retainedPreparedEvaluation
	pin := hashLabelV2("ordinary-retained-historical-preparation.v1")
	input := cc.ContractInput{ContinuationID: pin, ProfileID: pin, WorkerPinID: pin, CaptureLimits: cc.ProductionCaptureLimits(), PacketSourcePolicy: sourceprojection.Policy{PolicyID: "ordinary-retained-evaluation-v1"}, PacketMaxResponseBytes: 1 << 20, DescribeDeadlineMS: 1000, RetryPolicy: cc.RetryPolicy{MaxAttemptsPerRequest: 1}}
	contract, e := cc.NewContinuationContract(input)
	if e != nil {
		return empty, nil, e
	}
	cfg := PrivateSelectedConfigurationV2{RunID: g.RunID, Lineage: "ordinary-retained", SeedNamespace: "inventory-selected-v1", Seed: 7, Attempts: [3]string{hashLabelV2(g.NativeParent + "/M"), hashLabelV2(g.NativeParent + "/P"), hashLabelV2(g.NativeParent + "/S")}, ExpectedSourceAuthorization: g.Denominator, ContractInput: input, Contract: contract, SourceLimits: tp.PrivateSourceLimits{MaxDocumentBytes: 1 << 20, MaxTotalBytes: 8 << 20, MaxObjects: 1000, MaxWork: 10000}}
	namespace := "inventory-preparer-" + g.RunID
	if g.Mixed && g.Batch == 1 {
		namespace += "-1"
	}
	child, e := root.OpenPrivateChild(namespace, true)
	if e != nil {
		return empty, nil, e
	}
	fail := func(e error) (retainedPreparedEvaluation, func() error, error) {
		return empty, nil, errors.Join(e, child.Close())
	}
	owner, q, e := openLocalFolderSelectedV1(ctx, child, PrivateDiscoveryOperationV2{p.native.state.acquisition}, p.methodIndex, p.native, cfg, &inventorySelectedFundingV1{decision, countersFromV2(NewInventorySelectedProfileV1().Child)})
	if e != nil {
		return fail(e)
	}
	q.retained.transfer = p.method
	plan, e := NewPrivateSelectedPreparationPlanV2(owner, q, cfg)
	if e != nil {
		return fail(e)
	}
	m, e := owner.ReserveSelectedMixedInputV2(ctx, cfg.Attempts[0], q, plan)
	if e != nil {
		return fail(e)
	}
	captured, e := ExecuteSelectedMixedInputV2(ctx, m, q, plan)
	if e != nil {
		return fail(e)
	}
	op, e := owner.ReserveSelectedPreparationV2(ctx, captured)
	if e != nil {
		return fail(e)
	}
	value, e := ExecuteSelectedPreparationV2(ctx, op)
	if e != nil {
		return fail(e)
	}
	h, e := owner.k.reopen(ctx, owner.job, owner.limits)
	if e != nil || h.Identity != value.state.head || h.Disposition != "OBSERVED" || h.Windows != 2 || !h.Charged.within(countersFromV2(NewInventorySelectedProfileV1().Child)) {
		return fail(ErrPrivateSelectedV2)
	}
	if consume == nil {
		return fail(ErrPrivateSelectedV2)
	}
	source, e := owner.ReserveSelectedSourceV2(ctx, value)
	if e != nil {
		return fail(e)
	}
	if e = consume(ctx, source, family); e != nil {
		return fail(e)
	}
	a, ok := source.CompletedAccountingV1()
	h, e = owner.k.reopen(ctx, owner.job, owner.limits)
	if !ok || e != nil || h.Identity != a.Head || h.Disposition != "OBSERVED" || h.Windows != 3 || h.Charged.vector() != a.Charged || !h.Charged.within(countersFromV2(NewInventorySelectedProfileV1().Child)) {
		return fail(ErrPrivateSelectedV2)
	}
	return retainedPreparedEvaluation{value, captured.state.input.sourceEvidence}, child.Close, nil
}
