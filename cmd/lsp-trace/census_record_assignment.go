//go:build darwin || linux

package main

import (
	"encoding/json"
	"fmt"
	"strings"

	ai "lsp-trace/internal/applicationinventory"
	"lsp-trace/internal/describerequest"
	dw "lsp-trace/internal/describeworker"
	sc "lsp-trace/internal/inventorysuccessor/sourcecontinuation"
)

// CLI-only additive metadata: no persisted task or evidence representation changes.
// Binding identifies evidence; TaskID is an observed CAS predecessor, not a lease.
type censusRecordPacket struct {
	ai.RecordEvidencePacket
	Assignment censusRecordAssignment
}

type censusRecordAssignment struct {
	RevisionFeedback                          *ai.DescriptionReviewDecision `json:",omitempty"`
	RejectedCandidate                         *ai.DescriptionCandidate      `json:",omitempty"`
	Version, TaskID, TaskStatus, RecordStatus string
	CanSubmit                                 bool
	DeadlineUnixNano, RunDeadlineUnixNano     int64
	Limits                                    dw.SuppliedResponseLimits
	ResponseSchema, Encoding, Rules, Reading  string
	RetainedInstructions                      string `json:",omitempty"`
	Operations                                map[string][]string
	ResponseTemplate                          *censusRecordReturnTemplate `json:",omitempty"`
}

type censusRecordReturnTemplate struct {
	Binding ai.RecordBinding
	Answer  json.RawMessage // null is deliberately not a valid semantic answer
}

const censusRecordSemanticSchema = "One object {Binding: exact unchanged packet Binding, Answer: lsp-trace.describe-semantic.v2 object, not a JSON string or supplied adapter}. Answer required fields: verdict:COMPLETE only; target_role:nonempty string <=4096 UTF-8 bytes; consumer_need:{status:UNRESOLVED,value:empty-string}; provided_behavior:{value:nonempty string <=4096 bytes,consumer_relative:false}; boundary_contribution:nonempty string <=4096 bytes; limitations:array of 0..8 nonempty strings each <=4096 bytes. Optional citation_suggestions has target_role,consumer_need,provided_behavior,boundary_contribution,limitations arrays, each <=8 unique IDs drawn from C1,C2,PACKET_SCOPE,UNRESOLVED_CUSTODY. No unknown fields, duplicate keys, BOM or trailing values; do not invent citations. ResponseTemplate.Answer=null is an unfilled placeholder, not a submission."

const censusRecordReturnRules = "Only CanSubmit=true permits preparing a response for this observed task; otherwise this assignment is read-only. Return the complete {Binding,Answer} object directly to the caller, using the same session or an optional subagent; no external model runner or API credentials are required. The caller is the single writer and submits these exact returned bytes on stdin to record_answer, then closes stdin. This assignment governs record_answer transport; the task-wide supplied-adapter envelope and retained prompt's transport examples are not the record return shape. The CLI constructs the adapter, not the worker. Limits.MaxSemanticBytes bounds canonical semantic JSON; Limits.MaxAdapterBytes bounds the generated canonical adapter including escaping and final LF, not the transport envelope. Both selected-evidence ceilings still apply and are not increased by this metadata. If evidence or limits prevent a truthful source-only COMPLETE response, report inability to the caller and do not submit; neither fabricated COMPLETE nor ABSTAINED is a successful fallback. Binding is stable across other records' commits; TaskID advances and is required for reads/submission. This assignment is an observation, not a reservation or authorization. If the task changes, stop and report it; the submitting caller must observe work/current_task and explicitly decide whether the still-pending binding and evidence permit a new assignment. Never silently rebase. After success observe work; after ambiguous/lost output observe work/current_task with no automatic retry, and never replay a predecessor, completed record, EXPIRED or UNCERTAIN_SPENT submission. Native state and checked CAS are authoritative. Actor and host pins are caller declarations: NO_PROCESS_OR_HOST_EXECUTION_VERIFIED; no inferred model execution identity or independent review. Completion is provisional, authority=0, accepted=false, completeness=UNKNOWN, absence=PROHIBITED; retained source is ANALYZED_VERSION_UNVERIFIED."

func censusAssignRecord(t ai.DurableTask, r ai.RecordWork, p ai.RecordEvidencePacket) (censusRecordPacket, error) {
	var out censusRecordPacket
	if t.RunID != p.Binding.RunID || r.Binding != p.Binding || t.TaskID == "" {
		return out, ai.ErrDurableInventory
	}
	// RecordPacket has already verified these exact bytes and the evidence binding.
	// Limits come from THIS selected record, not the first pending task's delivery.
	var evidence struct {
		Schema string
		Limits dw.SuppliedResponseLimits
	}
	if json.Unmarshal(p.Evidence, &evidence) != nil || !evidence.Limits.Valid() {
		return out, ai.ErrDurableInventory
	}
	a := censusRecordAssignment{
		Version: "lsp-trace.census-record-assignment.v1", TaskID: t.TaskID, TaskStatus: t.Status, RecordStatus: r.Status,
		CanSubmit:        r.Status == "PENDING" && t.Status == "PENDING" && t.Phase == "Describe",
		DeadlineUnixNano: t.DeadlineUnixNano, RunDeadlineUnixNano: t.RunDeadlineUnixNano,
		Limits: evidence.Limits, Rules: censusRecordReturnRules,
		ResponseSchema: "No submission: this observed record/task is read-only.",
		Reading:        "Read the complete selected record Evidence and source before judging; bind it to the packet Binding SHA256 and Bytes. Preserve the retained source/custody limitations; integrity verification does not certify reading or comprehension. Disclose actual coverage and unread limitations. Do not reacquire source or run a provider. Work is a non-persisting observation. CLI record-packet spends accounted reads and materializes private reading files. Native record-read persists metadata/page reservations before delivery; failed or repeated reads can spend accounting without completing a record or renewing a deadline.",
		Operations: map[string][]string{
			"current_task": {"lsp-trace", "census", "durable", "task", t.RunID},
			"work":         {"lsp-trace", "census", "durable", "work", t.RunID},
		},
	}
	if t.DescriptionReview == ai.DescriptionReviewExactCandidateV1 {
		a.Rules = strings.Replace(a.Rules, "Limits.MaxSemanticBytes bounds canonical semantic JSON; Limits.MaxAdapterBytes bounds the generated canonical adapter including escaping and final LF, not the transport envelope.", fmt.Sprintf("Limits.MaxSemanticBytes=%d bounds both the original Answer JSON value bytes (interior whitespace included) and canonical semantic JSON. Limits.MaxAdapterBytes=%d bounds the generated canonical adapter including escaping and final LF. The {Binding,Answer} transport has no separate byte cap: record-answer reads to EOF under cancellation; transport whitespace outside Answer is not part of the raw Answer bound.", evidence.Limits.MaxSemanticBytes, evidence.Limits.MaxAdapterBytes), 1)
		if r.RevisionFeedback != nil && r.RejectedCandidate != nil {
			a.RevisionFeedback = r.RevisionFeedback
			a.RejectedCandidate = r.RejectedCandidate
			a.Operations["read_rejected_candidate"] = append([]string(nil), r.Operations["read_rejected_candidate"]...)
			a.Reading += " RevisionFeedback and RejectedCandidate describe this selected record's latest rejection, including prior candidate/AuthorTask identity and Raw digest/length. Retrieve prior bytes with read_rejected_candidate: stdin is the exact Binding; substitute OFFSET and LIMIT (1..32768). Validate page TaskID, Binding, Artifact=rejected-candidate, Original=RejectedCandidate.Raw, offsets and final digest/length. Reads spend accounting, never renew a lease, and refuse obsolete handoffs. Author a fresh Answer; even identical bytes receive a new candidate ID and require fresh review. Do not reconstruct storage paths or replay old decisions."
		}
	}
	if a.CanSubmit {
		a.ResponseSchema = censusRecordSemanticSchema
		a.Encoding = "One UTF-8 JSON object {Binding,Answer}; whitespace is accepted. Answer is semantic JSON, not an escaped string. The CLI constructs and canonicalizes the supplied adapter; do not supply counters, timing, grammar, route headers or model identity. The caller forwards the returned object unchanged, not Assignment or the whole packet."
		a.ResponseTemplate = &censusRecordReturnTemplate{Binding: p.Binding}
		a.Operations["record_answer"] = []string{"lsp-trace", "census", "durable", "record-answer", t.RunID, t.TaskID}
	}
	if argv := r.Operations["record_read"]; len(argv) > 0 {
		a.Operations["record_read"] = append([]string(nil), argv...)
	}
	if evidence.Schema == sc.RetainedWorkspaceEvidenceVersionV3 || evidence.Schema == sc.RetainedWorkspaceEvidenceVersionV4 {
		a.Reading = strings.Replace(a.Reading, "Read the complete selected record Evidence and source before judging", "Read the complete selected root source and root manifest before judging", 1)
		for name, selection := range map[string][2]string{
			"record_root": {"root", "-"}, "record_manifest": {"manifest", "-"},
			"record_dependencies": {"dependencies", "-"},
			"record_members":      {"members", "-"}, "record_member": {"member", "MEMBER_ID"},
			"record_member_info": {"member-info", "MEMBER_ID"}, "record_relations": {"relations", "-"},
			"record_member_relations": {"relations", "MEMBER_ID"}, "record_facets": {"facets", "-"},
			"record_all_relations": {"all-relations", "-"}, "record_partition": {"partition", "-"},
		} {
			a.Operations[name] = []string{"lsp-trace", "census", "durable", "record-view", t.RunID, t.TaskID, selection[0], selection[1], "0", "text"}
		}
		a.Reading += " For implementation navigation, start with record_dependencies: its exact retained root CALLS targets carry concrete member and member-info argv, with no name matching or custom relation/member-index filtering. Use record_relations and record_members as fallback for broader evidence. This route does not waive root/manifest reading or original retained instructions. Native record_root and record_manifest are bounded selected views; follow NextOperation until Next=Total for each. Views carry exact Binding/TaskID and immutable context/index identities. MEMBER_ID is an exact retained NodeID from relations or members, never a bare function name; member and member-info together supply source and qualifiers. Text renders source directly; replace text with json for structured output. Every view internally uses accounted record_read calls to verify the full shared backing; this is a spending read, not a non-persisting observation, and neither verification nor an index counts as worker reading. Coverage maps displayed, omitted raw scaffolding and available further evidence; native RecordPacket remains internal; CLI record-packet is the required private reading handoff, not a raw endpoint. Raw record_read remains available for complete inspection and historical V3 whole-context reading. Stdin is the Binding object itself, not {Binding:...}; replace only OFFSET and LIMIT (1..32768). Data is base64: decode it and validate Binding, TaskID, Artifact=shared-context, Offset, Next=Offset+decoded length, Total, Index and Original against the manifest SharedIndex and SharedContext. Reject gaps, unexpected identities, empty pages or Next beyond Total. For complete reconstruction require exact byte length and SHA-256=Original.ID; partial retrieval must retain page/offset provenance and must not claim whole-context hash verification."
		a.RetainedInstructions = describerequest.VariantEPromptPrefix + describerequest.RetainedReferenceInstructions
		if evidence.Schema == sc.RetainedWorkspaceEvidenceVersionV4 {
			a.RetainedInstructions = describerequest.VariantEPromptPrefix + describerequest.RetainedReferenceInstructionsV4
			a.Reading += " Read claim-critical context and disclose actual coverage. Unrelated shared members need not all be read. Source remains ANALYZED_VERSION_UNVERIFIED. Read the original request instructions preserved verbatim in RetainedInstructions; their record_read retrieval is performed internally by these native views, not waived."
		} else {
			a.Reading += " Historical V3 requires the complete selected root manifest and complete shared context before judgment; do not reinterpret it as the V4 selective claim-critical reading contract."
		}
	}
	if argv := censusReadingOperation(t, r, p); len(argv) > 0 {
		a.Operations["record_packet"] = argv
		a.Reading = censusReadingUsage + " " + a.Reading
	}
	return censusRecordPacket{RecordEvidencePacket: p, Assignment: a}, nil
}
