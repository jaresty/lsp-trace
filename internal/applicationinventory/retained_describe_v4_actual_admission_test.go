//go:build darwin || linux

package applicationinventory

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	census "lsp-trace/internal/censusacquisition"
	dw "lsp-trace/internal/describeworker"
	sc "lsp-trace/internal/inventorysuccessor/sourcecontinuation"
	"lsp-trace/internal/publication"
)

const actualAdmissionOwner = "/Users/schwa/dev/disposable-rss-policy-efP8RV/reference-v3-continuation.PJ86i3mK/actual-owner/fresh-store"
const actualAdmissionRun = "3af27a90a034afc10d8ab53db38c2a4274b6273e733e00a11747278b01fb22a3"
const actualAdmissionOptIn = "inspect-only:" + actualAdmissionRun
const actualAdmissionCapture = "sha256:c2fe8b0131bc38a3c916410ed68b3361c01d553d00dd70bc3d131c76f835eb25"

// Only NodeIDs/names are pinned from answer-root-map.json. Historical task and
// record bindings are NOT authority. No semantic answer is read by this test.
var actualAdmissionExpectedRoots = map[string]string{
	"sha256:9bd22f0d29b4edd8df9ef7d11069e91ae7b7936480f34f6eaf98a5598f2b196c": "runFilter",
	"sha256:812d766ccc7dc94e1b6d4ae6575320a9a8acd68997cea4674c5c410f6f94b3ed": "projectSeedInspection",
	"sha256:1d0cf13eabf8f78d0015772e7eb57e48c0647d403ce7464ee9c254e16067b518": "projectAllSeedInspection",
	"sha256:530502087b0dbfbd52ea75a6e5958a8aa0d56999c7d7b62ce31e36650a30cb66": "validateAllSeedAccounting",
	"sha256:88d8fab375ba1201b8492565ec1f75476878950eb1f939203f6db71752a51efd": "runInspect",
	"sha256:d5e9151852740f41044de57bba973975bd587b76c845fd26ef1a347b94cb5091": "loadInspectArtifact",
	"sha256:1351f90081f092f2b0ed391f6c12101d9024136b9dd5c15c5fca546a30ea0fc3": "loadInspectArtifactWithCustody",
	"sha256:99b166db0c2d845b8a21298431b7d00868ae15d4c7ce4a16b39e8e1f9f27974d": "runRender",
}

type actualAdmissionObject struct {
	Observed  bool
	Bytes     int
	SHA256    string
	Reference publication.StoredObject
}
type actualAdmissionFailure struct{ Stage, Code, ErrorType string }
type actualAdmissionRoot struct {
	NodeID, ExpectedName                                                          string
	Root                                                                          census.MixedRootRef
	CurrentBinding                                                                RecordBinding
	Input                                                                         publication.StoredObject
	RootIndex                                                                     int
	HostPins                                                                      dw.HostPinsV2
	Interpreter, SealDigest, GroupingDigest, SourceCeiling, Completeness, Absence string
}
type actualAdmissionReport struct {
	Version, Owner, RunID, HistoricalTaskProvenanceOnly, Authority, IdentityAssurance, LastCompletedStage string
	EligibleObserved, OwnerOpened, OwnerClosed, AcceptedReceiptVerified, HeadBytesEqual, StateBytesEqual  bool
	RawHeadExported                                                                                       bool
	HeadBefore, HeadAfter, StateBefore, StateAfter                                                        actualAdmissionObject
	Head, Task, State                                                                                     map[string]any
	OrdinaryV1Review                                                                                      *fixtureReviewBinding // Explicit null when observed absent; never omit a present binding.
	ReviewPrebindingHeadChecked                                                                           bool
	AlternateHandlers                                                                                     []string
	Roots                                                                                                 []actualAdmissionRoot
	Failures                                                                                              []actualAdmissionFailure
	ElapsedNS                                                                                             int64
}

func actualAdmissionSHA(raw []byte) string { return fmt.Sprintf("%x", sha256.Sum256(raw)) }
func actualAdmissionJSONHash(v any) string { raw, _ := json.Marshal(v); return actualAdmissionSHA(raw) }

// All OS writes are restricted to a caller-created, private external evidence
// directory. The fixed owner directory is never passed to these helpers.
func actualAdmissionEvidence(t *testing.T) string {
	t.Helper()
	d := os.Getenv("LSP_TRACE_ACTUAL_ADMISSION_EVIDENCE_DIR")
	if filepath.Dir(d) != "/Users/schwa/dev/disposable-rss-policy-efP8RV" || !strings.HasPrefix(filepath.Base(d), "actual-admission-evidence.") || filepath.Clean(d) != d {
		t.Fatal("fresh external actual-admission-evidence.* directory required")
	}
	info, e := os.Lstat(d)
	if e != nil {
		t.Fatal("external evidence directory unavailable")
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok || stat.Uid != uint32(os.Getuid()) || !info.IsDir() || info.Mode().Perm() != 0700 {
		t.Fatal("external evidence directory must be owned/private 0700")
	}
	real, e := filepath.EvalSymlinks(d)
	if e != nil || real != d {
		t.Fatal("external evidence directory must be canonical, without symlinks")
	}
	if _, e = os.Lstat(filepath.Join(d, "admission.json")); !os.IsNotExist(e) {
		t.Fatal("no replay: admission output exists or cannot be checked")
	}
	f, e := os.OpenFile(filepath.Join(d, "admission.started"), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if e != nil {
		t.Fatal("no replay: prior admission attempt or evidence reservation failed")
	}
	_, writeErr := f.WriteString("INSPECTION_ONLY;NO_TRANSITION_AUTHORITY\n")
	syncErr := f.Sync()
	closeErr := f.Close()
	if writeErr != nil || syncErr != nil || closeErr != nil {
		t.Fatal("external evidence reservation incomplete; do not retry this directory")
	}
	return d
}
func actualAdmissionEmit(dir string, r actualAdmissionReport) error {
	raw, e := json.MarshalIndent(r, "", "  ")
	if e != nil {
		return e
	}
	if len(raw) > 65536 {
		return fmt.Errorf("sanitized admission report exceeds 64KiB")
	}
	raw = append(raw, '\n')
	tmp := filepath.Join(dir, "admission.json.tmp")
	f, e := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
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
	if ce != nil {
		return ce
	}
	// Same-directory hard-link publication is atomic and cannot overwrite a report.
	if e = os.Link(tmp, filepath.Join(dir, "admission.json")); e != nil {
		return e
	}
	return os.Remove(tmp)
}

// No transition capability is returned. Parent must independently inspect this
// source before invocation and revalidate current authority before any later
// irreversible action. This test neither claims nor renews any owner receipt.
func TestRetainedDescribeV4ActualAdmission(t *testing.T) {
	opt := os.Getenv("LSP_TRACE_ACTUAL_ADMISSION_INSPECT")
	if opt == "" {
		t.Skip("actual admission inspection not explicitly authorized")
	}
	if opt != actualAdmissionOptIn {
		t.Fatal("exact inspection-only opt-in required")
	}
	evidence := actualAdmissionEvidence(t)
	started := time.Now()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	report := actualAdmissionReport{
		Version: "lsp-trace.test-only-actual-admission.v1", Owner: actualAdmissionOwner, RunID: actualAdmissionRun,
		HistoricalTaskProvenanceOnly: "88255628078d7e76b8cbb9a8fc482b13fc6db0de9b3ce0422c0a0118a25e656a",
		Authority:                    "READ_ONLY_OBSERVATION_NOT_TRANSITION_AUTHORITY;REVALIDATE_BEFORE_CLAIM",
		IdentityAssurance:            "ACTORS_AND_HOST_PINS_ARE_FROZEN_DECLARATIONS_NOT_AUTHENTICATED_IDENTITIES",
		LastCompletedStage:           "external-evidence-reserved", Roots: []actualAdmissionRoot{}, Failures: []actualAdmissionFailure{}, AlternateHandlers: []string{},
	}
	fail := func(stage, code string, e error) {
		kind := ""
		if e != nil {
			kind = fmt.Sprintf("%T", e)
		}
		report.Failures = append(report.Failures, actualAdmissionFailure{stage, code, kind})
	}
	var root *publication.Root
	var s DurableStore
	var before, stateBefore []byte
	var stateRef publication.StoredObject
	// Preserve exact checked bytes in memory; export only digests/counts and
	// allow-listed metadata, never raw prompts, source, credentials or raw heads.
	defer func() {
		if root != nil {
			if len(before) > 0 {
				afterHead, after, e := s.headContext(ctx, actualAdmissionRun)
				if e != nil {
					fail("after", "checked_head_unavailable", e)
				} else {
					report.HeadAfter = actualAdmissionObject{Observed: true, Bytes: len(after), SHA256: actualAdmissionSHA(after), Reference: afterHead.State}
					report.HeadBytesEqual = bytes.Equal(before, after)
					if !report.HeadBytesEqual {
						fail("after", "owner_head_changed_including_accounting", nil)
					}
					if report.HeadBytesEqual && len(stateBefore) > 0 {
						raw, e := publication.ReadObject(root, "inventory-state-", stateRef)
						if e != nil {
							fail("after", "referenced_state_unavailable", e)
						} else {
							report.StateAfter = actualAdmissionObject{true, len(raw), actualAdmissionSHA(raw), stateRef}
							report.StateBytesEqual = bytes.Equal(stateBefore, raw)
							if !report.StateBytesEqual {
								fail("after", "referenced_state_changed", nil)
							}
						}
					}
				}
			}
			if e := root.Close(); e != nil {
				fail("close", "owner_handle_close_failed", e)
			} else {
				report.OwnerClosed = true
			}
		}
		report.ElapsedNS = time.Since(started).Nanoseconds()
		report.EligibleObserved = len(report.Failures) == 0 && len(report.Roots) == 8 && report.HeadBytesEqual && report.StateBytesEqual && report.AcceptedReceiptVerified && report.OwnerClosed
		if e := actualAdmissionEmit(evidence, report); e != nil {
			t.Errorf("external admission report emission failed (%T); no replay", e)
		}
		t.Logf("ADMISSION_REPORT %s eligible_observed=%t failure_count=%d elapsed=%s; no transition authority", filepath.Join(evidence, "admission.json"), report.EligibleObserved, len(report.Failures), time.Since(started))
		if !report.EligibleObserved {
			t.Error("admission refused or incomplete; inspect sanitized report; no new owner and no retry")
		}
	}()
	var e error
	root, e = publication.OpenRoot(actualAdmissionOwner)
	if e != nil {
		fail("open", "existing_owner_open_failed", e)
		return
	}
	report.OwnerOpened = true
	s = DurableStore{Root: root, Directory: actualAdmissionOwner}
	h, raw, e := s.headContext(ctx, actualAdmissionRun)
	report.OrdinaryV1Review = h.Completion.OrdinaryV1Review
	if e != nil {
		fail("head", "checked_head_rejected", e)
		return
	}
	before = raw
	stateRef = h.State
	report.ReviewPrebindingHeadChecked = true
	report.HeadBefore = actualAdmissionObject{true, len(raw), actualAdmissionSHA(raw), h.State}
	report.Head = map[string]any{
		"Schema": h.Schema, "RunID": h.RunID, "TaskID": h.TaskID, "PreviousTaskID": h.PreviousTaskID, "Phase": h.Phase, "Status": h.Status, "Role": h.Role, "Actor": h.Actor, "Sequence": h.Sequence, "RecordsVersion": h.RecordsVersion, "CompletionCursor": h.CompletionCursor,
		"RevisionPresent": h.RetainedDescribeRevision != nil, "ClaimedRecord": h.ClaimedRecord, "ObservationalAccounting": h.observationalSemantic(), "Limits": h.Completion.Limits,
		"Timing":         map[string]int64{"Issued": h.Issued, "TaskIssuedNS": h.TaskIssuedNS, "RunDeadline": h.RunDeadline, "Deadline": h.Deadline, "Window": h.Window, "SemanticNS": h.SemanticNS, "AcceptanceDeadline": h.AcceptanceDeadline},
		"Accounting":     map[string]uint64{"Used": h.Used, "Work": h.Work, "Packets": h.Packets, "Limit": h.Limit, "OutputBytes": h.OutputBytes, "DeliverySpent": h.DeliverySpent, "SuccessorReserve": h.SuccessorReserve, "SuccessorPackets": h.SuccessorPackets, "PreparationUsed": h.Completion.PreparationUsed, "PreparationPackets": h.Completion.PreparationPackets},
		"DeliverySHA256": actualAdmissionJSONHash(h.Delivery), "CompletionPlanSHA256": actualAdmissionJSONHash(h.Completion), "SemanticPolicySHA256": actualAdmissionJSONHash(h.SemanticPolicy), "PromptSHA256": actualAdmissionSHA([]byte(h.Prompt)), "Input": h.Input, "State": h.State, "Acceptance": h.Acceptance,
	}
	for _, a := range []struct {
		name    string
		present bool
	}{
		{"ReviewGate", h.ReviewGate != nil}, {"FolderPrep", h.FolderPrep != nil}, {"MixedDescribe", h.MixedDescribe != nil}, {"OrdinaryReader", h.OrdinaryReader != nil}, {"Candidate", h.Candidate != nil}, {"NativePrep", h.NativePrep != nil}, {"TwoRange", h.TwoRange != nil}, {"MixedAdmission", h.MixedAdmission != nil}, {"RetainedInput", h.RetainedInput != nil}, {"Acquisition", h.Acquisition != nil}, {"Creation", h.Creation != nil}, {"Enumeration", h.Enumeration != nil}, {"Native", h.Native != nil}, {"Selected", h.Selected != nil}, {"Checkpoint", h.Checkpoint != nil}, {"Closure", h.Closure != nil}, {"PreparedPeer", h.PreparedPeer != nil}, {"PreparedAudit", h.PreparedAudit != nil}, {"TerminalReceipt", h.TerminalReceipt != nil}, {"TerminalHandoff", h.TerminalHandoff != nil}, {"ReviewActivation", h.ProposalTaskID != "" || h.ReviewActivationSpent != 0}, {"Linux", h.Linux != nil}, {"FirstFolderLink", h.FirstFolderLink != nil},
	} {
		if a.present {
			report.AlternateHandlers = append(report.AlternateHandlers, a.name)
		}
	}
	report.LastCompletedStage = "checked-head"
	if h.Completion.OrdinaryV1Review != nil {
		fail("head", "frozen_ordinary_review_prebinding_requires_parent_disposition", nil)
	}
	if len(report.AlternateHandlers) != 0 {
		fail("head", "alternate_handler_or_review_gate_present", nil)
	}
	if h.RunID != actualAdmissionRun || h.Status != "READY" || h.Phase != "Describe" || h.Sequence != 1 || h.Schema != discoveryInventoryHeadVersion || h.RecordsVersion != RecordsVersionV1 || h.RetainedDescribeRevision != nil || h.ClaimedRecord != nil || h.CompletionCursor != 0 || !h.observationalSemantic() {
		fail("head", "not_original_ready_observational_records_describe_sequence_one", nil)
	}
	if h.Completion.Limits.MaxSemanticBytes != 2048 || h.Completion.Limits.MaxAdapterBytes != 4096 {
		fail("head", "response_limits_mismatch", nil)
	}
	if len(report.Failures) != 0 {
		return
	} // Do not dispatch Task through any alternate handler.
	task, e := s.Task(ctx, actualAdmissionRun, "")
	if e != nil {
		fail("task", "checked_current_task_unavailable", e)
		return
	}
	report.Task = map[string]any{"TaskID": task.TaskID, "Status": task.Status, "Phase": task.Phase, "Sequence": task.Sequence, "Actor": task.Actor, "Role": task.Role, "ContractVersion": task.Contract.Version, "RetainedDescribeContract": task.Contract.RetainedDescribeContract, "ContractSHA256": actualAdmissionJSONHash(task.Contract), "MaxSemanticBytes": task.Contract.MaxSemanticBytes, "MaxSubmissionBytes": task.Contract.MaxSubmissionBytes}
	if task.TaskID != h.TaskID || task.RunID != actualAdmissionRun || task.Status != "PENDING" || task.Phase != "Describe" || task.Sequence != 1 || task.Actor != h.Actor || task.Role != "interpreter" {
		fail("task", "current_task_not_pending_original_describe", nil)
		return
	}
	if e = s.accepted(h); e != nil {
		fail("receipt", "historical_acceptance_verification_failed_no_renewal", e)
		return
	}
	report.AcceptedReceiptVerified = true
	stateBefore, e = publication.ReadObject(root, "inventory-state-", h.State)
	if e != nil {
		fail("state", "referenced_state_unavailable", e)
		return
	}
	report.StateBefore = actualAdmissionObject{true, len(stateBefore), actualAdmissionSHA(stateBefore), h.State}
	v, e := s.recordSnapshot(ctx, h)
	if e != nil {
		fail("state", "nonreserving_record_snapshot_rejected", e)
		return
	}
	prompts := []string{}
	for _, p := range v.Policy.RolePrompts {
		prompts = append(prompts, actualAdmissionSHA([]byte(p)))
	}
	report.State = map[string]any{"Cursor": v.Cursor, "Prepared": len(v.Prepared), "Completed": len(v.Completed), "Descriptions": len(v.Descriptions), "Interpreter": v.Interpreter, "Reviewer": v.Reviewer, "PolicyReviewer": v.Policy.Reviewer, "ReviewMode": v.Policy.ReviewMode, "AllowsSameActor": v.Policy.ReviewMode.AllowsSameActor(), "PolicySHA256": actualAdmissionJSONHash(v.Policy), "RolePromptSHA256": prompts, "SuccessfulDescriptions": v.Report.SuccessfulDescriptions}
	if v.RunID != actualAdmissionRun || v.RecordsVersion != RecordsVersionV1 || v.Cursor != 0 || len(v.Prepared) != 8 || len(v.Completed) != 0 || len(v.Descriptions) != 0 || len(v.PreparedAdmissions) != 0 || v.Report.SuccessfulDescriptions != 0 || len(v.Report.Census) != 8 || len(v.Report.Dispositions) != 8 || len(h.Completion.Inputs) != 8 {
		fail("state", "eight_uncompleted_prepared_records_required", nil)
		return
	}
	if !v.Policy.ReviewMode.Valid() || v.Policy.Reviewer != v.Reviewer || v.Reviewer == "" || v.Interpreter == "" || v.Interpreter != h.Actor || (!v.Policy.ReviewMode.AllowsSameActor() && v.Reviewer == v.Interpreter) {
		fail("state", "actor_reviewer_policy_binding_mismatch", nil)
		return
	}
	report.LastCompletedStage = "pending-task-and-empty-record-progress"
	work, e := s.Work(ctx, actualAdmissionRun)
	if e != nil {
		fail("work", "nonreserving_work_manifest_rejected", e)
		return
	}
	if work.Task.TaskID != h.TaskID || work.Task.Status != "PENDING" || len(work.Records) != 8 {
		fail("work", "current_work_identity_or_denominator_changed", nil)
		return
	}
	nodes := map[string]bool{}
	leads := map[string]bool{}
	indices := map[int]bool{}
	bindings := map[census.MixedRootRef]bool{}
	var common sc.RetainedWorkspaceRootManifestV3
	var commonPins dw.HostPinsV2
	for _, r := range work.Records {
		if r.Index < 0 || r.Index >= len(v.Prepared) || indices[r.Index] || r.Status != "PENDING" || r.Description != nil || !r.Binding.valid() || r.Binding != recordBinding(v, r.Index) || r.LeadID != r.Binding.LeadID || leads[r.LeadID] || v.Report.Dispositions[r.Index].Status != "PREPARED" {
			fail("roots", "current_record_binding_or_progress_mismatch", nil)
			return
		}
		packet, e := s.RecordPacket(ctx, r.Binding)
		if e != nil {
			fail("roots", "nonreserving_record_packet_rejected", e)
			return
		}
		m, e := sc.ParseRetainedWorkspaceReferenceEvidenceV3(packet.Evidence, actualAdmissionRun, r.LeadID)
		if e != nil {
			fail("roots", "retained_v3_manifest_rejected", e)
			return
		}
		name, known := actualAdmissionExpectedRoots[m.Root.NodeID]
		if !known || nodes[m.Root.NodeID] || bindings[m.Root.Projection.Root] || m.RootIndex != r.Index || m.SealDigest != actualAdmissionCapture {
			fail("roots", "expected_root_capture_or_bijection_mismatch", nil)
			return
		}
		var meta struct {
			Interpreter string
			Host        dw.ResponseHostV2
			Limits      dw.SuppliedResponseLimits
		}
		if e = json.Unmarshal(packet.Evidence, &meta); e != nil {
			fail("roots", "verified_evidence_metadata_decode_failed", e)
			return
		}
		if meta.Interpreter != v.Interpreter || meta.Limits != h.Completion.Limits {
			fail("roots", "frozen_interpreter_or_limits_mismatch", nil)
			return
		}
		pins := meta.Host.Pins
		pins.PromptSHA256 = ""
		if len(report.Roots) == 0 {
			common = m
			commonPins = pins
		} else if m.Seal != common.Seal || m.GlobalPartition != common.GlobalPartition || m.SharedContext != common.SharedContext || m.SharedIndex != common.SharedIndex || pins != commonPins {
			fail("roots", "shared_backing_or_host_pin_declarations_mismatch", nil)
			return
		}
		nodes[m.Root.NodeID] = true
		leads[r.LeadID] = true
		indices[r.Index] = true
		bindings[m.Root.Projection.Root] = true
		report.Roots = append(report.Roots, actualAdmissionRoot{m.Root.NodeID, name, m.Root.Projection.Root, r.Binding, v.Prepared[r.Index], m.RootIndex, meta.Host.Pins, meta.Interpreter, m.SealDigest, m.GroupingDigest, m.SourceCeiling, m.Completeness, m.Absence})
	}
	if len(nodes) != 8 {
		fail("roots", "exact_eight_root_set_required", nil)
		return
	}
	finalTask, e := s.Task(ctx, actualAdmissionRun, "")
	if e != nil {
		fail("final-task", "checked_current_task_unavailable", e)
		return
	}
	if finalTask.TaskID != h.TaskID || finalTask.Status != "PENDING" || finalTask.Phase != "Describe" || finalTask.Sequence != 1 {
		fail("final-task", "current_task_changed_or_expired_during_observation", nil)
		return
	}
	report.LastCompletedStage = "eight-root-v3-metadata-admission"
}
