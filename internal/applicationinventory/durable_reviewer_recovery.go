//go:build darwin || linux

package applicationinventory

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"time"

	cat "lsp-trace/internal/provisionalfeaturecatalog"
	"lsp-trace/internal/publication"
)

// v4 binds reference-backed plans and exact-prefix initialization admission.
// v1/v2/v3 transactions are incompatible and are never migrated.
const ReviewerRecoveryVersion = "lsp-trace.reviewer-publication-recovery.v4"
const ReviewerRecoveryQuiescence = "OPERATOR_ATTESTS_LEGACY_EXECUTOR_TERMINATED_AND_EXCLUSIVE_STORE_OPERATION"
const recoveryRecordLimit = 8 << 20 // matches DecodeNativeV3, not just the file reader
const recoveryIntentLimit = 512 << 10
const recoveryHeadLimit = 128 << 10
const recoveryControlLimit = 4 << 10
const recoveryPlanLimit = 2 * recoveryHeadLimit // bounded references/head, never aggregate artifacts

// Errors deliberately contain neither request bytes nor store/source paths.
var (
	ErrReviewerRecoveryBinding     = errors.New("reviewer recovery: stale or invalid binding")
	ErrReviewerRecoveryUnsupported = errors.New("reviewer recovery: unsupported profile")
	ErrReviewerRecoveryOutput      = errors.New("reviewer recovery: unknown or incomplete output; observe status, do not replay submit")
	ErrReviewerRecoveryBudget      = errors.New("reviewer recovery: structural payload or control bound exceeded")
	ErrReviewerRecoveryUnconfirmed = errors.New("reviewer recovery: operation unconfirmed; observe status, do not replay submit")
	ErrReviewerRecoveryAccounting  = errors.New("reviewer recovery: accounting unavailable or inconsistent")
)

// ReviewerRecoveryStatus is bounded control observation, not payload integrity,
// actor authentication, or permission to replay Submit.
// Eligible means the claimed head's supported profile permits binding inspection;
// the explicit repair still validates all dependencies and caller-saved bytes.
type ReviewerRecoveryStatus struct {
	Version, SpentTaskID, Intent, Receipt string
	Eligible                              bool
}

type ReviewerRecoveryBinding struct {
	Version, RunID, SpentTaskID, HeadSHA256 string
	Sequence, HeadBytes                     int
	State, Input                            publication.StoredObject
	ProposalTaskID                          string
	ProposalSequence                        int
	ProposalCatalog, ProposalView           publication.StoredObject
}

// Answer contains exact caller-supplied bytes (base64 in JSON). These bytes were
// NOT necessarily retained by the failed Submit. Reapplication must reproduce
// the supplied, already-existing Corrected object; recovery never replaces it.
type ReviewerRecoveryRequest struct {
	Binding                        ReviewerRecoveryBinding
	RecoveryID, Reason, Quiescence string
	Answer                         []byte
	AnswerSHA256                   string
	Corrected                      publication.StoredObject
}

type reviewerRecoveryHead struct {
	Version, RecoveryID, IntentSHA256, SpentTaskID string
}

type reviewerRecoveryIntent struct {
	Version       string
	Request       ReviewerRecoveryRequest
	ClaimedHead   []byte
	StateSnapshot publication.StoredObject
	FirstFailure  string
}

type reviewerRecoveryPlanAck struct {
	Version, IntentSHA256, SuccessorTaskID, HeadSHA256 string
	Plan                                               publication.StoredObject
}

func recoverySuccessorID(intentSHA string) string {
	return strings.TrimPrefix(cat.NativeDigestV3([]byte("reviewer-recovery-published-v1:"+intentSHA)), "sha256:")
}

func recoveryReference(raw []byte) publication.StoredObject {
	return publication.StoredObject{ID: strings.TrimPrefix(cat.NativeDigestV3(raw), "sha256:"), Bytes: len(raw)}
}

type reviewerRecoveryPlan struct {
	Version, IntentSHA256 string
	Head                  durableInventoryHead
	ArtifactRefs          []reviewerRecoveryArtifact
	Artifacts             []ArtifactV3 `json:"-"`
	Manifest              []byte       `json:"-"`
	Report                Report       `json:"-"`
}
type reviewerRecoveryArtifact struct {
	Name   string
	Object publication.StoredObject
}

// Observations are append-only diagnostics, never substitutes for revalidation
// or for the distinct recovery completion receipt.
type reviewerRecoveryObservation struct {
	Version, IntentSHA256, PlanSHA256, Stage, Qualification string
	Operation                                               int
	ObservedAt                                              int64
}

type reviewerRecoveryDebit struct {
	Version, IntentSHA256, PreviousSHA256, Operation string
	Ordinal                                          int
	ObservedOperations                               int
	ObservedBytes                                    uint64
}

func recoveryName(run, kind string) string {
	return "inventory-review-recovery-" + run + "-" + kind + ".json"
}
func recoveryDigest(v any) string { raw, _ := json.Marshal(v); return cat.NativeDigestV3(raw) }
func recoveryProfile(h durableInventoryHead) bool {
	p := h.Completion
	return h.PreparedPartitionOwner == "" && h.Creation == nil && h.State.Bytes > 0 && h.State.Bytes <= recoveryRecordLimit && h.Input.Bytes > 0 && h.Input.Bytes <= 8<<20 && h.Schema == discoveryInventoryHeadVersion && h.Phase == "Reviewer" && h.Status == "CLAIMED" && h.Role == "reviewer" && h.exactDescriptionReview() && h.incremental() && p.PortableDiscovery && !p.CommitmentReview && p.StreamUpper == 0 && p.OrdinaryV1Upper == 0 && p.OrdinaryV1Review == nil && h.ReviewerRecovery == nil && h.ReviewGate == nil && h.FolderPrep == nil && h.MixedDescribe == nil && h.OrdinaryReader == nil && h.Acquisition == nil && h.Native == nil && h.Selected == nil && h.Checkpoint == nil && h.Closure == nil && h.RetainedInput == nil && h.Linux == nil && h.NativePrep == nil && h.PreparedPeer == nil && h.Candidate == nil
}

// Status eligibility checks only the supported control profile and historical
// acceptance. It is not a binding/dependency probe and grants no repair authority.
func (s DurableStore) recoveryInspectionEligible(ctx context.Context, h durableInventoryHead) bool {
	if !recoveryProfile(h) || ctx == nil || ctx.Err() != nil {
		return false
	}
	info, e := os.Lstat(filepath.Join(s.Directory, inventoryHeadName(h.RunID)))
	return e == nil && info.Mode().IsRegular() && info.Size() > 0 && info.Size() <= recoveryHeadLimit && s.accepted(h) == nil && ctx.Err() == nil
}

func recoveryBudget(ctx context.Context) (*cat.CallerBudgetV3, error) {
	if ctx == nil {
		return nil, ErrReviewerRecoveryBinding
	}
	if e := ctx.Err(); e != nil {
		return nil, e
	}
	deadline, _ := ctx.Deadline()
	return cat.NewObservationalCallerBudgetV3(deadline, 0)
}

// Preserve causal observation failures through historical validators that
// collapse Reserve errors. Observation failure is not an identity mismatch.
func recoveryFailure(ctx context.Context, b *cat.CallerBudgetV3, err error) error {
	if ctx != nil && ctx.Err() != nil {
		return ctx.Err()
	}
	if ctx != nil {
		if deadline, ok := ctx.Deadline(); ok && !time.Now().Before(deadline) {
			return context.DeadlineExceeded
		}
	}
	if b != nil && b.ObservationFailure() != nil {
		return b.ObservationFailure()
	}
	return err
}

// Uncharged reads are control-plane only, with fixed small bounds.
func (s DurableStore) recoveryControl(ctx context.Context, name string, limit int64) ([]byte, error) {
	if ctx == nil {
		return nil, ErrReviewerRecoveryBinding
	}
	if e := ctx.Err(); e != nil {
		return nil, e
	}
	if limit <= 0 || limit > recoveryIntentLimit || s.Root == nil {
		return nil, ErrReviewerRecoveryBinding
	}
	if e := s.Root.ValidatePrivate(); e != nil {
		return nil, e
	}
	recoveryObserve(ctx, "control:"+name)
	return publication.ReadVerifiedBoundFileCheckedContext(ctx, s.Root, name, limit)
}

// taskResultHead selects a bounded recovery control reader BEFORE any generic
// head payload read. Fixed-name metadata probes cannot read a plan or catalogue.
// An orphaned/malformed control signal is never permission for ordinary fallback.
func (s DurableStore) taskResultHead(ctx context.Context, run string) (durableInventoryHead, []byte, error) {
	var zero durableInventoryHead
	if ctx == nil || s.Root == nil || !validDurableID(run) {
		return zero, nil, ErrDurableInventory
	}
	if e := ctx.Err(); e != nil {
		return zero, nil, e
	}
	if e := s.Root.ValidatePrivate(); e != nil {
		return zero, nil, e
	}
	signal := false
	for _, kind := range []string{"intent", "admitted", "ledger-tip", "plan"} {
		if e := ctx.Err(); e != nil {
			return zero, nil, e
		}
		_, e := os.Lstat(filepath.Join(s.Root.Path(), recoveryName(run, kind)))
		if e == nil {
			signal = true
		} else if !errors.Is(e, os.ErrNotExist) {
			return zero, nil, ErrReviewerRecoveryBinding
		}
	}
	if signal {
		if s.Directory != s.Root.Path() {
			return zero, nil, ErrReviewerRecoveryBinding
		}
		i, e := s.recoveryIntent(ctx, run)
		if e != nil {
			if ctx.Err() != nil {
				return zero, nil, ctx.Err()
			}
			return zero, nil, ErrReviewerRecoveryBinding
		}
		h, raw, e := s.recoveryHead(ctx, run)
		if e != nil {
			return zero, nil, e
		}
		if h.ReviewerRecovery == nil {
			if !bytes.Equal(raw, i.ClaimedHead) {
				return zero, nil, ErrReviewerRecoveryBinding
			}
		} else if *h.ReviewerRecovery != (reviewerRecoveryHead{ReviewerRecoveryVersion, i.Request.RecoveryID, recoveryDigest(i), i.Request.Binding.SpentTaskID}) || h.TaskID != recoverySuccessorID(recoveryDigest(i)) {
			return zero, nil, ErrReviewerRecoveryBinding
		}
		return h, raw, nil
	}
	// No recovery control remains: retain ordinary/legacy dispatch and its
	// decoder-derived 8 MiB ceiling. A recovery head alone is not sufficient
	// completion evidence and cannot re-enter through this ordinary route.
	h, raw, e := s.headContext(ctx, run)
	if e != nil {
		return zero, nil, e
	}
	if h.ReviewerRecovery != nil {
		return zero, nil, ErrReviewerRecoveryBinding
	}
	return h, raw, nil
}

func (s DurableStore) recoveryHead(ctx context.Context, run string) (durableInventoryHead, []byte, error) {
	var h durableInventoryHead
	if !validDurableID(run) {
		return h, nil, ErrReviewerRecoveryBinding
	}
	raw, e := s.readInventoryHeadBytesBounded(ctx, run, recoveryHeadLimit)
	if ctx != nil && ctx.Err() != nil {
		return h, nil, ctx.Err()
	}
	if e != nil || decodeInventoryHead(raw, &h) != nil {
		return h, nil, ErrReviewerRecoveryBinding
	}
	// Linked prepared children require a separate owner-store activation read.
	// No unbounded cross-store lookup is admitted by this bounded recovery owner.
	if h.PreparedPartitionOwner != "" {
		return h, nil, ErrReviewerRecoveryUnsupported
	}
	// Preserve the ordinary final-head metadata guards without calling its
	// acquisition/partition dispatch or reading another store during preflight.
	if h.Schema != discoveryInventoryHeadVersion || h.RunID != run || !validDurableID(h.TaskID) || h.Sequence < 1 || !h.sequenceInBounds() || !h.State.Valid() || !h.Input.Valid() || !h.validLimits() || !h.packetAdmission(0) || !h.semanticTimingValid() || !validInventoryDeadlines(h) || h.Creation != nil || h.InputPrefix != "inventory-catalog-" || h.Status != "READY" && h.Status != "CLAIMED" || h.Phase != "Reviewer" && h.Phase != "Published" || h.Phase == "Published" && (!h.Manifest.Valid() || h.Manifest.Bytes > 65536) || !h.completionValid() || h.Enumeration != nil && !enumerationHeadValid(h) {
		return h, nil, ErrReviewerRecoveryBinding
	}
	return h, raw, nil
}
func (s DurableStore) recoveryIntent(ctx context.Context, run string) (reviewerRecoveryIntent, error) {
	var i reviewerRecoveryIntent
	raw, e := s.recoveryControl(ctx, recoveryName(run, "intent"), recoveryIntentLimit)
	if e != nil {
		return i, e
	}
	var h durableInventoryHead
	if strictInventory(raw, &i) != nil || i.Version != ReviewerRecoveryVersion || !validRecoveryRequest(i.Request) || i.Request.Binding.RunID != run || i.FirstFailure != "UNKNOWN" || len(i.ClaimedHead) > recoveryHeadLimit || decodeInventoryHead(i.ClaimedHead, &h) != nil || !recoveryProfile(h) || i.StateSnapshot != h.State || cat.NativeDigestV3(i.ClaimedHead) != i.Request.Binding.HeadSHA256 || len(i.ClaimedHead) != i.Request.Binding.HeadBytes || h.RunID != run || h.TaskID != i.Request.Binding.SpentTaskID || h.Sequence != i.Request.Binding.Sequence || h.State != i.Request.Binding.State || h.Input != i.Request.Binding.Input {
		return i, ErrReviewerRecoveryBinding
	}
	return i, nil
}
func (s DurableStore) recoveryAck(ctx context.Context, i reviewerRecoveryIntent) (reviewerRecoveryPlanAck, error) {
	var a reviewerRecoveryPlanAck
	if e := s.recoveryAdmitted(ctx, i); e != nil {
		return a, recoveryFailure(ctx, nil, ErrReviewerRecoveryAccounting)
	}
	raw, e := s.recoveryControl(ctx, recoveryName(i.Request.Binding.RunID, "ledger-tip"), recoveryControlLimit)
	if e != nil {
		return a, recoveryFailure(ctx, nil, ErrReviewerRecoveryAccounting)
	}
	var tip reviewerRecoveryTip
	if strictInventory(raw, &tip) != nil || tip.Ordinal < 1 {
		return a, ErrReviewerRecoveryAccounting
	}
	if tip.Plan == nil {
		return a, os.ErrNotExist
	}
	a = *tip.Plan
	if a.Version == "" || a.Version != ReviewerRecoveryVersion || a.IntentSHA256 != recoveryDigest(i) || a.SuccessorTaskID != recoverySuccessorID(a.IntentSHA256) || !a.Plan.Valid() || a.Plan.Bytes > recoveryPlanLimit || !strings.HasPrefix(a.HeadSHA256, "sha256:") || len(a.HeadSHA256) != 71 {
		return a, ErrReviewerRecoveryBinding
	}
	return a, nil
}
func (s DurableStore) acknowledgeRecoveryPlan(ctx context.Context, i reviewerRecoveryIntent, a reviewerRecoveryPlanAck) error {
	if _, e := s.recoveryLedger(ctx, i, "", false); e != nil {
		return e
	}
	name := recoveryName(i.Request.Binding.RunID, "ledger-tip")
	raw, e := s.recoveryControl(ctx, name, recoveryControlLimit)
	if e != nil {
		return e
	}
	var tip reviewerRecoveryTip
	if strictInventory(raw, &tip) != nil {
		return ErrReviewerRecoveryBinding
	}
	if tip.Plan != nil {
		if *tip.Plan != a {
			return ErrReviewerRecoveryBinding
		}
		return nil
	}
	tip.Plan = &a
	updated, _ := json.Marshal(tip)
	r, e := publication.CompareAndReplaceBoundFile(ctx, s.Root, name, publication.BoundFilePredecessor{Selector: name, Digest: cat.NativeDigestV3(raw), ByteLength: uint64(len(raw))}, updated, func(got []byte) error {
		if !bytes.Equal(got, updated) {
			return ErrReviewerRecoveryBinding
		}
		return ctx.Err()
	})
	if e != nil || r == nil || !r.Committed || r.Outcome != publication.CASOutcomeCommitted || r.VerificationStatus != "VERIFIED" || r.DirectorySyncStatus != publication.DirectorySyncComplete || r.CloseStatus != publication.CloseComplete {
		return recoveryFailure(ctx, nil, ErrReviewerRecoveryAccounting)
	}
	return nil
}

// Payload size is admitted before opening/reading/parsing. An acknowledged
// reference constrains BOTH the length and digest, not just the read ceiling.
func (s DurableStore) recoveryPayload(ctx context.Context, name string, ref *publication.StoredObject, b *cat.CallerBudgetV3) ([]byte, error) {
	if ctx == nil || b == nil {
		return nil, ErrReviewerRecoveryBinding
	}
	if e := ctx.Err(); e != nil {
		return nil, e
	}
	info, e := os.Lstat(filepath.Join(s.Directory, name))
	if e != nil {
		return nil, e
	}
	if !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > recoveryRecordLimit {
		return nil, ErrReviewerRecoveryBinding
	}
	if ref != nil && (!ref.Valid() || ref.Bytes > recoveryRecordLimit || int64(ref.Bytes) != info.Size()) {
		return nil, ErrReviewerRecoveryBinding
	}
	if e := b.Reserve(ctx, uint64(info.Size())*8+1024); e != nil {
		return nil, recoveryFailure(ctx, b, e)
	}
	recoveryObserve(ctx, "payload:"+name)
	raw, e := publication.ReadVerifiedBoundFileCheckedContext(ctx, s.Root, name, info.Size())
	if e != nil {
		return nil, e
	}
	if int64(len(raw)) != info.Size() || ref != nil && recoveryReference(raw) != *ref {
		return nil, ErrReviewerRecoveryBinding
	}
	return raw, nil
}
func (s DurableStore) recoveryObject(ctx context.Context, prefix string, ref publication.StoredObject, b *cat.CallerBudgetV3) ([]byte, error) {
	if !ref.Valid() || ref.Bytes > recoveryRecordLimit {
		return nil, ErrReviewerRecoveryBinding
	}
	return s.recoveryPayload(ctx, prefix+ref.ID+".json", &ref, b)
}
func (s DurableStore) recoveryCreate(ctx context.Context, name string, v any) error {
	raw, err := json.Marshal(v)
	limit := recoveryControlLimit
	if strings.HasSuffix(name, "-intent.json") {
		limit = recoveryIntentLimit
	} else if strings.HasSuffix(name, "-plan.json") {
		limit = recoveryPlanLimit
	}
	if err != nil || len(raw) > limit {
		return ErrReviewerRecoveryBudget
	}
	receipt, err := publication.CompareAndReplaceBoundFile(ctx, s.Root, name, publication.BoundFilePredecessor{Absent: true}, raw, func(got []byte) error {
		if !bytes.Equal(raw, got) {
			return ErrReviewerRecoveryBinding
		}
		return ctx.Err()
	})
	if err != nil || receipt == nil || !receipt.Committed || receipt.Outcome != publication.CASOutcomeCommitted || receipt.VerificationStatus != "VERIFIED" || receipt.DirectorySyncStatus != publication.DirectorySyncComplete || receipt.CloseStatus != publication.CloseComplete {
		return ErrReviewerRecoveryBinding
	}
	return nil
}

func recoveryHeadMatches(binding ReviewerRecoveryBinding, h durableInventoryHead, raw []byte) bool {
	return binding.RunID == h.RunID && binding.SpentTaskID == h.TaskID && binding.Sequence == h.Sequence && binding.State == h.State && binding.Input == h.Input && binding.HeadBytes == len(raw) && binding.HeadSHA256 == cat.NativeDigestV3(raw)
}

func recoveryBinding(h durableInventoryHead, raw []byte, v durableInventoryState) (ReviewerRecoveryBinding, error) {
	if v.ProposalView == nil || h.Input != v.Proposed {
		return ReviewerRecoveryBinding{}, ErrReviewerRecoveryBinding
	}
	p := v.ProposalView
	return ReviewerRecoveryBinding{ReviewerRecoveryVersion, h.RunID, h.TaskID, cat.NativeDigestV3(raw), h.Sequence, len(raw), h.State, h.Input, p.Step.TaskID, p.Step.Sequence, p.Catalog, p.View}, nil
}

// ReviewerPublicationRecoveryTask observes only a supported recovery control
// head. Unlike generic Task it cannot dispatch an unrelated preparation or
// linked-owner profile while a recovery CLI is establishing diagnostic context.
func (s DurableStore) ReviewerPublicationRecoveryTask(ctx context.Context, run string) (DurableTask, error) {
	if s.Root == nil || s.Directory != s.Root.Path() {
		return DurableTask{}, ErrReviewerRecoveryBinding
	}
	h, _, e := s.recoveryHead(ctx, run)
	if e != nil {
		return DurableTask{}, e
	}
	if !recoveryProfile(h) && h.ReviewerRecovery == nil {
		return DurableTask{}, ErrReviewerRecoveryUnsupported
	}
	return s.taskFromHead(ctx, h, "")
}

// ReviewerPublicationRecoveryBinding is a read-only observation. It does not
// create an intent, grant a budget, authenticate quiescence, or permit Submit.
func (s DurableStore) ReviewerPublicationRecoveryBinding(ctx context.Context, run string) (ReviewerRecoveryBinding, error) {
	if s.Root == nil || s.Directory != s.Root.Path() {
		return ReviewerRecoveryBinding{}, ErrReviewerRecoveryBinding
	}
	h, raw, err := s.recoveryHead(ctx, run)
	if err != nil {
		return ReviewerRecoveryBinding{}, boundedReviewerRecoveryError(recoveryFailure(ctx, nil, err))
	}
	if !recoveryProfile(h) {
		return ReviewerRecoveryBinding{}, ErrReviewerRecoveryUnsupported
	}
	if s.accepted(h) != nil {
		return ReviewerRecoveryBinding{}, ErrReviewerRecoveryBinding
	}
	b, err := recoveryBudget(ctx)
	if err != nil {
		return ReviewerRecoveryBinding{}, err
	}
	v, err := s.state(ctx, h, b)
	if err != nil {
		return ReviewerRecoveryBinding{}, recoveryFailure(ctx, b, ErrReviewerRecoveryBinding)
	}
	return recoveryBinding(h, raw, v)
}

// DecodeReviewerRecoveryRequest accepts the closed canonical Go JSON wire
// representation. Answer is base64 and is never JSON-normalized by this decoder.
func DecodeReviewerRecoveryRequest(raw []byte) (ReviewerRecoveryRequest, error) {
	var q ReviewerRecoveryRequest
	if len(raw) > 128<<10 || strictInventory(bytes.TrimSpace(raw), &q) != nil || !validRecoveryRequest(q) {
		return ReviewerRecoveryRequest{}, ErrReviewerRecoveryBinding
	}
	return q, nil
}

func validRecoveryRequest(q ReviewerRecoveryRequest) bool {
	return q.Binding.Version == ReviewerRecoveryVersion && validDurableID(q.Binding.RunID) && validDurableID(q.Binding.SpentTaskID) && validDurableID(q.RecoveryID) && q.Quiescence == ReviewerRecoveryQuiescence && portableNarrativeText(q.Reason) && q.Reason != "" && len(q.Answer) > 0 && len(q.Answer) <= 65536 && cat.NativeDigestV3(q.Answer) == q.AnswerSHA256 && q.Corrected.Valid() && q.Corrected.Bytes <= 8<<20
}

// validateReviewerRecovery performs no writes. Historical acceptance and all
// retained semantic dependencies must be available even when output exists.
type recoveryObservationKey struct{}

// Private, context-scoped test observation; it grants no access or authority.
func recoveryObserve(ctx context.Context, stage string) {
	if f, ok := ctx.Value(recoveryObservationKey{}).(func(string)); ok {
		f(stage)
	}
}

func (s DurableStore) validateReviewerRecovery(ctx context.Context, q ReviewerRecoveryRequest, h durableInventoryHead, raw []byte, b *cat.CallerBudgetV3) (durableInventoryState, cat.NativeCatalogV3, []byte, error) {
	return s.validateReviewerRecoveryForHandoff(ctx, q, h, raw, b, nil)
}

func (s DurableStore) validateReviewerRecoveryForHandoff(ctx context.Context, q ReviewerRecoveryRequest, h durableInventoryHead, raw []byte, b *cat.CallerBudgetV3, handoff *validatedRecoveryDescriptions) (durableInventoryState, cat.NativeCatalogV3, []byte, error) {
	recoveryObserve(ctx, "semantic-validation")
	bad := func() (durableInventoryState, cat.NativeCatalogV3, []byte, error) {
		return durableInventoryState{}, cat.NativeCatalogV3{}, nil, recoveryFailure(ctx, b, ErrReviewerRecoveryBinding)
	}
	if !validRecoveryRequest(q) || !recoveryProfile(h) || s.accepted(h) != nil {
		return bad()
	}
	v, err := s.state(ctx, h, b)
	if err != nil {
		return bad()
	}
	binding, err := recoveryBinding(h, raw, v)
	if err != nil || binding != q.Binding || v.Cursor != len(v.Prepared) || validateDescriptionOrder(ctx, v, b) != nil {
		return bad()
	}
	refs := append([]publication.StoredObject{v.Base, v.Proposed}, v.Descriptions...)
	if v.ProposalView == nil {
		return bad()
	}
	refs = append(refs, v.ProposalView.Catalog, v.ProposalView.View)
	for _, ref := range refs {
		if !ref.Valid() || ref.Bytes > recoveryRecordLimit {
			return bad()
		}
	}
	// Reopen exact review history rather than trusting approval counts alone.
	approved := map[int]publication.StoredObject{}
	for _, history := range v.DescriptionHistory {
		candidateRaw, e := s.recoveryObject(ctx, descriptionCandidatePrefix, history.Candidate, b)
		var candidate DescriptionCandidate
		if e != nil || strictInventory(candidateRaw, &candidate) != nil || candidate.Binding.Index < 0 || candidate.Binding.Index >= len(v.Prepared) || candidate.Binding != recordBinding(v, candidate.Binding.Index) {
			return bad()
		}
		decisionRaw, e := s.recoveryObject(ctx, descriptionDecisionPrefix, history.Decision, b)
		decision, e2 := decodeDescriptionReview(decisionRaw, candidate, v.Reviewer)
		if e != nil || e2 != nil || decision.Decision != history.Result {
			return bad()
		}
		if _, e = s.recoveryObject(ctx, descriptionRawPrefix, candidate.Raw, b); e != nil {
			return bad()
		}
		if _, e = s.recoveryObject(ctx, "inventory-description-", candidate.Description, b); e != nil {
			return bad()
		}
		if decision.Decision == "APPROVE" {
			if _, exists := approved[candidate.Binding.Index]; exists {
				return bad()
			}
			approved[candidate.Binding.Index] = candidate.Description
		}
	}
	if len(approved) != len(v.Completed) {
		return bad()
	}
	for i, index := range v.Completed {
		if approved[index] != v.Descriptions[i] {
			return bad()
		}
	}
	if handoff == nil {
		_, err = s.descriptions(ctx, v, b)
	} else {
		// Publish the handoff only to this caller; a later validation failure
		// causes verifyRecoveryPlan to discard it without reuse.
		handoff.root, handoff.stateRef = s.Root, h.State
		handoff.stateBytes, err = json.Marshal(v)
		if err == nil {
			err = b.Reserve(ctx, uint64(len(handoff.stateBytes))) // owned state encoding, not semantic replay
		}
		if err == nil {
			_, err = s.descriptionsForHandoff(ctx, v, b, &handoff.descriptions)
		}
	}
	if err != nil {
		return bad()
	}
	c, err := cat.ReopenStoredNativeV3(ctx, s.Root, v.Proposed, b, v.Interpreter, false)
	if err != nil {
		return bad()
	}
	next, err := applyInventoryDecision(ctx, b, c, q.Answer, true, v.Reviewer)
	if err != nil {
		return bad()
	}
	corrected, err := next.Bytes(ctx)
	if err != nil {
		return bad()
	}
	existing, err := s.recoveryObject(ctx, "inventory-catalog-", q.Corrected, b)
	if err != nil || !bytes.Equal(existing, corrected) {
		return bad()
	}
	// Reapplication preserves immutable evidence by the ordinary decision owner;
	// also require exact equality explicitly at the recovery boundary.
	proposedRaw, err := s.recoveryObject(ctx, "inventory-catalog-", v.Proposed, b)
	var before, after cat.NativeCatalogWireV3
	if err != nil || cat.DecodeNativeV3(proposedRaw, &before) != nil || cat.DecodeNativeV3(corrected, &after) != nil || !reflect.DeepEqual(before.Evidence, after.Evidence) {
		return bad()
	}
	// Validate original proposal-view lineage before any intent is retained.
	if _, err = s.projectFromProposalView(ctx, b, h, v, Report{CatalogRevision: next.Revision(), ReviewMode: v.Report.ReviewMode}, corrected, nil); err != nil {
		return bad()
	}
	return v, next, corrected, nil
}

type reviewerRecoveryTip struct {
	Ordinal  int
	SHA256   string
	Plan     *reviewerRecoveryPlanAck  `json:",omitempty"`
	Finished *publication.StoredObject `json:",omitempty"`
}

func (s DurableStore) prepareReviewerRecovery(ctx context.Context, intent reviewerRecoveryIntent, h durableInventoryHead, v durableInventoryState, next cat.NativeCatalogV3, corrected []byte, b *cat.CallerBudgetV3, accounting ReviewerRecoveryAccounting) (reviewerRecoveryPlan, error) {
	bad := func(err error) (reviewerRecoveryPlan, error) { return reviewerRecoveryPlan{}, err }
	v.Corrected = intent.Request.Corrected
	recordInventoryStage(&v.Report, "review", true)
	recordInventoryStage(&v.Report, "catalog", true)
	ds, err := s.descriptions(ctx, v, b)
	if err != nil {
		return bad(err)
	}
	report, final, err := reconcileInventory(ctx, b, v.Report, ds, next)
	if err != nil || !bytes.Equal(final, corrected) {
		return bad(ErrReviewerRecoveryBinding)
	}
	report.SemanticReservedNS = h.SemanticNS
	report.PublicationRunReservedBytes, report.PublicationRunWork, report.PublicationRunPackets = h.Used, h.Work, h.Packets
	report.CallerBytes = 0
	report.CallerAccounting = "RECOVERY_OBSERVATIONAL_ATTEMPT_LEDGER; UNFINISHED_WORK_UNKNOWN; ORIGINAL_SEMANTIC_ACCOUNTING_FROZEN"
	report.ReviewerRecovery = &accounting
	report.Published = true
	recordInventoryStage(&report, "publication", true)
	inventory, err := s.projectFromProposalView(ctx, b, h, v, report, corrected, nil)
	if err != nil {
		return bad(err)
	}
	base, err := s.recoveryObject(ctx, "inventory-catalog-", v.Base, b)
	if err != nil {
		return bad(err)
	}
	proposed, err := s.recoveryObject(ctx, "inventory-catalog-", v.Proposed, b)
	if err != nil {
		return bad(err)
	}
	reportRaw, err := json.Marshal(report)
	if err != nil {
		return bad(err)
	}
	files := []ArtifactV3{{"catalog-base.json", base}, {"catalog-proposed.json", proposed}, {"catalog-corrected.json", corrected}, {"report.json", reportRaw}, {"inventory.json", inventory}}
	manifest := PublicationManifestV3{Version: "lsp-trace.application-inventory-publication.v3", Status: "PROVISIONAL", Feature: "UNRESOLVED", Consumer: "UNRESOLVED", Completeness: "UNKNOWN", Absence: "PROHIBITED", Artifacts: []PublishedArtifactV3{}, CallerBytes: 16384}
	total := uint64(0)
	for _, file := range files {
		if len(file.Bytes) == 0 || len(file.Bytes) > 8<<20 {
			return bad(ErrReviewerRecoveryBudget)
		}
		total += uint64(len(file.Bytes))
		manifest.CallerBytes += uint64(len(file.Bytes))
		manifest.Artifacts = append(manifest.Artifacts, PublishedArtifactV3{file.Name, cat.NativeDigestV3(file.Bytes), len(file.Bytes)})
	}
	// Record the logical publication/verification work before effects. This is
	// an observation, not prepaid credit or permission to omit later checks.
	if b.Reserve(ctx, total*12+65536) != nil {
		return bad(ErrReviewerRecoveryBudget)
	}
	manifestRaw, _ := json.Marshal(manifest)
	h.Report, err = publication.StoreObject(s.Root, "inventory-report-", reportRaw)
	if err != nil {
		return bad(err)
	}
	h.Manifest, err = publication.StoreObject(s.Root, "inventory-publication-manifest-", manifestRaw)
	if err != nil {
		return bad(err)
	}
	v.Report = report
	h.Phase = "Published"
	if err = s.issueNext(&h, v); err != nil {
		return bad(err)
	}
	h.TaskID = recoverySuccessorID(recoveryDigest(intent))
	if err = s.buildDelivery(ctx, &h, b); err != nil {
		return bad(err)
	}
	h.State, err = s.saveState(ctx, v, b)
	if err != nil {
		return bad(err)
	}
	h.OutputBytes = total
	h.ReviewerRecovery = &reviewerRecoveryHead{ReviewerRecoveryVersion, intent.Request.RecoveryID, recoveryDigest(intent), intent.Request.Binding.SpentTaskID}
	h.Acceptance = "inventory-recovery-completion-" + h.RunID + "-" + intent.Request.RecoveryID
	headBytes, _ := encodeInventoryHead(h)
	if len(headBytes) > recoveryHeadLimit || len(inventoryAcceptance(h)) > 4<<20 {
		return bad(ErrReviewerRecoveryBudget)
	}
	// Keep original deadline fields and semantic counters; only receipt semantics
	// are recovery-specific. No second Reviewer and no original lease renewal.
	return reviewerRecoveryPlan{Version: ReviewerRecoveryVersion, IntentSHA256: recoveryDigest(intent), Head: h, Artifacts: files, Manifest: manifestRaw, Report: report}, nil
}

func (s DurableStore) verifyRecoveryOutput(ctx context.Context, p reviewerRecoveryPlan) error {
	if ctx == nil || ctx.Err() != nil {
		return ErrReviewerRecoveryOutput
	}
	recoveryObserve(ctx, "output-verification")
	dest := filepath.Join(s.Directory, "inventory-output-"+p.Head.RunID)
	canonical, err := filepath.EvalSymlinks(dest)
	if err != nil || canonical != dest {
		return ErrReviewerRecoveryOutput
	}
	info, err := os.Lstat(dest)
	if err != nil || !info.IsDir() || info.Mode().Perm() != 0700 {
		return ErrReviewerRecoveryOutput
	}
	entries, err := os.ReadDir(dest)
	if err != nil || len(entries) != len(p.Artifacts)+1 {
		return ErrReviewerRecoveryOutput
	}
	expected := map[string][]byte{"manifest.json": p.Manifest}
	for _, a := range p.Artifacts {
		if _, ok := expected[a.Name]; ok {
			return ErrReviewerRecoveryOutput
		}
		expected[a.Name] = a.Bytes
	}
	root, err := publication.OpenRoot(dest)
	if err != nil {
		return ErrReviewerRecoveryOutput
	}
	defer root.Close()
	for _, entry := range entries {
		want, ok := expected[entry.Name()]
		if !ok {
			return ErrReviewerRecoveryOutput
		}
		got, e := publication.ReadVerifiedBoundFileCheckedContext(ctx, root, entry.Name(), int64(len(want)))
		if e != nil || !bytes.Equal(got, want) || ctx.Err() != nil {
			return ErrReviewerRecoveryOutput
		}
	}
	last, err := os.Lstat(dest)
	resolved, resolveErr := filepath.EvalSymlinks(dest)
	lastEntries, listErr := os.ReadDir(dest)
	if err != nil || resolveErr != nil || resolved != dest || !os.SameFile(info, last) || listErr != nil || len(lastEntries) != len(expected) {
		return ErrReviewerRecoveryOutput
	}
	for _, entry := range lastEntries {
		if _, ok := expected[entry.Name()]; !ok {
			return ErrReviewerRecoveryOutput
		}
	}
	if err = root.Close(); err != nil {
		return ErrReviewerRecoveryOutput
	}
	return nil
}

func (s DurableStore) loadRecoveryPlan(ctx context.Context, i reviewerRecoveryIntent, b *cat.CallerBudgetV3, allowUnacknowledged bool) (reviewerRecoveryIntent, reviewerRecoveryPlan, error) {
	run := i.Request.Binding.RunID
	var p reviewerRecoveryPlan
	ack, ackErr := s.recoveryAck(ctx, i)
	var ref *publication.StoredObject
	if ackErr == nil {
		ref = &ack.Plan
	} else if !allowUnacknowledged || !errors.Is(ackErr, os.ErrNotExist) {
		if !errors.Is(ackErr, os.ErrNotExist) {
			return i, p, ackErr
		}
		return i, p, ErrReviewerRecoveryBinding
	}
	if info, e := os.Lstat(filepath.Join(s.Directory, recoveryName(run, "plan"))); e != nil || info.Size() > recoveryPlanLimit {
		return i, p, ErrReviewerRecoveryBinding
	}
	raw, err := s.recoveryPayload(ctx, recoveryName(run, "plan"), ref, b)
	if err != nil || strictInventory(raw, &p) != nil || p.Version != ReviewerRecoveryVersion || p.IntentSHA256 != recoveryDigest(i) || p.Head.ReviewerRecovery == nil || p.Head.ReviewerRecovery.IntentSHA256 != p.IntentSHA256 || p.Head.ReviewerRecovery.RecoveryID != i.Request.RecoveryID || p.Head.PreviousTaskID != i.Request.Binding.SpentTaskID || p.Head.Sequence != i.Request.Binding.Sequence+1 || p.Head.Phase != "Published" || p.Head.Status != "READY" {
		return i, p, ErrReviewerRecoveryBinding
	}
	var original durableInventoryHead
	if decodeInventoryHead(i.ClaimedHead, &original) != nil || !recoveryProfile(original) || cat.NativeDigestV3(i.ClaimedHead) != i.Request.Binding.HeadSHA256 || len(i.ClaimedHead) != i.Request.Binding.HeadBytes || p.Head.Used != original.Used || p.Head.Work != original.Work || p.Head.Packets != original.Packets || p.Head.SemanticNS != original.SemanticNS || p.Head.Deadline != original.Deadline || p.Head.RunDeadline != original.RunDeadline {
		return i, p, ErrReviewerRecoveryBinding
	}
	if len(p.ArtifactRefs) != 5 || p.Head.Input != i.Request.Corrected || p.Head.ReviewerRecovery.SpentTaskID != original.TaskID || p.Head.Acceptance != "inventory-recovery-completion-"+run+"-"+i.Request.RecoveryID {
		return i, p, ErrReviewerRecoveryBinding
	}
	if original.State != i.StateSnapshot {
		return i, p, ErrReviewerRecoveryBinding
	}
	state, err := s.recoveryObject(ctx, "inventory-state-", original.State, b)
	if err != nil {
		return i, p, ErrReviewerRecoveryBinding
	}
	var originalState durableInventoryState
	if strictInventory(state, &originalState) != nil {
		return i, p, ErrReviewerRecoveryBinding
	}
	if err = s.reopenRecoveryArtifacts(ctx, i, originalState, &p, b); err != nil {
		return i, p, err
	}
	var m PublicationManifestV3
	if strictInventory(p.Manifest, &m) != nil || m.Authority != 0 || m.Accepted || m.Status != "PROVISIONAL" || m.Completeness != "UNKNOWN" || m.Absence != "PROHIBITED" || m.Feature != "UNRESOLVED" || m.Consumer != "UNRESOLVED" || len(m.Artifacts) != 5 || m.SemanticReservedNS != 0 {
		return i, p, ErrReviewerRecoveryBinding
	}
	names := []string{"catalog-base.json", "catalog-proposed.json", "catalog-corrected.json", "report.json", "inventory.json"}
	total := uint64(0)
	for n, a := range p.Artifacts {
		if a.Name != names[n] || m.Artifacts[n] != (PublishedArtifactV3{a.Name, cat.NativeDigestV3(a.Bytes), len(a.Bytes)}) {
			return i, p, ErrReviewerRecoveryBinding
		}
		total += uint64(len(a.Bytes))
	}
	if total != p.Head.OutputBytes || m.CallerBytes != 16384+total || cat.NativeDigestV3(p.Manifest) != "sha256:"+p.Head.Manifest.ID || len(p.Manifest) != p.Head.Manifest.Bytes || cat.NativeDigestV3(p.Artifacts[2].Bytes) != "sha256:"+i.Request.Corrected.ID || cat.NativeDigestV3(p.Artifacts[3].Bytes) != "sha256:"+p.Head.Report.ID || recoveryDigest(p.Report) != cat.NativeDigestV3(p.Artifacts[3].Bytes) || !p.Report.Published || p.Report.Authority != 0 || p.Report.Accepted || p.Report.Completeness != "UNKNOWN" || p.Report.InventoryPath != "" {
		return i, p, ErrReviewerRecoveryBinding
	}
	if s.accepted(original) != nil {
		return i, p, ErrReviewerRecoveryBinding
	}
	binding, e := recoveryBinding(original, i.ClaimedHead, originalState)
	if e != nil || binding != i.Request.Binding {
		return i, p, ErrReviewerRecoveryBinding
	}
	expectedState := originalState
	expectedState.Corrected = i.Request.Corrected
	expectedState.Report = p.Report
	expectedStateRaw, e := json.Marshal(expectedState)
	if e != nil || len(expectedStateRaw) > recoveryRecordLimit || p.Head.State != recoveryReference(expectedStateRaw) {
		return i, p, ErrReviewerRecoveryBinding
	}
	recoveryObserve(ctx, "state-target")
	stateRaw, e := s.recoveryObject(ctx, "inventory-state-", p.Head.State, b)
	if e != nil || !bytes.Equal(stateRaw, expectedStateRaw) {
		return i, p, ErrReviewerRecoveryBinding
	}
	expected := original
	expected.Phase = "Published"
	expected.Status = "READY"
	expected.Sequence++
	expected.PreviousTaskID = original.TaskID
	expected.TaskID = recoverySuccessorID(recoveryDigest(i))
	expected.ClaimedRecord = nil
	expected.Actor = originalState.Interpreter
	expected.Role = "interpreter"
	expected.Prompt = originalState.Policy.RolePrompts[0]
	expected.InputPrefix = "inventory-catalog-"
	expected.Input = i.Request.Corrected
	expected.Delivery = inventoryDelivery{}
	expected.State = p.Head.State
	expected.Report = p.Head.Report
	expected.Manifest = p.Head.Manifest
	expected.OutputBytes = total
	expected.ReviewerRecovery = &reviewerRecoveryHead{ReviewerRecoveryVersion, i.Request.RecoveryID, recoveryDigest(i), original.TaskID}
	expected.Acceptance = "inventory-recovery-completion-" + run + "-" + i.Request.RecoveryID
	if !reflect.DeepEqual(expected, p.Head) || ackErr == nil && (ack.SuccessorTaskID != p.Head.TaskID || ack.HeadSHA256 != recoveryDigest(p.Head)) {
		return i, p, ErrReviewerRecoveryBinding
	}
	return i, p, nil
}

func (s DurableStore) verifyRecoveryPlan(ctx context.Context, i reviewerRecoveryIntent, p reviewerRecoveryPlan, b *cat.CallerBudgetV3) error {
	var h durableInventoryHead
	if decodeInventoryHead(i.ClaimedHead, &h) != nil {
		return ErrReviewerRecoveryBinding
	}
	var handoff validatedRecoveryDescriptions
	v, next, corrected, e := s.validateReviewerRecoveryForHandoff(ctx, i.Request, h, i.ClaimedHead, b, &handoff)
	if e != nil {
		return e
	}
	accounting, e := s.recoveryLedger(ctx, i, "", false)
	if e != nil {
		return e
	}
	a := p.Report.ReviewerRecovery
	if a == nil || a.Operations < 1 || a.Operations > accounting.Operations {
		return ErrReviewerRecoveryAccounting
	}
	d, e := s.recoveryAttempt(ctx, i, a.Operations, a.AttemptSHA256)
	if e != nil {
		return ErrReviewerRecoveryAccounting
	}
	frozen, e := recoveryAttemptAccounting(i, d)
	if e != nil || *a != frozen {
		return ErrReviewerRecoveryAccounting
	}
	recoveryObserve(ctx, "description-handoff")
	ds, e := handoff.recheck(ctx, s, h.State, v, b)
	if e != nil {
		return e
	}
	recoveryObserve(ctx, "description-handoff-checked")
	recordInventoryStage(&v.Report, "review", true)
	recordInventoryStage(&v.Report, "catalog", true)
	r, final, e := reconcileInventory(ctx, b, v.Report, ds, next)
	if e != nil || !bytes.Equal(final, corrected) {
		return ErrReviewerRecoveryBinding
	}
	r.SemanticReservedNS = h.SemanticNS
	r.PublicationRunReservedBytes = h.Used
	r.PublicationRunWork = h.Work
	r.PublicationRunPackets = h.Packets
	r.CallerBytes = 0
	r.CallerAccounting = "RECOVERY_OBSERVATIONAL_ATTEMPT_LEDGER; UNFINISHED_WORK_UNKNOWN; ORIGINAL_SEMANTIC_ACCOUNTING_FROZEN"
	r.ReviewerRecovery = a
	r.Published = true
	recordInventoryStage(&r, "publication", true)
	if recoveryDigest(r) != recoveryDigest(p.Report) {
		return ErrReviewerRecoveryBinding
	}
	export, e := s.projectFromProposalView(ctx, b, h, v, r, corrected, nil)
	if e != nil || !bytes.Equal(export, p.Artifacts[4].Bytes) {
		return ErrReviewerRecoveryBinding
	}
	if b.Reserve(ctx, p.Head.OutputBytes*12+uint64(len(p.Manifest))*8+65536) != nil {
		return ErrReviewerRecoveryBudget
	}
	return nil
}

func (s DurableStore) acceptedReviewerRecovery(h durableInventoryHead) error {
	return s.acceptedReviewerRecoveryContext(context.Background(), h)
}

// Task observes publication completion metadata only. It grants no verified
// artifact readback; that requires a separately observed, fully verified Result.
func (s DurableStore) acceptedReviewerRecoveryContext(ctx context.Context, h durableInventoryHead) error {
	i, e := s.recoveryIntent(ctx, h.RunID)
	if e != nil {
		return e
	}
	return s.acceptedReviewerRecoveryIntent(ctx, h, i)
}
func (s DurableStore) acceptedReviewerRecoveryIntent(ctx context.Context, h durableInventoryHead, i reviewerRecoveryIntent) error {
	a, e := s.recoveryAck(ctx, i)
	if e != nil {
		return e
	}
	if h.ReviewerRecovery == nil || *h.ReviewerRecovery != (reviewerRecoveryHead{ReviewerRecoveryVersion, i.Request.RecoveryID, recoveryDigest(i), i.Request.Binding.SpentTaskID}) || h.TaskID != a.SuccessorTaskID || recoveryDigest(h) != a.HeadSHA256 || h.Acceptance != "inventory-recovery-completion-"+h.RunID+"-"+i.Request.RecoveryID {
		return ErrReviewerRecoveryBinding
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	// Metadata existence/size is observable without opening the plan payload.
	info, e := os.Lstat(filepath.Join(s.Directory, recoveryName(h.RunID, "plan")))
	if e != nil || !info.Mode().IsRegular() || info.Size() != int64(a.Plan.Bytes) {
		return ErrReviewerRecoveryBinding
	}
	e = publication.VerifyRecoveryCompletionContext(ctx, s.Root, h.Acceptance, inventoryAcceptance(h), publication.RecoveryCompletionBinding{Intent: a.IntentSHA256, Plan: recoveryDigest(a)})
	if e != nil {
		return e
	}
	return ctx.Err()
}

func boundedReviewerRecoveryError(err error) error {
	if err == nil {
		return nil
	}
	for _, reason := range []error{context.Canceled, context.DeadlineExceeded, cat.ErrObservationOverflowV3, ErrReviewerRecoveryAccounting, ErrReviewerRecoveryBinding, ErrReviewerRecoveryUnsupported, ErrReviewerRecoveryOutput, ErrReviewerRecoveryBudget, publication.ErrBoundFileBusy, publication.ErrLockSubstitution} {
		if errors.Is(err, reason) {
			return reason
		}
	}
	return ErrReviewerRecoveryUnconfirmed
}

func (s DurableStore) RecoverReviewerPublication(ctx context.Context, q ReviewerRecoveryRequest) (DurableTask, error) {
	task, err := s.recoverReviewerPublication(ctx, q, nil)
	return task, boundedReviewerRecoveryError(recoveryFailure(ctx, nil, err))
}
func (s DurableStore) recoverReviewerPublication(ctx context.Context, q ReviewerRecoveryRequest, checkpoint func(string) error) (result DurableTask, err error) {
	if s.Root == nil || s.Directory != s.Root.Path() || len(q.Answer) > 65536 {
		return result, ErrReviewerRecoveryBinding
	}
	q.Answer = append([]byte(nil), q.Answer...)
	if !validRecoveryRequest(q) || ctx == nil {
		return result, ErrReviewerRecoveryBinding
	}
	if e := ctx.Err(); e != nil {
		return result, e
	}
	// Identity/control preflight is bounded and does not open semantic payloads.
	current, currentRaw, e := s.recoveryHead(ctx, q.Binding.RunID)
	if e != nil {
		return result, e
	}
	intent, readErr := s.recoveryIntent(ctx, q.Binding.RunID)
	if readErr == nil {
		if !reflect.DeepEqual(intent.Request, q) {
			return result, ErrReviewerRecoveryBinding
		}
	} else if !errors.Is(readErr, os.ErrNotExist) {
		return result, ErrReviewerRecoveryBinding
	} else {
		if !recoveryProfile(current) {
			return result, ErrReviewerRecoveryUnsupported
		}
		if !recoveryHeadMatches(q.Binding, current, currentRaw) {
			return result, ErrReviewerRecoveryBinding
		}
	}
	lock, e := publication.LockReviewerOperation(ctx, s.Root, q.Binding.RunID)
	if e != nil {
		return result, e
	}
	defer func() {
		if e := lock.Close(); e != nil {
			result = DurableTask{}
			err = errors.Join(err, e)
		}
	}()
	current, currentRaw, e = s.recoveryHead(ctx, q.Binding.RunID)
	if e != nil {
		return result, e
	}
	intent, readErr = s.recoveryIntent(ctx, q.Binding.RunID)
	createdIntent := errors.Is(readErr, os.ErrNotExist)
	if !createdIntent && (readErr != nil || !reflect.DeepEqual(intent.Request, q)) {
		return result, ErrReviewerRecoveryBinding
	}
	original, originalRaw := current, currentRaw
	if !createdIntent {
		originalRaw = intent.ClaimedHead
		if decodeInventoryHead(originalRaw, &original) != nil {
			return result, ErrReviewerRecoveryBinding
		}
	}
	if !recoveryProfile(original) {
		return result, ErrReviewerRecoveryUnsupported
	}
	if current.ReviewerRecovery == nil && !bytes.Equal(currentRaw, originalRaw) {
		return result, ErrReviewerRecoveryBinding
	}
	b, e := recoveryBudget(ctx)
	if e != nil {
		return result, e
	}
	var v durableInventoryState
	var next cat.NativeCatalogV3
	var corrected []byte
	stop := func(stage string) error {
		if checkpoint != nil {
			return checkpoint(stage)
		}
		return nil
	}
	if createdIntent {
		for _, kind := range []string{"admitted", "ledger-tip", "debit-001", "plan"} {
			if _, se := os.Lstat(filepath.Join(s.Directory, recoveryName(q.Binding.RunID, kind))); !errors.Is(se, os.ErrNotExist) {
				return result, ErrReviewerRecoveryAccounting
			}
		}
		if current.ReviewerRecovery != nil || !recoveryHeadMatches(q.Binding, current, currentRaw) {
			return result, ErrReviewerRecoveryBinding
		}
		// Intent records the exact requested transaction, not semantic admission.
		// Start its durable attempt before any dependency/semantic verification.
		intent = reviewerRecoveryIntent{ReviewerRecoveryVersion, q, append([]byte(nil), originalRaw...), original.State, "UNKNOWN"}
		if e = lock.Validate(); e != nil {
			return result, e
		}
		if e = s.recoveryCreate(ctx, recoveryName(q.Binding.RunID, "intent"), intent); e != nil {
			return result, e
		}
		if e = stop("initial-intent"); e != nil {
			return result, e
		}
	}
	if e = s.initializeRecovery(ctx, intent, stop); e != nil {
		return result, e
	}
	if e = lock.Validate(); e != nil {
		return result, e
	}
	accounting, e := s.recoveryLedger(ctx, intent, "RECOVER", !createdIntent)
	if e != nil {
		return result, e
	}
	defer func() {
		err = recoveryFailure(ctx, b, err)
		outcome := "RETURNED"
		if err != nil {
			outcome = "FAILED"
		}
		_, finishErr := s.finishRecoveryAttempt(ctx, intent, accounting, b, outcome)
		if finishErr != nil {
			err = errors.Join(err, finishErr)
			result = DurableTask{}
		}
	}()
	if e = stop("intent"); e != nil {
		return result, e
	}
	// An acknowledged attempt now precedes all heavy verification.
	ack, ackErr := s.recoveryAck(ctx, intent)
	if ackErr != nil && !errors.Is(ackErr, os.ErrNotExist) {
		return result, ackErr
	}
	if ackErr != nil {
		if current.ReviewerRecovery != nil {
			return result, ErrReviewerRecoveryBinding
		}
		if _, se := os.Lstat(filepath.Join(s.Directory, "inventory-output-"+q.Binding.RunID)); !errors.Is(se, os.ErrNotExist) {
			return result, ErrReviewerRecoveryOutput
		}
	}
	_, planErr := os.Lstat(filepath.Join(s.Directory, recoveryName(q.Binding.RunID, "plan")))
	if errors.Is(planErr, os.ErrNotExist) {
		if ackErr == nil || current.ReviewerRecovery != nil {
			return result, ErrReviewerRecoveryBinding
		}
		v, next, corrected, e = s.validateReviewerRecovery(ctx, q, original, originalRaw, b)
		if e != nil {
			return result, e
		}
		candidate, pe := s.prepareReviewerRecovery(ctx, intent, original, v, next, corrected, b, accounting)
		if pe != nil {
			return result, pe
		}
		if e = lock.Validate(); e != nil {
			return result, e
		}
		if e = s.freezeRecoveryArtifacts(ctx, &candidate); e != nil {
			return result, e
		}
		if e = stop("plan-blobs"); e != nil {
			return result, e
		}
		if e = s.recoveryCreate(ctx, recoveryName(q.Binding.RunID, "plan"), candidate); e != nil {
			return result, e
		}
		if e = stop("plan-candidate"); e != nil {
			return result, e
		}
	} else if planErr != nil {
		return result, ErrReviewerRecoveryBinding
	}
	intent, plan, e := s.loadRecoveryPlan(ctx, intent, b, ackErr != nil)
	if e != nil {
		return result, e
	}
	if current.ReviewerRecovery != nil {
		want, _ := encodeInventoryHead(plan.Head)
		if !bytes.Equal(currentRaw, want) {
			return result, ErrReviewerRecoveryBinding
		}
	}
	if e = s.verifyRecoveryPlan(ctx, intent, plan, b); e != nil {
		return result, e
	}
	if ackErr != nil {
		planBytes, _ := json.Marshal(plan)
		ack = reviewerRecoveryPlanAck{ReviewerRecoveryVersion, recoveryDigest(intent), plan.Head.TaskID, recoveryDigest(plan.Head), recoveryReference(planBytes)}
		if e = lock.Validate(); e != nil {
			return result, e
		}
		if e = s.acknowledgeRecoveryPlan(ctx, intent, ack); e != nil {
			return result, e
		}
	}
	if e = stop("plan-ack"); e != nil {
		return result, e
	}
	observe := func(stage string) error {
		if e := lock.Validate(); e != nil {
			return e
		}
		v := reviewerRecoveryObservation{ReviewerRecoveryVersion, recoveryDigest(intent), recoveryDigest(plan), stage, "OBSERVATION_ONLY_NOT_ACCEPTANCE", accounting.Operations, time.Now().UTC().UnixNano()}
		return s.recoveryCreate(ctx, recoveryName(q.Binding.RunID, fmt.Sprintf("observation-%03d-%s", accounting.Operations, stage)), v)
	}
	if e = observe("plan-reopened"); e != nil {
		return result, e
	}
	if e = stop("plan"); e != nil {
		return result, e
	}
	if e = lock.Validate(); e != nil {
		return result, e
	}
	destination := filepath.Join(s.Directory, "inventory-output-"+q.Binding.RunID)
	_, e = os.Lstat(destination)
	if errors.Is(e, os.ErrNotExist) {
		if current.ReviewerRecovery != nil {
			return result, ErrReviewerRecoveryOutput
		}
		// A fresh observational publication counter keeps the immutable manifest
		// independent of preparation/resume work; merge its measured work below.
		pb, be := recoveryBudget(ctx)
		if be != nil {
			return result, be
		}
		var fault publicationFaultV3
		if checkpoint != nil {
			fault = func(stage string) error { return checkpoint("publication:" + stage) }
		}
		m, pe := publishV3(ctx, destination, plan.Artifacts, pb, fault)
		used, _ := pb.Usage()
		if used > 0 {
			if e = b.Reserve(ctx, used); e != nil {
				return result, recoveryFailure(ctx, b, e)
			}
		}
		if pe != nil {
			return result, recoveryFailure(ctx, pb, ErrReviewerRecoveryOutput)
		}
		raw, _ := json.Marshal(m)
		if !bytes.Equal(raw, plan.Manifest) {
			return result, ErrReviewerRecoveryOutput
		}
	} else if e != nil {
		return result, ErrReviewerRecoveryOutput
	}
	if e = observe("output-present-unverified"); e != nil {
		return result, e
	}
	if e = stop("published"); e != nil {
		return result, e
	}
	if e = lock.Validate(); e != nil {
		return result, e
	}
	if e = s.verifyRecoveryOutput(ctx, plan); e != nil {
		return result, e
	}
	if e = observe("output-verified-this-attempt"); e != nil {
		return result, e
	}
	if e = stop("verified"); e != nil {
		return result, e
	}
	if current.ReviewerRecovery == nil {
		if e = lock.Validate(); e != nil {
			return result, e
		}
		if _, e = s.change(ctx, currentRaw, plan.Head); e != nil {
			return result, e
		}
	}
	if e = observe("successor-head-present"); e != nil {
		return result, e
	}
	if e = stop("head-CAS"); e != nil {
		return result, e
	}
	if e = lock.Validate(); e != nil {
		return result, e
	}
	e = publication.PublishRecoveryCompletion(ctx, s.Root, plan.Head.Acceptance, inventoryAcceptance(plan.Head), publication.RecoveryCompletionBinding{Intent: plan.IntentSHA256, Plan: recoveryDigest(ack)}, func(c context.Context) error {
		if e := lock.Validate(); e != nil {
			return e
		}
		return s.verifyRecoveryOutput(c, plan)
	})
	if e != nil {
		return result, e
	}
	if e = observe("receipt-verified"); e != nil {
		return result, e
	}
	if e = stop("receipt"); e != nil {
		return result, e
	}
	result, e = s.taskFromHead(ctx, plan.Head, plan.Head.TaskID)
	if e != nil || result.Status != "PUBLISHED" {
		return DurableTask{}, ErrReviewerRecoveryUnconfirmed
	}
	return result, nil
}

func (s DurableStore) reviewerRecoveryResult(ctx context.Context, h durableInventoryHead) (result Report, err error) {
	lock, e := publication.LockReviewerOperation(ctx, s.Root, h.RunID)
	if e != nil {
		return result, e
	}
	defer func() {
		if e := lock.Close(); e != nil {
			result = Report{}
			err = errors.Join(err, e)
		}
	}()
	current, _, e := s.recoveryHead(ctx, h.RunID)
	if e != nil || !reflect.DeepEqual(current, h) {
		return result, ErrReviewerRecoveryBinding
	}
	intent, e := s.recoveryIntent(ctx, h.RunID)
	if e != nil {
		return result, e
	}
	if e = s.acceptedReviewerRecoveryIntent(ctx, h, intent); e != nil {
		return result, e
	}
	if e = lock.Validate(); e != nil {
		return result, e
	}
	accounting, e := s.recoveryLedger(ctx, intent, "RESULT", true)
	if e != nil {
		return result, e
	}
	b, e := recoveryBudget(ctx)
	if e != nil {
		return result, e
	}
	defer func() {
		err = recoveryFailure(ctx, b, err)
		outcome := "RETURNED"
		if err != nil {
			outcome = "FAILED"
		}
		final, finishErr := s.finishRecoveryAttempt(ctx, intent, accounting, b, outcome)
		if finishErr != nil {
			err = errors.Join(err, finishErr)
		}
		if err != nil {
			result = Report{}
		} else {
			result.ReviewerRecovery = &final
		}
	}()
	intent, plan, e := s.loadRecoveryPlan(ctx, intent, b, false)
	if e != nil {
		return result, e
	}
	if !reflect.DeepEqual(h, plan.Head) {
		return result, ErrReviewerRecoveryBinding
	}
	if e = s.verifyRecoveryPlan(ctx, intent, plan, b); e != nil {
		return result, e
	}
	if e = s.verifyRecoveryOutput(ctx, plan); e != nil {
		return result, e
	}
	if e = lock.Validate(); e != nil {
		return result, e
	}
	result = plan.Report
	result.ReviewerRecovery = &accounting
	result.InventoryPath = filepath.Join(s.Directory, "inventory-output-"+h.RunID, "inventory.json")
	return result, nil
}
