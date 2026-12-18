package sourcecontinuation

import (
	"bytes"
	"context"
	"errors"

	census "lsp-trace/internal/censusacquisition"
	"lsp-trace/internal/describerequest"
	dw "lsp-trace/internal/describeworker"
	"lsp-trace/internal/publication"
)

// RetainedWorkspacePreparationOperation pins canonical records derived from one
// strictly validated immutable seal/global grouping. Its backing is closed and
// immutable after construction; no external value can assert validation. It is
// data-only, not a native capability, and cannot be recovered by deserialization.
// The root is borrowed for this operation and must remain open.
//
// Shared seal/grouping bytes are verified at construction, not on each Prepare.
// Later shared-object changes do not change this snapshot or attest those changed
// disk bytes. Each stage is still freshly read with publication custody and digest
// checks and must exactly match its pinned record. Independent readers must use
// PrepareRetainedWorkspaceInput, which revalidates the external shared objects.
// There is no process-global cache and no cross-operation validation state.
type RetainedWorkspacePreparationOperation struct {
	root    *publication.Root
	run     string
	records map[string]string
}

// StageRetainedWorkspaceOperation uses the standalone strict staging path once.
// That path replays the seal and verifies the complete global grouping before
// publication. Only successfully published, digest-checked canonical records can
// enter the operation. Returned stage descriptors do not alias private backing.
func StageRetainedWorkspaceOperation(ctx context.Context, root *publication.Root, run string, seal census.MixedSeal, g census.RetainedWorkspaceGrouping, deadlineMS int) ([]RetainedWorkspaceStage, *RetainedWorkspacePreparationOperation, error) {
	return stageRetainedWorkspaceOperation(ctx, root, run, seal, g, deadlineMS, nil)
}

// StageRetainedWorkspaceReferenceOperationV3 is an explicit internal opt-in.
// Its shared source contexts are built and published once under the owner budget.
func StageRetainedWorkspaceReferenceOperationV3(ctx context.Context, root *publication.Root, run string, seal census.MixedSeal, g census.RetainedWorkspaceGrouping, deadlineMS int, b *CallerBudgetV3) ([]RetainedWorkspaceStage, *RetainedWorkspacePreparationOperation, error) {
	if b == nil {
		return nil, nil, ErrSelectedConsumerV3
	}
	return stageRetainedWorkspaceOperation(ctx, root, run, seal, g, deadlineMS, b)
}

func stageRetainedWorkspaceOperation(ctx context.Context, root *publication.Root, run string, seal census.MixedSeal, g census.RetainedWorkspaceGrouping, deadlineMS int, b *CallerBudgetV3) ([]RetainedWorkspaceStage, *RetainedWorkspacePreparationOperation, error) {
	if ctx == nil {
		return nil, nil, ErrSelectedConsumerV3
	}
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	var stages []RetainedWorkspaceStage
	var err error
	if b == nil {
		stages, err = StageRetainedWorkspaceInputs(ctx, root, run, seal, g, deadlineMS)
	} else {
		stages, err = stageRetainedWorkspaceReferenceV3(ctx, root, run, seal, g, deadlineMS, b)
	}
	if err != nil {
		return nil, nil, err
	}
	op := &RetainedWorkspacePreparationOperation{root: root, run: run, records: make(map[string]string, len(stages))}
	for _, stage := range stages {
		if err := ctx.Err(); err != nil {
			return nil, nil, err
		}
		// StoreObject produced this exact content-addressed reference from the
		// verified inputs. Reading through it cannot admit a resealed replacement.
		raw, err := publication.ReadObject(root, retainedStagePrefix, stage.Source)
		if err != nil {
			return nil, nil, err
		}
		if _, exists := op.records[stage.Lead]; exists {
			return nil, nil, errors.New("duplicate retained operation lead")
		}
		op.records[stage.Lead] = string(raw)
	}
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	return stages, op, nil
}

// Prepare verifies a fresh stage against this operation's immutable expected
// record, including run/lead/root/source/packet/shared-reference/digest bindings.
// It does not reparse or replay the external shared seal or grouping per root.
func (o *RetainedWorkspacePreparationOperation) Prepare(ctx context.Context, root *publication.Root, ref publication.StoredObject, run, lead, actor string, pins dw.HostPinsV2, limits dw.SuppliedResponseLimits, b *CallerBudgetV3) (publication.StoredObject, uint64, error) {
	return o.prepare(ctx, root, ref, run, lead, actor, pins, limits, b, false)
}

// PrepareReferenceV4 retains V4 evidence directly from this operation's pinned
// V3 source stage. It does not create V3 evidence or perform reconciliation.
func (o *RetainedWorkspacePreparationOperation) PrepareReferenceV4(ctx context.Context, root *publication.Root, ref publication.StoredObject, run, lead, actor string, pins dw.HostPinsV2, limits dw.SuppliedResponseLimits, b *CallerBudgetV3) (publication.StoredObject, uint64, error) {
	return o.prepare(ctx, root, ref, run, lead, actor, pins, limits, b, true)
}

func (o *RetainedWorkspacePreparationOperation) prepare(ctx context.Context, root *publication.Root, ref publication.StoredObject, run, lead, actor string, pins dw.HostPinsV2, limits dw.SuppliedResponseLimits, b *CallerBudgetV3, freshV4 bool) (publication.StoredObject, uint64, error) {
	bad := func(err error) (publication.StoredObject, uint64, error) { return publication.StoredObject{}, 0, err }
	if ctx == nil || root == nil || b == nil || !ref.Valid() || !durableID(run) || !smallSelectedV3(lead) || !smallSelectedV3(actor) || !limits.Valid() {
		return bad(ErrSelectedConsumerV3)
	}
	if err := ctx.Err(); err != nil {
		return bad(err)
	}
	if o == nil || o.root != root || o.run != run {
		return bad(errors.New("retained operation root/run mismatch"))
	}
	expected, ok := o.records[lead]
	if !ok {
		return bad(errors.New("retained operation lead absent"))
	}
	raw, err := publication.ReadObject(root, retainedStagePrefix, ref)
	if err != nil {
		return bad(err)
	}
	if !bytes.Equal(raw, []byte(expected)) {
		return bad(errors.New("retained operation record binding mismatch"))
	}
	var v retainedWorkspaceStageDocument
	if err := durableStrict(raw, &v); err != nil {
		return bad(err)
	}
	if v.Version == RetainedWorkspaceStageVersionV3 {
		schema := RetainedWorkspaceEvidenceVersionV3
		if freshV4 {
			schema = RetainedWorkspaceEvidenceVersionV4
		}
		return prepareRetainedReferenceStage(ctx, root, v, run, lead, actor, pins, limits, b, false, schema)
	}
	if freshV4 {
		return bad(ErrSelectedConsumerV3)
	}
	if v.Unit.Body == "" {
		return bad(errors.New("retained root source context unavailable"))
	}
	if err := ctx.Err(); err != nil {
		return bad(err)
	}
	q, err := describerequest.FormatMixedFolderRequest(v.Unit, v.Packet, v.DeadlineMS, 1<<20)
	if err != nil {
		return bad(err)
	}
	return retainMixedSelection(ctx, root, run, lead, MixedFolderSelection{unit: v.Unit, request: q, trace: v.Packet}, actor, pins, limits, b)
}
