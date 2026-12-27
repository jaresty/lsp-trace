package inventory

import (
	qt "lsp-trace/internal/adr0011querytarget"
	strings "strings"
	utf8 "unicode/utf8"
)

// ReviewedRequest binds one last-approved description, not the current task or
// content digest. Revision is the candidate's authored revision (starting at 1).
// Unknown evidence, malformed requests and records without approval are invalid;
// a different candidate/revision on an approved record is stale, not history access.
type ReviewedRequest struct {
	Evidence  EvidenceRef
	Candidate string
	Revision  Revision
}

// ReviewedSourceLocator is an explicit allowlist of source identity/provenance.
// It deliberately does not embed SourceUnit: Body and future evidence payloads
// must not become consumer content through an upstream schema addition.
// For reference-origin reads, ReadContext fills it from admitted task/root/source
// metadata after candidate/revision validation. ID is the evidence reference;
// InputID/SymbolID are the exact root ID. SourceDigest/Revision identify the whole
// retained file, not the selected fragment or description. Ranges and acquisition
// encoding are copied without reading bytes; Privacy remains unreported (empty).
// This does not strengthen the metadata-only validation qualification.
type ReviewedSourceLocator struct {
	Version, ID, InputID, URI, SourceDigest, Revision, Privacy, Workspace string
	SessionID, DocumentVersion, PositionEncoding, SymbolID                string
	Generation                                                            uint64
	DisplayRange, SelectionRange                                          qt.Range
	ClaimCeiling                                                          string
}

// ReviewedView delivers a whole last-approved description, not group membership
// or semantic acceptance. Compact means evidence bodies are omitted, not a hard
// byte bound: description and metadata have no pagination or arbitrary size cap.
// Description preserves exact submitted bytes (base64 in JSON).
type ReviewedView struct {
	Evidence          EvidenceRef
	Candidate         string
	Revision          Revision
	Description       []byte
	Bytes             int
	SHA256            string
	Source            ReviewedSourceLocator
	Task              Task
	Pending           bool
	Disposition       string
	Qualification     string
	Delivery          string
	AdditionalReading Selection
}

const reviewedDisposition = "LAST_APPROVED_DESCRIPTION;NOT_GROUP_MEMBERSHIP"

const reviewedQualification = "PROVISIONAL; authority=0; accepted=false; completeness=UNKNOWN; absence=PROHIBITED; source=ANALYZED_VERSION_UNVERIFIED. Review is not semantic acceptance."

const reviewedDelivery = "Whole exact last-approved description delivered. Source bodies, request transport, trace, shared context, detailed gaps and facet observations: NOT DELIVERED, not absent or unavailable. AdditionalReading retrieves original evidence. This view is not paginated or hard byte bounded."

func reviewedView(items []Item, q ReviewedRequest) (*ReviewedView, Item, error) {
	if strings.TrimSpace(string(q.Evidence)) == "" || !utf8.ValidString(string(q.Evidence)) || strings.TrimSpace(q.Candidate) == "" || !utf8.ValidString(q.Candidate) || q.Revision == 0 {
		return nil, Item{}, ErrInvalid
	}
	for _, it := range items {
		if it.Evidence.Ref != q.Evidence {
			continue
		}
		c := it.Reviewed
		if c == nil {
			return nil, Item{}, ErrInvalid
		}
		if c.ID != q.Candidate || c.Revision != q.Revision {
			return nil, Item{}, ErrStale
		}
		u := it.Evidence.Unit
		locator := ReviewedSourceLocator{
			Version: u.Version, ID: u.ID, InputID: u.InputID, URI: u.URI,
			SourceDigest: u.SourceDigest, Revision: u.Revision, Privacy: u.Privacy, Workspace: u.Workspace,
			SessionID: u.SessionID, DocumentVersion: u.DocumentVersion, PositionEncoding: u.PositionEncoding,
			SymbolID: u.SymbolID, Generation: u.Generation, DisplayRange: u.DisplayRange,
			SelectionRange: u.SelectionRange, ClaimCeiling: u.ClaimCeiling,
		}
		return &ReviewedView{
			Evidence: it.Evidence.Ref, Candidate: c.ID, Revision: c.Revision,
			Description: c.Description, Bytes: len(c.Description), SHA256: digest(c.Description),
			Source: locator, Task: it.Task, Pending: pending(it),
			Disposition: reviewedDisposition, Qualification: reviewedQualification, Delivery: reviewedDelivery,
			AdditionalReading: Selection{Evidence: []EvidenceRef{it.Evidence.Ref}},
		}, it, nil
	}
	return nil, Item{}, ErrInvalid
}
