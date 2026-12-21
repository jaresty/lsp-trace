package describerequest

import (
	"encoding/json"
	"lsp-trace/internal/targetpacket"
)

const RetainedDescribeContractV4 = "RETAINED_WORKSPACE_REFERENCE_V4"

// This is an explicit successor contract, never a reinterpretation of V3.
const RetainedReferenceInstructionsV4 = "Describe only the selected root. The logical input is the complete immutable root manifest plus its bound shared-context/index. The system verifies complete backing availability and integrity; that verification does not certify interpreter reading or comprehension. Read the complete selected root and retained dependency/context material critical to every asserted claim. Unrelated shared members need not all be read. Disclose actual coverage and unread limitations in limitations; missing critical evidence must narrow the claim or stop completion. Retrieve needed shared context through record_read using the current task and full RecordBinding; verify binding, offsets, total, index and content identities. COMPLETE denotes a supported selected-root description within disclosed coverage, not whole-corpus reading, global completeness or accepted feature identity. Consumer need remains UNRESOLVED with empty value and provided behavior must be non-consumer-relative. Referenced members are context, not additional roots. Communities are numerical candidates, not feature boundaries. Source is ANALYZED_VERSION_UNVERIFIED; authority=0; accepted=false; completeness=UNKNOWN; absence=PROHIBITED. Preserve configured limits, canonical encoding, current-task bindings, checked CAS and receipts, cumulative history, cancellation and deadlines; never replay expired, uncertain or predecessor submissions. Historical charges are not reset. This bounded bridge does not establish a future projection-accounting policy.\nRoot manifest:\n"

// Untimed delivery uses the common task/revision lifecycle, not the historical
// transport's deadlines, charges, record_read or ownership capabilities.
const RetainedReferenceInstructionsUntimed = "Describe only the selected root using its complete manifest and claim-critical retained source/context. Use the common Read packet selections for this exact Task and Revision. Disclose actual reading coverage and unread limitations. Missing critical evidence must narrow the claim or stop completion. Referenced members are context, not additional assignments. Communities are structural nominations, not features. Consumer need remains UNRESOLVED; provided behavior is non-consumer-relative. Source is ANALYZED_VERSION_UNVERIFIED; authority=0; accepted=false; completeness=UNKNOWN; absence=PROHIBITED. Submit the exact description through the common API for separate independent review.\nRoot manifest:\n"

// FormatRetainedWorkspaceReferenceRequestV4Unbounded is the common untimed
// formatter. It preserves the V4 identity contract without a byte admission quota.
// Legacy callers retain the bounded formatter below.
func FormatRetainedWorkspaceReferenceRequestV4Unbounded(u targetpacket.PrivateSourceUnit, manifest []byte) (Record, error) {
	if len(manifest) == 0 || manifest[0] != '{' || !json.Valid(manifest) || u.Version != targetpacket.PrivateSourceVersion || u.ClaimCeiling != targetpacket.PrivateSourceCeiling || u.Body == "" || u.ID == "" || u.SourceDigest == "" {
		return Record{}, ErrRetainedReferenceBound
	}
	return privatePacketRecord(u, 0, 0, VariantEPromptPrefix+RetainedReferenceInstructionsUntimed+string(manifest), "UNRESOLVED", RetainedDescribeContractV4)
}

func FormatRetainedWorkspaceReferenceRequestV4(u targetpacket.PrivateSourceUnit, manifest []byte, deadlineMS, maxBytes int) (Record, error) {
	prefix := VariantEPromptPrefix + RetainedReferenceInstructionsV4
	if deadlineMS == 0 {
		prefix = VariantEPromptPrefix + RetainedReferenceInstructionsUntimed
	}
	if deadlineMS < 0 || deadlineMS > maxDeadlineMS || maxBytes <= 0 || maxBytes > 1<<20 || len(prefix) > maxBytes || len(manifest) > maxBytes-len(prefix) || len(manifest) == 0 || manifest[0] != '{' || !json.Valid(manifest) || u.Version != targetpacket.PrivateSourceVersion || u.ClaimCeiling != targetpacket.PrivateSourceCeiling || u.Body == "" || u.ID == "" || u.SourceDigest == "" {
		return Record{}, ErrRetainedReferenceBound
	}
	return privatePacketRecord(u, deadlineMS, maxBytes, prefix+string(manifest), "UNRESOLVED", RetainedDescribeContractV4)
}
