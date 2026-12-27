package inventory

import (
	"strings"
	"unicode/utf8"
)

// ReviewedRequest selects exactly the last-approved candidate, not history or
// the pending correction. Exact submitted bytes are preserved.
type ReviewedRequest struct {
	Evidence  EvidenceRef
	Candidate string
	Revision  Revision
}

// ReviewedView is metadata-only. Every community member has an explicit source
// binding or unavailable reason, with native identity and position encoding.
// No scalar first-root locator is fabricated for a multi-root community.
type ReviewedView struct {
	Version                              string
	Evidence                             EvidenceRef
	Candidate                            string
	Revision                             Revision
	Description                          []byte
	Bytes                                int
	SHA256                               string
	Sources                              []ReferenceMember
	Task                                 Task
	Pending                              bool
	Disposition, Qualification, Delivery string
	AdditionalReading                    Selection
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
		return &ReviewedView{Version: ReferenceVersion, Evidence: q.Evidence, Candidate: c.ID, Revision: c.Revision, Description: c.Description, Bytes: len(c.Description), SHA256: digest(c.Description), Task: it.Task, Pending: pending(it), Disposition: reviewedDisposition, Qualification: reviewedQualification, Delivery: reviewedDelivery, AdditionalReading: Selection{Evidence: []EvidenceRef{q.Evidence}}}, it, nil
	}
	return nil, Item{}, ErrInvalid
}
