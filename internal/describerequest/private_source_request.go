package describerequest

import (
	sha256 "crypto/sha256"
	hex "encoding/hex"
	json "encoding/json"
	fmt "fmt"
	targetpacket "lsp-trace/internal/targetpacket"
	strings "strings"
)

// MixedFolderInstructions is the original root-local assignment text. Keep it
// shared with the reading projection so no delimiter or instruction is guessed.
const MixedFolderInstructions = "Mixed bounded observations for one selected root (C1). Communities are provisional numerical groupings, not accepted features. Directed occurrences are observations, not runtime or consumer claims. Completeness and absence remain unknown.\n"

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
