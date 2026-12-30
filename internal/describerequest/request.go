package describerequest

import (
	bytes "bytes"
	sha256 "crypto/sha256"
	hex "encoding/hex"
	json "encoding/json"
	errors "errors"
)

const (
	Protocol        = "adr0007-semantic-worker"
	MessageType     = "request"
	Corpus          = "revision-bound-code"
	ItemType        = "assembled-source-projection"
	AcquisitionMode = "TARGET"
	unresolvedID    = "OUTWARD_CONSUMER_UNRESOLVED"
	maxDeadlineMS   = 24 * 60 * 60 * 1000
)

type Envelope struct {
	Protocol        string `json:"protocol"`
	MessageType     string `json:"message_type"`
	MessageID       string `json:"message_id"`
	CorrelationID   string `json:"correlation_id"`
	AdmissionID     string `json:"admission_id"`
	Corpus          string `json:"corpus"`
	ItemType        string `json:"item_type"`
	AcquisitionMode string `json:"acquisition_mode"`
	InputSHA256     string `json:"input_sha256"`
	InputBytes      int    `json:"input_bytes"`
	SourceRevision  string `json:"source_revision"`
	DeadlineMS      int    `json:"deadline_ms"`
	TargetMessageID string `json:"target_message_id"`
	Prompt          string `json:"prompt"`
}

type Lineage struct {
	PacketID            string `json:"packet_id"`
	CensusID            string `json:"census_id"`
	LineageIdentity     string `json:"lineage_identity"`
	ConsumerResolution  string `json:"consumer_resolution"`
	AlternativeID       string `json:"alternative_id"`
	AlternativeOrdinal  int    `json:"alternative_ordinal"`
	Authority           int    `json:"authority"`
	Accepted            bool   `json:"accepted"`
	Completeness        string `json:"completeness"`
	SourceGraphComplete string `json:"source_graph_complete"`
}

type Record struct {
	RecordID string   `json:"record_id"`
	Envelope Envelope `json:"envelope"`
	Lineage  Lineage  `json:"lineage"`
}

func envelopeID(kind string, r Record) string {
	r.RecordID, r.Envelope.MessageID, r.Envelope.CorrelationID = "", "", ""
	raw, _ := json.Marshal(r)
	s := sha256.Sum256(append([]byte("lsp-trace.describerequest."+kind+".v1\x00"), raw...))
	return hex.EncodeToString(s[:])
}

func lineageIdentity(r Record) string {
	r.RecordID, r.Envelope.MessageID, r.Envelope.CorrelationID = "", "", ""
	r.Lineage.LineageIdentity = ""
	raw, _ := json.Marshal(r)
	s := sha256.Sum256(append([]byte("lsp-trace.describerequest.lineage.v2\x00"), raw...))
	return hex.EncodeToString(s[:])
}

func recordID(r Record) string {
	r.RecordID = ""
	raw, _ := json.Marshal(r)
	s := sha256.Sum256(append([]byte("lsp-trace.describerequest.record.v1\x00"), raw...))
	return hex.EncodeToString(s[:])
}

// ValidateRecord checks intrinsic identity without requiring a preceding
// alternative. Batch ordering remains the responsibility of Validate.
func ValidateRecord(r Record) error {
	if r.Envelope.Protocol != Protocol || r.Envelope.MessageType != MessageType || r.Envelope.Corpus != Corpus || r.Envelope.ItemType != ItemType || r.Envelope.AcquisitionMode != AcquisitionMode || r.Envelope.DeadlineMS < 0 || r.Envelope.DeadlineMS == 0 && (r.Lineage.AlternativeID != "MIXED_GROUP_FOLDER" && r.Lineage.AlternativeID != "CAPTURE_SUBJECT_FOLDER" || r.Lineage.ConsumerResolution != "UNRESOLVED" || r.Lineage.AlternativeOrdinal != 0) || r.Envelope.DeadlineMS > maxDeadlineMS || r.Envelope.TargetMessageID != "" {
		return errors.New("envelope constants mismatch")
	}
	s := sha256.Sum256([]byte(r.Envelope.Prompt))
	if r.Lineage.AlternativeOrdinal < 0 || r.Envelope.AdmissionID == "" || r.Envelope.AdmissionID != r.Lineage.CensusID || r.Envelope.SourceRevision == "" || r.Lineage.PacketID == "" || r.Lineage.CensusID == "" || r.Lineage.AlternativeID == "" || r.Lineage.LineageIdentity != lineageIdentity(r) || r.Envelope.InputSHA256 != hex.EncodeToString(s[:]) || r.Envelope.InputBytes != len([]byte(r.Envelope.Prompt)) || r.Envelope.MessageID != envelopeID("message", r) || r.Envelope.CorrelationID != envelopeID("correlation", r) || r.Lineage.Authority != 0 || r.Lineage.Accepted || r.Lineage.Completeness != "UNKNOWN" || r.Lineage.SourceGraphComplete != "UNKNOWN" || r.RecordID != recordID(r) {
		return errors.New("record integrity mismatch")
	}
	return nil
}

func Validate(records []Record) error {
	for i, r := range records {
		if err := ValidateRecord(r); err != nil {
			return err
		}
		if i == 0 && r.Lineage.AlternativeOrdinal != 0 {
			return errors.New("noncanonical request order")
		}
		if i > 0 {
			previous := records[i-1]
			newPacket := previous.Lineage.PacketID != r.Lineage.PacketID
			if previous.Lineage.PacketID > r.Lineage.PacketID || (!newPacket && r.Lineage.AlternativeOrdinal != previous.Lineage.AlternativeOrdinal+1) || (newPacket && r.Lineage.AlternativeOrdinal != 0) {
				return errors.New("noncanonical request order")
			}
		}
	}
	return nil
}

func rejectDuplicates(raw []byte) error {
	var v any
	d := json.NewDecoder(bytes.NewReader(raw))
	if err := d.Decode(&v); err != nil {
		return err
	}
	return scan(raw)
}

func scan(raw []byte) error {
	d := json.NewDecoder(bytes.NewReader(raw))
	tok, err := d.Token()
	if err != nil {
		return err
	}
	x, ok := tok.(json.Delim)
	if !ok {
		return nil
	}
	if x == '{' {
		seen := map[string]bool{}
		for d.More() {
			k, err := d.Token()
			if err != nil {
				return err
			}
			key := k.(string)
			if seen[key] {
				return errors.New("duplicate json key")
			}
			seen[key] = true
			var child json.RawMessage
			if err = d.Decode(&child); err != nil {
				return err
			}
			if err = scan(child); err != nil {
				return err
			}
		}
		_, err = d.Token()
		return err
	}
	if x == '[' {
		for d.More() {
			var child json.RawMessage
			if err = d.Decode(&child); err != nil {
				return err
			}
			if err = scan(child); err != nil {
				return err
			}
		}
		_, err = d.Token()
		return err
	}
	return nil
}
