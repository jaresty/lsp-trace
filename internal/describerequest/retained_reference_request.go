package describerequest

import (
	"encoding/json"
	"errors"

	"lsp-trace/internal/targetpacket"
)

var ErrRetainedReferenceBound = errors.New("retained reference request bound or identity")

const RetainedReferenceInstructions = "Describe only the selected root using BOTH the root manifest below and the complete shared-context artifact retrieved through record_read with the current task and full RecordBinding. Fetch sequential byte offsets with limits at most 32768; verify every returned binding, offset, total and final SHA-256/length. Reject gaps, reordered pages, cross-binding pages and early EOF. Do not answer without the full shared context. Referenced members are context, not additional roots. Communities are numerical candidates, not feature boundaries. Source is ANALYZED_VERSION_UNVERIFIED; authority=0; accepted=false; completeness=UNKNOWN; absence=PROHIBITED. Availability verification is not a receipt that an interpreter read or understood the context.\nRoot manifest:\n"

// FormatRetainedWorkspaceReferenceRequest is explicit; historical formatters and
// their conservative source-size policy are unchanged. It measures the actual
// bounded prompt, including escaped root bytes already present in the manifest.
func FormatRetainedWorkspaceReferenceRequest(u targetpacket.PrivateSourceUnit, manifest []byte, deadlineMS, maxBytes int) (Record, error) {
	prefix := VariantEPromptPrefix + RetainedReferenceInstructions
	if deadlineMS <= 0 || deadlineMS > maxDeadlineMS || maxBytes <= 0 || maxBytes > 1<<20 || len(prefix) > maxBytes || len(manifest) > maxBytes-len(prefix) || len(manifest) == 0 || manifest[0] != '{' || !json.Valid(manifest) || u.Version != targetpacket.PrivateSourceVersion || u.ClaimCeiling != targetpacket.PrivateSourceCeiling || u.Body == "" || u.ID == "" || u.SourceDigest == "" {
		return Record{}, ErrRetainedReferenceBound
	}
	return privatePacketRecord(u, deadlineMS, maxBytes, prefix+string(manifest), "UNRESOLVED", "RETAINED_WORKSPACE_REFERENCE_V3")
}
