package describerequest

import (
	sha256 "crypto/sha256"
	hex "encoding/hex"
	json "encoding/json"
	fmt "fmt"
	strings "strings"
)

// GroupFolderInstructions uses the same semantic response and review lifecycle.
const GroupFolderInstructions = "Describe the whole provisional structural community, with all selected roots and non-root contributors. This is not a first-root summary or an atomic feature claim. Preserve missing-source reasons and uncertainty; numerical membership is not semantic acceptance. Directed occurrences are observations, not runtime or consumer claims. Completeness and absence remain unknown.\n"

func FormatGroupFolderRequestUnbounded(id, partitionDigest string, packet []byte) (Record, error) {
	if id == "" || !strings.HasPrefix(partitionDigest, "sha256:") || len(packet) == 0 || packet[0] != '{' || !json.Valid(packet) {
		return Record{}, fmt.Errorf("group folder request syntax or identity")
	}
	return packetRecord(id, partitionDigest, 0, 0, VariantEPromptPrefix+GroupFolderInstructions+string(packet), "UNRESOLVED", "MIXED_GROUP_FOLDER")
}

const SubjectFolderInstructions = "Describe only the explicitly selected source-qualified subject and chosen occurrence extent. No numerical partition or community is implied. Context is not membership, and selection is not semantic acceptance. Preserve missing evidence and uncertainty.\n"

func FormatSubjectFolderRequestUnbounded(id, detailDigest string, packet []byte) (Record, error) {
	if id == "" || !strings.HasPrefix(detailDigest, "sha256:") || len(packet) == 0 || packet[0] != '{' || !json.Valid(packet) {
		return Record{}, fmt.Errorf("subject folder request syntax or identity")
	}
	return packetRecord(id, detailDigest, 0, 0, VariantEPromptPrefix+SubjectFolderInstructions+string(packet), "UNRESOLVED", "CAPTURE_SUBJECT_FOLDER")
}

func packetRecord(id, revision string, deadlineMS, maxBytes int, prompt, resolution, alternative string) (Record, error) {
	if maxBytes > 0 && len(prompt) > maxBytes {
		return Record{}, fmt.Errorf("private source prompt limit")
	}
	sum := sha256.Sum256([]byte(prompt))
	r := Record{Envelope: Envelope{Protocol: Protocol, MessageType: MessageType, AdmissionID: id, Corpus: Corpus, ItemType: ItemType, AcquisitionMode: AcquisitionMode, InputSHA256: hex.EncodeToString(sum[:]), InputBytes: len(prompt), SourceRevision: strings.TrimPrefix(revision, "sha256:"), DeadlineMS: deadlineMS, Prompt: prompt}, Lineage: Lineage{PacketID: id, CensusID: id, ConsumerResolution: resolution, AlternativeID: alternative, AlternativeOrdinal: 0, Authority: 0, Accepted: false, Completeness: "UNKNOWN", SourceGraphComplete: "UNKNOWN"}}
	r.Lineage.LineageIdentity = lineageIdentity(r)
	r.Envelope.MessageID = envelopeID("message", r)
	r.Envelope.CorrelationID = envelopeID("correlation", r)
	r.RecordID = recordID(r)
	return r, ValidateRecord(r)
}
