//go:build darwin || linux

package applicationinventory

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"syscall"
	"testing"
	"time"

	census "lsp-trace/internal/censusacquisition"
	dr "lsp-trace/internal/describerequest"
	dw "lsp-trace/internal/describeworker"
	sc "lsp-trace/internal/inventorysuccessor/sourcecontinuation"
	"lsp-trace/internal/publication"
)

const actualReconcileAdmission = "/Users/schwa/dev/disposable-rss-policy-efP8RV/actual-admission-evidence.CmSo8Ysk/admission.json"
const actualReconcileReadiness = "reviewed-eight-adapter-hashes-and-v4-contract"

type actualReconcileSnapshot struct {
	head          durableInventoryHead
	raw, stateRaw []byte
	state         durableInventoryState
	task          DurableTask
	rows          []actualAdmissionRoot
	manifests     map[string]sc.RetainedWorkspaceRootManifestV3
}

func actualReconcileAlternates(h durableInventoryHead) bool {
	return h.ReviewGate != nil || h.FolderPrep != nil || h.MixedDescribe != nil || h.OrdinaryReader != nil || h.Candidate != nil || h.NativePrep != nil || h.TwoRange != nil || h.MixedAdmission != nil || h.RetainedInput != nil || h.Acquisition != nil || h.Creation != nil || h.Enumeration != nil || h.Native != nil || h.Selected != nil || h.Checkpoint != nil || h.Closure != nil || h.PreparedPeer != nil || h.PreparedAudit != nil || h.TerminalReceipt != nil || h.TerminalHandoff != nil || h.ProposalTaskID != "" || h.ReviewActivationSpent != 0 || h.Linux != nil || h.FirstFolderLink != nil
}

// Only verified, nonreserving metadata reads; never source acquisition or a
// semantic submission. Root matching is by NodeID, not historical array order.
func actualReconcileInspect(ctx context.Context, s DurableStore, v4 bool, expectedHead string) (x actualReconcileSnapshot, err error) {
	x.head, x.raw, err = s.headContext(ctx, actualAdmissionRun)
	if err != nil {
		return x, err
	}
	h := x.head
	if expectedHead != "" && actualAdmissionSHA(x.raw) != expectedHead {
		return x, fmt.Errorf("head differs from admission before task dispatch")
	}
	if h.RunID != actualAdmissionRun || h.Schema != discoveryInventoryHeadVersion || h.RecordsVersion != RecordsVersionV1 || h.Status != "READY" || h.Phase != "Describe" || h.Sequence != 1 || h.CompletionCursor != 0 || h.ClaimedRecord != nil || !h.observationalSemantic() || h.Completion.OrdinaryV1Review != nil || actualReconcileAlternates(h) {
		return x, fmt.Errorf("ineligible head or review prebinding")
	}
	if v4 {
		if h.RetainedDescribeRevision == nil || h.RetainedDescribeRevision.Stage != "FINAL" {
			return x, fmt.Errorf("V4 revision absent or incomplete")
		}
	} else if h.RetainedDescribeRevision != nil {
		return x, fmt.Errorf("existing revision")
	}
	if h.Completion.Limits.MaxSemanticBytes != 2048 || h.Completion.Limits.MaxAdapterBytes != 4096 {
		return x, fmt.Errorf("response limits changed")
	}
	x.task, err = s.Task(ctx, actualAdmissionRun, "")
	if err != nil {
		return x, err
	}
	selector := ""
	if v4 {
		selector = dr.RetainedDescribeContractV4
	}
	if x.task.Status != "PENDING" || x.task.TaskID != h.TaskID || x.task.RunID != actualAdmissionRun || x.task.Phase != "Describe" || x.task.Sequence != 1 || x.task.Actor != h.Actor || x.task.Role != "interpreter" || x.task.Contract.RetainedDescribeContract != selector {
		return x, fmt.Errorf("current task or contract mismatch")
	}
	if err = s.accepted(h); err != nil {
		return x, err
	}
	x.stateRaw, err = publication.ReadObject(s.Root, "inventory-state-", h.State)
	if err != nil {
		return x, err
	}
	x.state, err = s.recordSnapshot(ctx, h)
	if err != nil {
		return x, err
	}
	v := x.state
	if v.RunID != actualAdmissionRun || v.RecordsVersion != RecordsVersionV1 || v.Cursor != 0 || len(v.Prepared) != 8 || len(v.Completed) != 0 || len(v.Descriptions) != 0 || len(v.PreparedAdmissions) != 0 || v.Report.SuccessfulDescriptions != 0 || len(v.Report.Census) != 8 || len(v.Report.Dispositions) != 8 || len(h.Completion.Inputs) != 8 || v.Report.Authority != 0 || v.Report.Accepted {
		return x, fmt.Errorf("record progress or authority mismatch")
	}
	if !v.Policy.ReviewMode.Valid() || v.Interpreter == "" || v.Interpreter != h.Actor || v.Policy.Reviewer != v.Reviewer || v.Reviewer == "" || (!v.Policy.ReviewMode.AllowsSameActor() && v.Interpreter == v.Reviewer) {
		return x, fmt.Errorf("actor/reviewer policy mismatch")
	}
	work, e := s.Work(ctx, actualAdmissionRun)
	if e != nil {
		return x, e
	}
	if len(work.Records) != 8 || work.Task.TaskID != h.TaskID || work.Task.Status != "PENDING" {
		return x, fmt.Errorf("work identity changed")
	}
	x.manifests = map[string]sc.RetainedWorkspaceRootManifestV3{}
	leads := map[string]bool{}
	indices := map[int]bool{}
	bindings := map[census.MixedRootRef]bool{}
	var common sc.RetainedWorkspaceRootManifestV3
	var pins dw.HostPinsV2
	for _, r := range work.Records {
		if r.Index < 0 || r.Index >= 8 || indices[r.Index] || leads[r.LeadID] || r.Status != "PENDING" || r.Description != nil || !r.Binding.valid() || r.Binding != recordBinding(v, r.Index) || r.LeadID != r.Binding.LeadID || v.Report.Dispositions[r.Index].Status != "PREPARED" {
			return x, fmt.Errorf("record binding mismatch")
		}
		packet, e := s.RecordPacket(ctx, r.Binding)
		if e != nil {
			return x, e
		}
		var m sc.RetainedWorkspaceRootManifestV3
		if v4 {
			m, e = sc.ParseRetainedWorkspaceReferenceEvidenceV4(packet.Evidence, actualAdmissionRun, r.LeadID)
		} else {
			m, e = sc.ParseRetainedWorkspaceReferenceEvidenceV3(packet.Evidence, actualAdmissionRun, r.LeadID)
		}
		if e != nil {
			return x, e
		}
		name, known := actualAdmissionExpectedRoots[m.Root.NodeID]
		_, duplicate := x.manifests[m.Root.NodeID]
		if !known || duplicate || bindings[m.Root.Projection.Root] || m.RootIndex != r.Index || m.SealDigest != actualAdmissionCapture || m.Completeness != "UNKNOWN" || m.Absence != "PROHIBITED" || m.SourceCeiling != "ANALYZED_VERSION_UNVERIFIED" {
			return x, fmt.Errorf("root/capture bijection or qualification mismatch")
		}
		var meta struct {
			Interpreter string
			Host        dw.ResponseHostV2
			Limits      dw.SuppliedResponseLimits
		}
		if e = json.Unmarshal(packet.Evidence, &meta); e != nil {
			return x, e
		}
		if meta.Interpreter != v.Interpreter || meta.Limits != h.Completion.Limits {
			return x, fmt.Errorf("evidence actor/limits mismatch")
		}
		core := meta.Host.Pins
		core.PromptSHA256 = ""
		if len(x.rows) == 0 {
			common = m
			pins = core
		} else if m.Seal != common.Seal || m.GlobalPartition != common.GlobalPartition || m.SharedContext != common.SharedContext || m.SharedIndex != common.SharedIndex || pins != core {
			return x, fmt.Errorf("shared backing or host declarations mismatch")
		}
		leads[r.LeadID] = true
		indices[r.Index] = true
		bindings[m.Root.Projection.Root] = true
		x.manifests[m.Root.NodeID] = m
		x.rows = append(x.rows, actualAdmissionRoot{m.Root.NodeID, name, m.Root.Projection.Root, r.Binding, v.Prepared[r.Index], m.RootIndex, meta.Host.Pins, meta.Interpreter, m.SealDigest, m.GroupingDigest, m.SourceCeiling, m.Completeness, m.Absence})
	}
	_, end, e := s.headContext(ctx, actualAdmissionRun)
	if e != nil {
		return x, e
	}
	if !bytes.Equal(x.raw, end) {
		return x, fmt.Errorf("head changed during nonreserving inspection")
	}
	return x, nil
}

func actualReconcileView(x actualReconcileSnapshot) map[string]any {
	h := x.head
	return map[string]any{"TaskID": h.TaskID, "PreviousTaskID": h.PreviousTaskID, "TaskStatus": x.task.Status, "Phase": h.Phase, "Sequence": h.Sequence, "HeadStatus": h.Status, "Contract": x.task.Contract.RetainedDescribeContract,
		"Head": actualAdmissionObject{true, len(x.raw), actualAdmissionSHA(x.raw), h.State}, "State": actualAdmissionObject{true, len(x.stateRaw), actualAdmissionSHA(x.stateRaw), h.State},
		"Timing":           map[string]int64{"Issued": h.Issued, "TaskIssuedNS": h.TaskIssuedNS, "Deadline": h.Deadline, "RunDeadline": h.RunDeadline, "Window": h.Window, "SemanticNS": h.SemanticNS, "AcceptanceDeadline": h.AcceptanceDeadline},
		"Accounting":       map[string]uint64{"Used": h.Used, "Work": h.Work, "Packets": h.Packets, "DeliverySpent": h.DeliverySpent, "PreparationUsed": h.Completion.PreparationUsed, "PreparationPackets": h.Completion.PreparationPackets, "SuccessorReserve": h.SuccessorReserve, "SuccessorPackets": h.SuccessorPackets},
		"CompletionCursor": h.CompletionCursor, "StateCursor": x.state.Cursor, "Prepared": len(x.state.Prepared), "Completed": len(x.state.Completed), "Descriptions": len(x.state.Descriptions), "Interpreter": x.state.Interpreter, "Reviewer": x.state.Reviewer, "ReviewMode": x.state.Policy.ReviewMode, "PolicySHA256": actualAdmissionJSONHash(x.state.Policy), "OrdinaryV1Review": h.Completion.OrdinaryV1Review, "Limits": h.Completion.Limits, "Roots": x.rows}
}

// These helpers are used only for the fixed admission artifact and external
// evidence directory, never for the owner path or owner-managed objects.
func actualReconcilePrivate(path string, dir bool) error {
	info, e := os.Lstat(path)
	if e != nil {
		return e
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	mode := os.FileMode(0600)
	if dir {
		mode = 0700
	}
	if !ok || stat.Uid != uint32(os.Getuid()) || info.Mode().Perm() != mode || info.IsDir() != dir || (!dir && !info.Mode().IsRegular()) {
		return fmt.Errorf("private external custody mismatch")
	}
	real, e := filepath.EvalSymlinks(path)
	if e != nil || real != path {
		return fmt.Errorf("external symlink/canonical path mismatch")
	}
	return nil
}
func actualReconcileWrite(path string, raw []byte) error {
	f, e := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if e != nil {
		return e
	}
	_, e = f.Write(raw)
	if e == nil {
		e = f.Sync()
	}
	ce := f.Close()
	if e != nil {
		return e
	}
	return ce
}
func actualReconcileSyncDir(path string) error {
	f, e := os.Open(path)
	if e != nil {
		return e
	}
	e = f.Sync()
	ce := f.Close()
	if e != nil {
		return e
	}
	return ce
}
func actualReconcileEmit(dir string, r map[string]any) error {
	raw, e := json.MarshalIndent(r, "", "  ")
	if e != nil {
		return e
	}
	if len(raw) > 65536 {
		return fmt.Errorf("operation report exceeds 64KiB")
	}
	raw = append(raw, '\n')
	tmp := filepath.Join(dir, "operation.json.tmp")
	if e = actualReconcileWrite(tmp, raw); e != nil {
		return e
	}
	if e = os.Link(tmp, filepath.Join(dir, "operation.json")); e != nil {
		return e
	}
	if e = actualReconcileSyncDir(dir); e != nil {
		return e
	}
	return os.Remove(tmp)
}

// Exactly one mutation call site. This is not a workflow driver. Missing opt-in
// skips; an error never authorizes a retry, rollback, rebase or a fresh owner.
func TestRetainedDescribeV4ActualReconcileOnce(t *testing.T) {
	action := os.Getenv("LSP_TRACE_ACTUAL_RECONCILE_ACTION")
	if action == "" {
		t.Skip("actual one-shot reconciliation not opted in")
	}
	if action != "reconcile-once:"+actualAdmissionRun {
		t.Fatal("exact reconcile-once action required")
	}
	expectedTask := os.Getenv("LSP_TRACE_ACTUAL_RECONCILE_EXPECTED_TASK")
	expectedHead := os.Getenv("LSP_TRACE_ACTUAL_RECONCILE_EXPECTED_HEAD_SHA256")
	admissionSHA := os.Getenv("LSP_TRACE_ACTUAL_RECONCILE_ADMISSION_SHA256")
	if !validDurableID(expectedTask) {
		t.Fatal("explicit expected task required")
	}
	for _, v := range []string{expectedHead, admissionSHA} {
		if b, e := hex.DecodeString(v); e != nil || len(b) != 32 {
			t.Fatal("explicit SHA256 pins required")
		}
	}
	if os.Getenv("LSP_TRACE_ACTUAL_RECONCILE_READINESS") != actualReconcileReadiness {
		t.Fatal("parent must first review all eight adapter hashes and V4 semantic-contract readiness")
	}
	dir := os.Getenv("LSP_TRACE_ACTUAL_RECONCILE_EVIDENCE_DIR")
	if filepath.Dir(dir) != "/Users/schwa/dev/disposable-rss-policy-efP8RV" || !strings.HasPrefix(filepath.Base(dir), "actual-reconcile-evidence.") || filepath.Clean(dir) != dir {
		t.Fatal("fresh external actual-reconcile-evidence.* directory required")
	}
	if e := actualReconcilePrivate(dir, true); e != nil {
		t.Fatal("external evidence custody invalid")
	}
	directory, e := os.Open(dir)
	if e != nil {
		t.Fatal("external evidence directory unavailable")
	}
	entries, readErr := directory.ReadDir(1)
	closeErr := directory.Close()
	if readErr != io.EOF || len(entries) != 0 || closeErr != nil {
		t.Fatal("no replay: external evidence directory must be empty")
	}
	started := time.Now()
	invoked, verified := false, false
	var root *publication.Root
	var s DurableStore
	failures := []actualAdmissionFailure{}
	report := map[string]any{"Version": "lsp-trace.test-only-reconcile-once.v1", "Owner": actualAdmissionOwner, "RunID": actualAdmissionRun, "Action": action, "AdmissionPath": actualReconcileAdmission, "AdmissionSHA256": admissionSHA, "ExpectedTaskID": expectedTask, "ExpectedHeadSHA256": expectedHead, "Authority": 0, "Accepted": false, "Completeness": "UNKNOWN", "Absence": "PROHIBITED", "IdentityAssurance": "ACTORS_AND_HOST_PINS_ARE_FROZEN_DECLARATIONS_NOT_AUTHENTICATED_IDENTITIES", "ReadinessAttestation": actualReconcileReadiness, "Assumptions": []string{"Parent actually reviewed eight adapter hashes and V4 semantic readiness; this runner does not inspect answers or independently prove that review.", "Parent serializes owner operations. Final head SHA verification is not atomically bound to the existing API's expected-task argument."}, "AttemptMarkerSynced": false}
	fail := func(stage, code string, e error) {
		kind := ""
		if e != nil {
			kind = fmt.Sprintf("%T", e)
		}
		failures = append(failures, actualAdmissionFailure{stage, code, kind})
	}
	// Reserve the external attempt before owner access, so a competing invocation
	// cannot publish a misleading refusal report into this attempt's directory.
	// The marker alone never proves invocation: crashes require parent disposition.
	marker, _ := json.Marshal(map[string]any{"Action": action, "Owner": actualAdmissionOwner, "RunID": actualAdmissionRun, "ExpectedTaskID": expectedTask, "ExpectedHeadSHA256": expectedHead, "AdmissionSHA256": admissionSHA, "InvocationMayFollow": true})
	if e := actualReconcileWrite(filepath.Join(dir, "action.started"), marker); e != nil {
		t.Fatal("exclusive attempt marker failed; owner not opened, no invocation")
	}
	if e := actualReconcileSyncDir(dir); e != nil {
		t.Fatal("attempt directory sync failed; owner not opened, no invocation")
	}
	report["AttemptMarkerSynced"] = true
	defer func() {
		if p := recover(); p != nil {
			report["PanicType"] = fmt.Sprintf("%T", p)
			fail("panic", "unexpected_panic_no_retry", nil)
		}
		if root != nil {
			if !verified {
				ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				h, raw, e := s.headContext(ctx, actualAdmissionRun)
				diag := map[string]any{"HeadObserved": e == nil}
				if e != nil {
					diag["ErrorType"] = fmt.Sprintf("%T", e)
				} else {
					diag["HeadSHA256"] = actualAdmissionSHA(raw)
					diag["TaskID"] = h.TaskID
					diag["HeadStatus"] = h.Status
					diag["Phase"] = h.Phase
					diag["Sequence"] = h.Sequence
					diag["State"] = h.State
					diag["Used"] = h.Used
					diag["Work"] = h.Work
					diag["Packets"] = h.Packets
					diag["OrdinaryV1Review"] = h.Completion.OrdinaryV1Review
					diag["AlternateHandlerPresent"] = actualReconcileAlternates(h)
					if h.RetainedDescribeRevision != nil {
						diag["RevisionStage"] = h.RetainedDescribeRevision.Stage
					}
					if !actualReconcileAlternates(h) && h.Completion.OrdinaryV1Review == nil {
						task, e := s.Task(ctx, actualAdmissionRun, "")
						if e == nil {
							diag["TaskStatus"] = task.Status
						} else {
							diag["TaskErrorType"] = fmt.Sprintf("%T", e)
						}
					}
				}
				cancel()
				report["FailureObservation"] = diag // Observation is not permission to replay.
			}
			if e := root.Close(); e != nil {
				fail("close", "owner_handle_close_failed", e)
			} else {
				report["OwnerClosed"] = true
			}
		}
		outcome := "PRECONDITION_REFUSED_NOT_INVOKED"
		if invoked {
			outcome = "FAILED_OR_AMBIGUOUS_POSSIBLY_SPENT"
			if verified && len(failures) == 0 {
				outcome = "RECONCILED_VERIFIED"
			}
		}
		report["Outcome"] = outcome
		report["MutationInvoked"] = invoked
		report["VerifiedSuccess"] = verified && len(failures) == 0
		report["Failures"] = failures
		report["ElapsedNS"] = time.Since(started).Nanoseconds()
		if e := actualReconcileEmit(dir, report); e != nil {
			t.Errorf("operation report emission failed (%T); preserve marker, no retry", e)
		}
		t.Logf("OPERATION_REPORT %s outcome=%s invoked=%t elapsed=%s; no automatic continuation", filepath.Join(dir, "operation.json"), outcome, invoked, time.Since(started))
		if outcome != "RECONCILED_VERIFIED" {
			t.Error("one-shot reconciliation refused, failed or ambiguous; no replay")
		}
	}()
	if e := actualReconcilePrivate(actualReconcileAdmission, false); e != nil {
		fail("admission", "private_admission_artifact_unavailable", e)
		return
	}
	info, e := os.Stat(actualReconcileAdmission)
	if e != nil || info.Size() < 1 || info.Size() > 65536 {
		fail("admission", "admission_size_outside_bound", e)
		return
	}
	raw, e := os.ReadFile(actualReconcileAdmission)
	if e != nil {
		fail("admission", "admission_read_failed", e)
		return
	}
	if actualAdmissionSHA(raw) != admissionSHA {
		fail("admission", "admission_digest_mismatch", nil)
		return
	}
	var admitted actualAdmissionReport
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	dec.UseNumber()
	if e = dec.Decode(&admitted); e != nil {
		fail("admission", "admission_decode_failed", e)
		return
	}
	if e = dec.Decode(new(any)); e != io.EOF {
		fail("admission", "admission_trailing_content", e)
		return
	}
	if admitted.Version != "lsp-trace.test-only-actual-admission.v1" || !admitted.EligibleObserved || !admitted.OwnerClosed || !admitted.AcceptedReceiptVerified || !admitted.HeadBytesEqual || !admitted.StateBytesEqual || !admitted.ReviewPrebindingHeadChecked || admitted.Owner != actualAdmissionOwner || admitted.RunID != actualAdmissionRun || admitted.OrdinaryV1Review != nil || len(admitted.AlternateHandlers) != 0 || len(admitted.Failures) != 0 || !admitted.HeadAfter.Observed || !admitted.StateAfter.Observed || admitted.HeadBefore != admitted.HeadAfter || admitted.StateBefore != admitted.StateAfter || admitted.HeadAfter.SHA256 != expectedHead || admitted.HeadAfter.Reference != admitted.StateAfter.Reference || admitted.Task["Status"] != "PENDING" || admitted.Task["Phase"] != "Describe" || admitted.Head["TaskID"] != expectedTask || admitted.Task["TaskID"] != expectedTask || len(admitted.Roots) != 8 {
		fail("admission", "admission_identity_or_eligibility_mismatch", nil)
		return
	}
	admittedRoots := map[string]actualAdmissionRoot{}
	for _, r := range admitted.Roots {
		if _, exists := admittedRoots[r.NodeID]; exists {
			fail("admission", "duplicate_admitted_root", nil)
			return
		}
		admittedRoots[r.NodeID] = r
	}
	root, e = publication.OpenRoot(actualAdmissionOwner)
	if e != nil {
		fail("open", "existing_owner_open_failed", e)
		return
	}
	s = DurableStore{Root: root, Directory: actualAdmissionOwner}
	preCtx, cancelPre := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancelPre()
	before, e := actualReconcileInspect(preCtx, s, false, expectedHead)
	if e != nil {
		fail("precheck", "fresh_v3_eligibility_failed", e)
		return
	}
	report["Before"] = actualReconcileView(before)
	if before.head.TaskID != expectedTask || actualAdmissionSHA(before.raw) != expectedHead || len(before.raw) != admitted.HeadAfter.Bytes || before.head.State != admitted.StateAfter.Reference || actualAdmissionSHA(before.stateRaw) != admitted.StateAfter.SHA256 || len(before.stateRaw) != admitted.StateAfter.Bytes || actualAdmissionJSONHash(before.state.Policy) != admitted.State["PolicySHA256"] {
		fail("precheck", "current_head_state_task_or_policy_differs_from_admission", nil)
		return
	}
	for _, r := range before.rows {
		if !reflect.DeepEqual(r, admittedRoots[r.NodeID]) {
			fail("precheck", "current_root_binding_differs_from_admission", nil)
			return
		}
	}
	// Recheck exact head bytes immediately before the one allowed invocation.
	_, checked, e := s.headContext(preCtx, actualAdmissionRun)
	cancelPre()
	if e != nil || !bytes.Equal(checked, before.raw) {
		fail("precall", "head_changed_before_invocation", e)
		return
	}
	mutationCtx, cancelMutation := context.WithTimeout(context.Background(), 30*time.Second)
	invoked = true
	mutationStart := time.Now()
	successor, e := s.ReconcileRetainedWorkspaceDescribeV4(mutationCtx, actualAdmissionRun, expectedTask)
	cancelMutation()
	report["MutationElapsedNS"] = time.Since(mutationStart).Nanoseconds()
	if e != nil {
		report["MutationDeadlineExceeded"] = errors.Is(e, context.DeadlineExceeded)
		fail("mutation", "reconciliation_error_claim_outcome_not_assumed", e)
		return
	}
	report["ReturnedTaskID"] = successor.TaskID
	postCtx, cancelPost := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancelPost()
	after, e := actualReconcileInspect(postCtx, s, true, "")
	if e != nil {
		fail("postcheck", "successor_observation_failed", e)
		return
	}
	report["After"] = actualReconcileView(after)
	if successor.TaskID != after.head.TaskID || successor.Status != "PENDING" || successor.Contract.RetainedDescribeContract != dr.RetainedDescribeContractV4 || after.head.TaskID == before.head.TaskID || after.head.PreviousTaskID != before.head.TaskID || after.head.State == before.head.State || after.head.Input == before.head.Input || after.head.Delivery.Next != 0 || after.head.Used <= before.head.Used || after.head.Used > ^uint64(0)/32 || after.head.Work != 32*after.head.Used || after.head.Packets <= before.head.Packets {
		fail("postcheck", "successor_identity_or_cumulative_accounting_failed", nil)
		return
	}
	// Only these changes are permitted. All other head fields, including every
	// persisted time, cursor, preparation reservation and delivery spend, are exact.
	normalized := after.head
	normalized.RetainedDescribeRevision = before.head.RetainedDescribeRevision
	normalized.TaskID = before.head.TaskID
	normalized.PreviousTaskID = before.head.PreviousTaskID
	normalized.State = before.head.State
	normalized.Input = before.head.Input
	normalized.Acceptance = before.head.Acceptance
	normalized.Delivery = before.head.Delivery
	normalized.Used, normalized.Work, normalized.Packets = before.head.Used, before.head.Work, before.head.Packets
	normalized.Completion.Inputs = before.head.Completion.Inputs
	normalized.Completion.Payloads = before.head.Completion.Payloads
	stateNormalized := after.state
	stateNormalized.Prepared = before.state.Prepared
	if !reflect.DeepEqual(normalized, before.head) || !reflect.DeepEqual(stateNormalized, before.state) {
		fail("postcheck", "persisted_progress_timing_history_or_policy_changed", nil)
		return
	}
	for _, r := range after.rows {
		if !reflect.DeepEqual(after.manifests[r.NodeID], before.manifests[r.NodeID]) {
			fail("postcheck", "immutable_backing_manifest_changed", nil)
			return
		}
		old := admittedRoots[r.NodeID]
		pins := r.HostPins
		pins.PromptSHA256 = ""
		oldPins := old.HostPins
		oldPins.PromptSHA256 = ""
		if r.CurrentBinding.LeadID != old.CurrentBinding.LeadID || r.CurrentBinding.Index != old.CurrentBinding.Index || r.Interpreter != old.Interpreter || pins != oldPins {
			fail("postcheck", "root_actor_or_base_host_declaration_changed", nil)
			return
		}
	}
	preserved, e := publication.ReadObject(root, "inventory-state-", before.head.State)
	if e != nil || !bytes.Equal(preserved, before.stateRaw) {
		fail("postcheck", "predecessor_state_not_preserved", e)
		return
	}
	if e = s.accepted(before.head); e != nil {
		fail("postcheck", "historical_receipt_not_preserved", e)
		return
	}
	_, finalRaw, e := s.headContext(postCtx, actualAdmissionRun)
	if e != nil || !bytes.Equal(finalRaw, after.raw) {
		fail("postcheck", "successor_head_changed_during_verification", e)
		return
	}
	verified = true // Contract replacement only: no descriptions, grouping or review.
}
