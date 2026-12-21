package describerequest

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"lsp-trace/internal/targetpacket"
)

const PrivateSourceOnly = "PRIVATE_SOURCE_ONLY_NO_CONSUMER_CLAIM"

// FormatPrivateSourceRequestCandidate is ONLY a pure wire formatter. A valid
// Record is not producer completion, source admission or stage eligibility.
// The upper sourcecontinuation bridge calls it only after opaque producer admission.
func FormatPrivateSourceRequestCandidate(u targetpacket.PrivateSourceUnit, deadlineMS, maxBytes int) (Record, error) {
	if deadlineMS <= 0 || !privateSourceFits(u, deadlineMS, maxBytes) {
		return Record{}, fmt.Errorf("private source request candidate bound")
	}
	if u.Version != targetpacket.PrivateSourceVersion || u.ClaimCeiling != targetpacket.PrivateSourceCeiling || u.Body == "" || u.ID == "" || u.SourceDigest == "" {
		return Record{}, fmt.Errorf("private source unit mismatch")
	}
	prompt := VariantEPromptPrefix + fmt.Sprintf("SOURCE_ONLY: independently admitted source unit; no CALLS, caller, call-site, cohort, grouping or consumer evidence is supplied. Consumer and feature identity remain UNRESOLVED. Do not infer runtime behavior, product purpose, global completeness or absence. authority=0; accepted=false; completeness=UNKNOWN; source_graph_complete=UNKNOWN.\nFull-definition provenance: SERVER_REPORTED_DOCUMENT_SYMBOL; method=textDocument/documentSymbol; position_encoding=%s; document_version=%s; source_digest=%s; display_range=%v; selection_range=%v. This classification is provider-reported, not an AST grammar or completeness proof.\nLogical source URI: %s\nC1 source:\n%s", u.PositionEncoding, u.DocumentVersion, u.SourceDigest, u.DisplayRange, u.SelectionRange, u.URI, u.Body)
	return privatePacketRecord(u, deadlineMS, maxBytes, prompt, PrivateSourceOnly, "SOURCE_ONLY")
}

func privateSourceFits(u targetpacket.PrivateSourceUnit, deadlineMS, maxBytes int) bool {
	bound := len(u.Body)*6 + 6*(len(u.URI)+len(u.Revision)+len(u.Privacy)+len(u.Workspace)+len(u.SessionID)+len(u.DocumentVersion)+len(u.PositionEncoding)+len(u.SymbolID)) + 16384
	return deadlineMS >= 0 && deadlineMS <= maxDeadlineMS && maxBytes > 0 && maxBytes <= 8<<20 && bound <= maxBytes
}

// MixedFolderInstructions is the original root-local assignment text. Keep it
// shared with the reading projection so no delimiter or instruction is guessed.
const MixedFolderInstructions = "Mixed bounded observations for one selected root (C1). Communities are provisional numerical groupings, not accepted features. Directed occurrences are observations, not runtime or consumer claims. Completeness and absence remain unknown.\n"

// MixedFolderPacket projects the exact original packet bytes from a validated
// native request. It does not create an assignment or admit its semantics.
func MixedFolderPacket(r Record) ([]byte, error) {
	prefix := VariantEPromptPrefix + MixedFolderInstructions
	if ValidateRecord(r) != nil || r.Lineage.AlternativeID != "MIXED_FOLDER" || !strings.HasPrefix(r.Envelope.Prompt, prefix) {
		return nil, fmt.Errorf("not an original mixed-folder request")
	}
	raw := []byte(strings.TrimPrefix(r.Envelope.Prompt, prefix))
	if len(raw) == 0 || raw[0] != '{' || !json.Valid(raw) {
		return nil, fmt.Errorf("invalid mixed-folder packet")
	}
	return raw, nil
}

// FormatMixedFolderRequest formats a root-local packet, not source-only admission.
func FormatMixedFolderRequest(u targetpacket.PrivateSourceUnit, packet []byte, deadlineMS, maxBytes int) (Record, error) {
	if !privateSourceFits(u, deadlineMS, maxBytes) || len(packet) == 0 || len(packet) > maxBytes || packet[0] != '{' || !json.Valid(packet) || u.Version != targetpacket.PrivateSourceVersion || u.ClaimCeiling != targetpacket.PrivateSourceCeiling || u.Body == "" || u.ID == "" || u.SourceDigest == "" {
		return Record{}, fmt.Errorf("mixed folder request bound or identity")
	}
	prompt := VariantEPromptPrefix + MixedFolderInstructions + string(packet)
	return privatePacketRecord(u, deadlineMS, maxBytes, prompt, "UNRESOLVED", "MIXED_FOLDER")
}

// FormatMixedFolderRequestUnbounded has no byte admission budget. It retains the
// mixed packet's JSON, unit identity and intrinsic record validation.
func FormatMixedFolderRequestUnbounded(u targetpacket.PrivateSourceUnit, packet []byte) (Record, error) {
	if len(packet) == 0 || packet[0] != '{' || !json.Valid(packet) || u.Version != targetpacket.PrivateSourceVersion || u.ClaimCeiling != targetpacket.PrivateSourceCeiling || u.Body == "" || u.ID == "" || u.SourceDigest == "" {
		return Record{}, fmt.Errorf("mixed folder request syntax or identity")
	}
	return privatePacketRecord(u, 0, 0, VariantEPromptPrefix+MixedFolderInstructions+string(packet), "UNRESOLVED", "MIXED_FOLDER")
}

func privatePacketRecord(u targetpacket.PrivateSourceUnit, deadlineMS, maxBytes int, prompt, resolution, alternative string) (Record, error) {
	if maxBytes > 0 && len(prompt) > maxBytes {
		return Record{}, fmt.Errorf("private source prompt limit")
	}
	sum := sha256.Sum256([]byte(prompt))
	r := Record{Envelope: Envelope{Protocol: Protocol, MessageType: MessageType, AdmissionID: u.ID, Corpus: Corpus, ItemType: ItemType, AcquisitionMode: AcquisitionMode, InputSHA256: hex.EncodeToString(sum[:]), InputBytes: len(prompt), SourceRevision: strings.TrimPrefix(u.SourceDigest, "sha256:"), DeadlineMS: deadlineMS, Prompt: prompt}, Lineage: Lineage{PacketID: u.ID, CensusID: u.ID, ConsumerResolution: resolution, AlternativeID: alternative, AlternativeOrdinal: 0, Authority: 0, Accepted: false, Completeness: "UNKNOWN", SourceGraphComplete: "UNKNOWN"}}
	r.Lineage.LineageIdentity = lineageIdentity(r)
	r.Envelope.MessageID = envelopeID("message", r)
	r.Envelope.CorrelationID = envelopeID("correlation", r)
	r.RecordID = recordID(r)
	return r, ValidateRecord(r)
}

// CanonicalPrivateSourceRequests deduplicates identical independently admitted
// source units while external private routing retains every original intent.
func CanonicalPrivateSourceRequests(records []Record) ([]Record, error) {
	if len(records) > 1000 {
		return nil, fmt.Errorf("private source request count")
	}
	out := append([]Record(nil), records...)
	sort.Slice(out, func(i, j int) bool { return out[i].Lineage.PacketID < out[j].Lineage.PacketID })
	n := 0
	for _, r := range out {
		if err := ValidateRecord(r); err != nil {
			return nil, err
		}
		if r.Lineage.ConsumerResolution != PrivateSourceOnly {
			return nil, fmt.Errorf("not source-only")
		}
		if n > 0 && out[n-1].Lineage.PacketID == r.Lineage.PacketID {
			if out[n-1].RecordID != r.RecordID {
				return nil, fmt.Errorf("source request identity conflict")
			}
			continue
		}
		out[n] = r
		n++
	}
	out = out[:n]
	return out, Validate(out)
}
