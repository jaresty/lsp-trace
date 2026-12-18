package sourcecontinuation

import (
	"bytes"
	"encoding/json"
	"reflect"

	"lsp-trace/internal/describerequest"
	dw "lsp-trace/internal/describeworker"
)

// ParseRetainedWorkspaceReferenceEvidenceV3 validates the bounded representation
// and every local identity join. It does not fetch shared data or claim a read.
func ParseRetainedWorkspaceReferenceEvidenceV3(raw []byte, run, lead string) (RetainedWorkspaceRootManifestV3, error) {
	var zero RetainedWorkspaceRootManifestV3
	var p mixedFolderEvidence
	if len(raw) == 0 || len(raw) > 1<<20 || durableStrict(raw, &p) != nil || p.Schema != RetainedWorkspaceEvidenceVersionV3 || p.RunID != run || p.LeadID != lead || !smallSelectedV3(p.Interpreter) || !p.Limits.Valid() {
		return zero, ErrSelectedConsumerV3
	}
	m, err := ValidateRetainedWorkspaceManifestV3(p.Trace, p.Unit, run, lead)
	if err != nil {
		return zero, err
	}
	q, err := describerequest.FormatRetainedWorkspaceReferenceRequest(p.Unit, p.Trace, p.Request.Envelope.DeadlineMS, 1<<20)
	if err != nil || !reflect.DeepEqual(q, p.Request) {
		return zero, ErrSelectedConsumerV3
	}
	pins := p.Host.Pins
	if pins.PromptSHA256 != "sha256:"+q.Envelope.InputSHA256 {
		return zero, ErrSelectedConsumerV3
	}
	expected := dw.ResponseHostV2{RequestRecordID: q.RecordID, MessageID: q.Envelope.MessageID, AttemptID: lead, Consumer: dw.ConsumerIdentityV2{Resolution: dw.ConsumerUnresolvedV2, AlternativeID: "OUTWARD_CONSUMER_UNRESOLVED"}, Pins: pins, Provenance: dw.HostProvenanceV2{PacketID: p.Unit.ID, RequestLineageIdentity: q.Lineage.LineageIdentity}, Custody: dw.HostCustodyV2{GraphDigest: p.Unit.ID, CaptureID: p.Unit.SessionID}}
	if !reflect.DeepEqual(expected, p.Host) {
		return zero, ErrSelectedConsumerV3
	}
	canonical, err := json.Marshal(p)
	if err != nil || !bytes.Equal(raw, canonical) {
		return zero, ErrSelectedConsumerV3
	}
	return m, nil
}
