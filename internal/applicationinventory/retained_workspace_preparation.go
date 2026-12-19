//go:build darwin || linux

package applicationinventory

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"time"

	census "lsp-trace/internal/censusacquisition"
	dw "lsp-trace/internal/describeworker"
	sc "lsp-trace/internal/inventorysuccessor/sourcecontinuation"
	cat "lsp-trace/internal/provisionalfeaturecatalog"
	"lsp-trace/internal/publication"
)

const RetainedWorkspacePreparationVersion = "lsp-trace.retained-workspace-preparation.v1"

type RetainedWorkspacePreparationConfig struct {
	DescriptionReview string `json:",omitempty"`
	Interpreter       string
	Policy            sc.DurableDescribePolicyV1
	Pins              dw.HostPinsV2
	Limits            dw.SuppliedResponseLimits
	// DeadlineMS is the retained stage/formatter deadline parameter, not the
	// wall-clock preparation budget. Preparation requires ctx.Deadline().
	DeadlineMS int
}
type RetainedWorkspacePreparedSlot struct {
	Stage    sc.RetainedWorkspaceStage
	Evidence publication.StoredObject
	Payload  uint64
}
type RetainedWorkspacePreparation struct {
	Status, Completeness, Absence                                                                 string
	Authority                                                                                     int
	Accepted                                                                                      bool
	Version, RunID, SourceVersion, SealDigest, GlobalPartitionDigest, PolicyStatus, SourceCeiling string
	Slots                                                                                         []RetainedWorkspacePreparedSlot
}
type RetainedWorkspaceStart struct {
	Task        DurableTask
	Preparation publication.StoredObject
}

// retainedWorkspacePreparationDeadline requires an explicit caller deadline.
// It does not allocate a time allowance or reinterpret the formatter DeadlineMS.
// now is an explicit clock seam; production supplies time.Now(). UnixNano must
// round-trip because the existing durable head stores signed nanoseconds.
func retainedWorkspacePreparationDeadline(ctx context.Context, now time.Time) (time.Time, error) {
	if ctx == nil {
		return time.Time{}, ErrDurableInventory
	}
	if err := ctx.Err(); err != nil {
		return time.Time{}, err
	}
	deadline, ok := ctx.Deadline()
	if !ok {
		return time.Time{}, fmt.Errorf("%w: retained preparation requires an explicit caller context deadline", ErrDurableInventory)
	}
	if !deadline.After(now) {
		return time.Time{}, context.DeadlineExceeded
	}
	if ns := deadline.UnixNano(); ns <= 0 || !time.Unix(0, ns).Equal(deadline) {
		return time.Time{}, fmt.Errorf("%w: retained preparation deadline must be positive and UnixNano-representable", ErrDurableInventory)
	}
	return deadline, nil
}

// StartRetainedWorkspaceCandidate creates a fresh semantic owner from strictly
// reopened retained evidence. It does NOT call StartFromDiscovery or fabricate
// its DiscoveryProducer/DiscoveryCompletion/private range receipts. The existing
// semantic head's lineage field binds the new versioned preparation manifest,
// not a live-source capability. Historical resume readers remain unchanged.
// This internal entry is intentionally unmounted from the ordinary CLI until
// the successor policy and source-owner handoff have independent qualification.
// ctx must have an explicit, future, positive UnixNano-representable deadline;
// it is used unchanged for preparation, independently of c.DeadlineMS.
func (s DurableStore) StartRetainedWorkspaceCandidate(ctx context.Context, seal census.MixedSeal, g census.RetainedWorkspaceGrouping, c RetainedWorkspacePreparationConfig) (RetainedWorkspaceStart, error) {
	return s.startRetainedWorkspaceCandidate(ctx, seal, g, c, false, false)
}

// StartRetainedWorkspaceReferenceCandidateV3 explicitly opts into reference-backed
// source/evidence V3. It is not mounted on public start or native acquisition.
func (s DurableStore) StartRetainedWorkspaceReferenceCandidateV3(ctx context.Context, seal census.MixedSeal, g census.RetainedWorkspaceGrouping, c RetainedWorkspacePreparationConfig) (RetainedWorkspaceStart, error) {
	return s.startRetainedWorkspaceCandidate(ctx, seal, g, c, true, false)
}

// StartRetainedWorkspaceReferenceCandidateV4 issues the supported reading contract
// from the first task. V3 shared backing is reused, not a V3 task or migration.
// Public grouping-policy admission remains a separate, closed boundary.
func (s DurableStore) StartRetainedWorkspaceReferenceCandidateV4(ctx context.Context, seal census.MixedSeal, g census.RetainedWorkspaceGrouping, c RetainedWorkspacePreparationConfig) (RetainedWorkspaceStart, error) {
	return s.startRetainedWorkspaceCandidate(ctx, seal, g, c, true, true)
}

func (s DurableStore) startRetainedWorkspaceCandidate(ctx context.Context, seal census.MixedSeal, g census.RetainedWorkspaceGrouping, c RetainedWorkspacePreparationConfig, references, freshV4 bool) (RetainedWorkspaceStart, error) {
	var out RetainedWorkspaceStart
	if c.DescriptionReview != "" && (c.DescriptionReview != DescriptionReviewExactCandidateV1 || !references || !freshV4) {
		return out, ErrDurableInventory
	}
	if ctx == nil || s.Root == nil || !filepath.IsAbs(s.Directory) || s.Root.Path() != s.Directory || c.Interpreter == "" || !c.Policy.ReviewMode.Valid() || c.Policy.Reviewer == "" || !c.Policy.ReviewMode.AllowsSameActor() && c.Policy.Reviewer == c.Interpreter || !c.Limits.Valid() || c.DeadlineMS <= 0 {
		return out, ErrDurableInventory
	}
	deadline, err := retainedWorkspacePreparationDeadline(ctx, time.Now())
	if err != nil {
		return out, err
	}
	if err := s.Root.ValidatePrivate(); err != nil {
		return out, err
	}
	if err := ctx.Err(); err != nil {
		return out, err
	}
	run, err := newDurableID()
	if err != nil {
		return out, err
	}
	var stages []sc.RetainedWorkspaceStage
	var operation *sc.RetainedWorkspacePreparationOperation
	var b *sc.CallerBudgetV3
	if references {
		b, err = cat.NewObservationalCallerBudgetV3(deadline, 0)
		if err == nil {
			stages, operation, err = sc.StageRetainedWorkspaceReferenceOperationV3(ctx, s.Root, run, seal, g, c.DeadlineMS, b)
		}
	} else {
		stages, operation, err = sc.StageRetainedWorkspaceOperation(ctx, s.Root, run, seal, g, c.DeadlineMS)
	}
	if err != nil {
		return out, err
	}
	if len(stages) == 0 {
		return out, ErrDurableInventory
	}
	if b == nil {
		b, err = cat.NewObservationalCallerBudgetV3(deadline, 0)
		if err != nil {
			return out, err
		}
	}
	v := durableInventoryState{Schema: "lsp-trace.inventory-state.v1", RunID: run, Interpreter: c.Interpreter, Reviewer: c.Policy.Reviewer, Policy: c.Policy, Report: initialInventoryReport(), RecordsVersion: RecordsVersionV1}
	v.DescriptionReview = c.DescriptionReview
	v.Report.ReviewMode = c.Policy.ReviewMode
	v.Report.UntouchedGaps = append(v.Report.UntouchedGaps, "RETAINED_WORKSPACE_CANDIDATE_UNQUALIFIED;ANALYZED_VERSION_UNVERIFIED;NO_PROVIDER_AUTHENTICATION;NO_SOURCE_OWNER_RESTART;ABSENCE_PROHIBITED")
	prep := RetainedWorkspacePreparation{Status: "PROVISIONAL", Completeness: "UNKNOWN", Absence: "PROHIBITED", Version: RetainedWorkspacePreparationVersion, RunID: run, SourceVersion: sc.RetainedWorkspaceStageVersionV2, SealDigest: seal.Digest(), GlobalPartitionDigest: g.Digest(), PolicyStatus: "CANDIDATE_UNQUALIFIED", SourceCeiling: "ANALYZED_VERSION_UNVERIFIED"}
	if references {
		prep.SourceVersion = sc.RetainedWorkspaceStageVersionV3
	}
	payloads := make([]uint64, len(stages))
	adapters := make([]int, len(stages))
	for i, stage := range stages {
		if err := ctx.Err(); err != nil {
			return out, err
		}
		slot := RetainedWorkspacePreparedSlot{Stage: stage}
		disposition := Disposition{LeadID: stage.Lead, Status: "UNAVAILABLE", Reason: stage.Status}
		if stage.Status == "READY" {
			if freshV4 {
				slot.Evidence, slot.Payload, err = operation.PrepareReferenceV4(ctx, s.Root, stage.Source, run, stage.Lead, c.Interpreter, c.Pins, c.Limits, b)
			} else {
				slot.Evidence, slot.Payload, err = operation.Prepare(ctx, s.Root, stage.Source, run, stage.Lead, c.Interpreter, c.Pins, c.Limits, b)
			}
			if err != nil {
				return out, err
			}
			payloads[i], adapters[i] = slot.Payload, c.Limits.MaxAdapterBytes
			disposition = Disposition{stage.Lead, "PREPARED", "DESCRIBE_PENDING"}
			recordInventoryStage(&v.Report, "native_preparation", true)
		}
		prep.Slots = append(prep.Slots, slot)
		v.Prepared = append(v.Prepared, slot.Evidence)
		v.Report.Census = append(v.Report.Census, Lead{ID: stage.Lead})
		v.Report.Dispositions = append(v.Report.Dispositions, disposition)
	}
	nextPrepared(&v)
	if v.Cursor == len(v.Prepared) {
		return out, ErrDurableInventory
	}
	raw, err := json.Marshal(prep)
	if err != nil {
		return out, err
	}
	out.Preparation, err = publication.StoreObject(s.Root, "retained-workspace-preparation-", raw)
	if err != nil {
		return out, err
	}
	now := time.Now()
	h := durableInventoryHead{Schema: discoveryInventoryHeadVersion, DiscoveryCompletion: cat.NativeDigestV3(raw), RunID: run, RecordsVersion: RecordsVersionV1, Phase: "Describe", Window: int64(30 * time.Second), Issued: now.UnixNano(), RunDeadline: deadline.UnixNano(), StepByteLimit: durableRunLimit}
	h.DescriptionReview = c.DescriptionReview
	if freshV4 {
		h.RetainedDescribeRevision = initialRetainedDescribeV4()
	}
	h.State, err = s.saveState(ctx, v, b)
	if err != nil {
		return out, err
	}
	if err = s.issueNext(&h, v); err != nil {
		return out, err
	}
	if err = s.buildDelivery(ctx, &h, b); err != nil {
		return out, err
	}
	h.Completion, err = firstDescribePlan(v.Prepared, v.Cursor, h.Input, h.State.Bytes, c.Limits)
	if err != nil {
		return out, err
	}
	h.Completion.Payloads, h.Completion.Adapters = payloads, adapters
	h.Used, _ = b.Usage()
	if h.Used > ^uint64(0)/32 {
		return out, ErrDurableInventory
	}
	h.Work = 32 * h.Used
	h.Completion.PreparationUsed = h.Used
	h.Completion.DurableWait = true
	h.AcceptanceDeadline = h.Deadline
	h.Deadline, h.RunDeadline = 0, 0
	h.Acceptance = "inventory-accepted-" + run + "-" + h.TaskID
	if _, err = s.change(ctx, nil, h); err != nil {
		return out, err
	}
	if err = publication.PublishTimedCompletion(ctx, s.Root, h.Acceptance, inventoryAcceptance(h), time.Unix(0, h.AcceptanceDeadline)); err != nil {
		return out, err
	}
	out.Task, err = s.Task(ctx, run, h.TaskID)
	return out, err
}
