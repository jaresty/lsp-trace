package inventory

import ()

// ApprovedGrouping identifies the last approved grouping, never a pending proposal.
type ApprovedGrouping struct {
	Candidate string
	Revision  Revision
}

// GroupIndexRow is an explicit metadata allowlist. GroupID is present on headers
// and members, including member-only pages. Label belongs only to group headers;
// Reviewed binds members and unassigned descriptions without delivering their bytes.
type GroupIndexRow struct {
	Kind     string
	GroupID  string           `json:",omitempty"`
	Label    string           `json:",omitempty"`
	Reviewed *ReviewedRequest `json:",omitempty"`
}

// GroupIndexView discovers current membership from the existing grouping replay.
// It is row-paginated, not hard byte/memory bounded or an atomic snapshot with
// subsequent Reviewed reads. Recheck the discovery revision when that matters.
type GroupIndexView struct {
	LastApprovedGrouping *ApprovedGrouping
	Stale                bool
	Pending              bool
	Qualification        string
	Delivery             string
	Rows                 []GroupIndexRow
	AdditionalReading    Selection
}
