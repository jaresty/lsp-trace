//go:build darwin || linux

package sourcecontinuation

import (
	"bytes"
	"context"
	"encoding/json"
	"reflect"

	"lsp-trace/internal/describerequest"
	dw "lsp-trace/internal/describeworker"
	"lsp-trace/internal/publication"
)

const RetainedWorkspaceEvidenceVersionV4 = "lsp-trace.retained-workspace-describe.v4"

// ParseRetainedWorkspaceReferenceEvidence dispatches only explicit evidence schemas.
// The V3 manifest is shared backing, not the Describe contract selector.
func ParseRetainedWorkspaceReferenceEvidence(raw []byte, run, lead string) (RetainedWorkspaceRootManifestV3, error) {
	var h struct{ Schema string }
	if json.Unmarshal(raw, &h) != nil {
		return RetainedWorkspaceRootManifestV3{}, ErrSelectedConsumerV3
	}
	switch h.Schema {
	case RetainedWorkspaceEvidenceVersionV3:
		return ParseRetainedWorkspaceReferenceEvidenceV3(raw, run, lead)
	case RetainedWorkspaceEvidenceVersionV4:
		return ParseRetainedWorkspaceReferenceEvidenceV4(raw, run, lead)
	}
	return RetainedWorkspaceRootManifestV3{}, ErrSelectedConsumerV3
}

func ParseRetainedWorkspaceReferenceEvidenceV4(raw []byte, run, lead string) (RetainedWorkspaceRootManifestV3, error) {
	var zero RetainedWorkspaceRootManifestV3
	var p mixedFolderEvidence
	if len(raw) == 0 || len(raw) > 1<<20 || durableStrict(raw, &p) != nil || p.Schema != RetainedWorkspaceEvidenceVersionV4 || p.RunID != run || p.LeadID != lead || !smallSelectedV3(p.Interpreter) || !p.Limits.Valid() {
		return zero, ErrSelectedConsumerV3
	}
	m, err := ValidateRetainedWorkspaceManifestV3(p.Trace, p.Unit, run, lead)
	if err != nil {
		return zero, err
	}
	q, err := describerequest.FormatRetainedWorkspaceReferenceRequestV4(p.Unit, p.Trace, p.Request.Envelope.DeadlineMS, 1<<20)
	if err != nil || !reflect.DeepEqual(q, p.Request) || p.Host.Pins.PromptSHA256 != "sha256:"+q.Envelope.InputSHA256 {
		return zero, ErrSelectedConsumerV3
	}
	expected := dw.ResponseHostV2{RequestRecordID: q.RecordID, MessageID: q.Envelope.MessageID, AttemptID: lead, Consumer: dw.ConsumerIdentityV2{Resolution: dw.ConsumerUnresolvedV2, AlternativeID: "OUTWARD_CONSUMER_UNRESOLVED"}, Pins: p.Host.Pins, Provenance: dw.HostProvenanceV2{PacketID: p.Unit.ID, RequestLineageIdentity: q.Lineage.LineageIdentity}, Custody: dw.HostCustodyV2{GraphDigest: p.Unit.ID, CaptureID: p.Unit.SessionID}}
	canonical, err := json.Marshal(p)
	if err != nil || !reflect.DeepEqual(expected, p.Host) || !bytes.Equal(raw, canonical) {
		return zero, ErrSelectedConsumerV3
	}
	return m, nil
}

// ReconcileRetainedWorkspaceEvidenceV4 only creates immutable data. The application
// owner must first claim the exact accepted task; this function issues no task.
func ReconcileRetainedWorkspaceEvidenceV4(ctx context.Context, root *publication.Root, ref publication.StoredObject, run, lead, actor string, limits dw.SuppliedResponseLimits, b *CallerBudgetV3) (publication.StoredObject, uint64, error) {
	bad := func(err error) (publication.StoredObject, uint64, error) { return publication.StoredObject{}, 0, err }
	if !ref.Valid() || b.Reserve(ctx, uint64(ref.Bytes)*8+32768) != nil {
		return bad(ErrSelectedConsumerV3)
	}
	raw, err := readRetainedReferenceObject(ctx, root, "inventory-evidence-", ref)
	if err != nil {
		return bad(err)
	}
	m, err := ParseRetainedWorkspaceReferenceEvidenceV3(raw, run, lead)
	if err != nil {
		return bad(err)
	}
	var p mixedFolderEvidence
	if durableStrict(raw, &p) != nil || p.Interpreter != actor || p.Limits != limits {
		return bad(ErrSelectedConsumerV3)
	}
	if err = replayRetainedReferenceStageV3(ctx, root, m, b); err != nil {
		return bad(err)
	}
	q, err := describerequest.FormatRetainedWorkspaceReferenceRequestV4(p.Unit, p.Trace, p.Request.Envelope.DeadlineMS, 1<<20)
	if err != nil {
		return bad(err)
	}
	return retainMixedSelectionSchema(ctx, root, run, lead, MixedFolderSelection{unit: p.Unit, request: q, trace: p.Trace}, actor, p.Host.Pins, limits, b, RetainedWorkspaceEvidenceVersionV4)
}
