package inventory

import (
	json "encoding/json"
)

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

const groupIndexQualification = "PROVISIONAL; authority=0; accepted=false; completeness=UNKNOWN; absence=PROHIBITED; source=ANALYZED_VERSION_UNVERIFIED. Review is not semantic acceptance. Unassigned is not absent."

const groupIndexDelivery = "Current group/member/unassigned metadata only. Descriptions, source bodies, proposals, feedback and history: NOT DELIVERED, not absent or unavailable. Reviewed bindings retrieve last-approved descriptions separately; this is not an atomic membership snapshot with those reads. Recheck the discovery revision if needed. AdditionalReading retrieves full Grouping. Row pagination is not a hard byte or memory bound."

func groupIndexView(s snapshot, g GroupingView, p PageRequest) (*GroupIndexView, *PageInfo, error) {
	v := &GroupIndexView{
		Stale: g.Stale, Pending: groupPending(g),
		Qualification: groupIndexQualification, Delivery: groupIndexDelivery,
		Rows: []GroupIndexRow{}, AdditionalReading: Selection{Grouping: true},
	}
	if g.Reviewed != nil {
		v.LastApprovedGrouping = &ApprovedGrouping{Candidate: g.Reviewed.ID, Revision: g.Reviewed.Revision}
	}
	for _, group := range g.Groups {
		v.Rows = append(v.Rows, GroupIndexRow{Kind: "group", GroupID: group.ID, Label: group.Label})
		byID := make(map[string]ReviewedDescription, len(group.Descriptions))
		for _, d := range group.Descriptions {
			byID[d.Candidate] = d
		}
		for _, id := range group.Members {
			d := byID[id]
			v.Rows = append(v.Rows, GroupIndexRow{Kind: "member", GroupID: group.ID, Reviewed: &ReviewedRequest{Evidence: d.Evidence, Candidate: d.Candidate, Revision: d.Revision}})
		}
	}
	for _, d := range g.Unassigned {
		v.Rows = append(v.Rows, GroupIndexRow{Kind: "unassigned", Reviewed: &ReviewedRequest{Evidence: d.Evidence, Candidate: d.Candidate, Revision: d.Revision}})
	}
	raw, err := json.Marshal(persistedSnapshot(s))
	if err != nil {
		return nil, nil, err
	}
	start, end, page, err := pageWindow(p, "group-index", digest(raw), len(v.Rows))
	if err != nil {
		return nil, nil, err
	}
	v.Rows = v.Rows[start:end]
	return v, page, nil
}
