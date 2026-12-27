package inventory

import (
	bytes "bytes"
	json "encoding/json"
	describerequest "lsp-trace/internal/describerequest"
	strictjson "lsp-trace/internal/strictjson"
	strings "strings"
	utf8 "unicode/utf8"
)

// Members are exact reviewed Candidate.IDs, never source or community IDs.
type Group = describerequest.Group

type GroupProposal struct {
	Groups              []Group
	RejectionConditions []string
	Uncertainty         string
}

type ReviewedDescription struct {
	Evidence    EvidenceRef
	Candidate   string
	Revision    Revision
	Description []byte          // Exact submitted bytes; JSON transports these losslessly as base64.
	Content     json.RawMessage // Readable JSON projection; formatting is not byte-exact.
}

type ReadableGroup struct {
	Group
	Descriptions []ReviewedDescription
}

type GroupRevision struct {
	Groups       []ReadableGroup // Historical membership with its exact reviewed description bytes.
	Reviewer     string
	Candidate    Candidate
	Decision     Decision
	Descriptions []ReviewedDescription
}

type GroupingView struct {
	Superseded              []Candidate `json:",omitempty"` // Pending proposals invalidated by description transitions.
	Feedback                *Decision   `json:",omitempty"`
	StructureReading        Selection
	StructuralQualification string
	Rejection               *Rejection `json:",omitempty"` // Latest rejected group proposal and exact feedback.
	Task                    Task
	Candidate               *Candidate
	Proposal                *GroupProposal
	Reviewed                *Candidate
	Groups                  []ReadableGroup // Current membership only; empty whenever Stale.
	Unassigned              []ReviewedDescription
	History                 []GroupRevision
	Stale                   bool
	Coverage                string
}

func groupPending(g GroupingView) bool {
	return g.Reviewed == nil || g.Candidate != nil || g.Stale || g.Feedback != nil && !g.Feedback.Approve
}

func groupTask(s snapshot, rev Revision, kind string) Task { return task(s.Run, "grouping", rev, kind) }

func reviewedDescriptions(items []Item) []ReviewedDescription {
	out := []ReviewedDescription{}
	for _, it := range items {
		if it.Reviewed != nil {
			c := it.Reviewed
			out = append(out, ReviewedDescription{Evidence: it.Evidence.Ref, Candidate: c.ID, Revision: c.Revision, Description: bytes.Clone(c.Description), Content: bytes.Clone(c.Description)})
		}
	}
	return out
}

func parseGroups(raw []byte, items []Item) (GroupProposal, error) {
	var p GroupProposal
	if len(raw) == 0 || !utf8.Valid(raw) || strictjson.RejectDuplicates(raw) != nil {
		return p, ErrInvalid
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if dec.Decode(&p) != nil || len(p.RejectionConditions) == 0 || strings.TrimSpace(p.Uncertainty) == "" {
		return p, ErrInvalid
	}
	for _, c := range p.RejectionConditions {
		if strings.TrimSpace(c) == "" {
			return p, ErrInvalid
		}
	}
	// JSON decoder accepts trailing bytes; require exactly one JSON value.
	if !json.Valid(raw) {
		return p, ErrInvalid
	}
	eligible := map[string]bool{}
	for _, it := range items {
		if it.Reviewed != nil && !pending(it) {
			eligible[it.Reviewed.ID] = true
		}
	}
	for _, g := range p.Groups {
		for _, id := range g.Members {
			if !eligible[id] {
				return p, ErrStale
			}
		}
	}
	if describerequest.ValidateGroupMembershipUnbounded(p.Groups, eligible) != nil {
		return p, ErrInvalid
	}
	return p, nil
}

func applyGroup(s snapshot, items []Item, g *GroupingView, r submission) error {
	if r.Task != g.Task.ID || r.Revision != g.Task.Revision {
		return ErrStale
	}
	a := r.Answer
	if strings.TrimSpace(a.Actor) == "" || !utf8.ValidString(a.Actor) || len(a.Description) != 0 {
		return ErrInvalid
	}
	if g.Task.Kind == "group-review" {
		c := g.Candidate
		if c == nil || a.Review == nil || len(a.Grouping) != 0 || a.Actor == c.Author || a.Review.Candidate != c.ID || strings.TrimSpace(a.Review.Reason) == "" || !utf8.ValidString(a.Review.Reason) {
			return ErrInvalid
		}
		if _, err := parseGroups(c.Description, items); err != nil {
			return err
		}
		g.Feedback = clone(a.Review)
		if a.Review.Approve {
			g.Reviewed = clone(c)
			g.History = append(g.History, GroupRevision{Reviewer: a.Actor, Candidate: *clone(c), Decision: *clone(a.Review), Descriptions: reviewedDescriptions(items)})
		} else {
			g.Rejection = &Rejection{Candidate: *clone(c), Feedback: *clone(a.Review)}
		}
		g.Candidate = nil
		g.Proposal = nil
		g.Task = groupTask(s, r.Revision+1, "group-propose")
	} else {
		if a.Review != nil {
			return ErrInvalid
		}
		p, err := parseGroups(a.Grouping, items)
		if err != nil {
			return err
		}
		raw, _ := json.Marshal(r)
		g.Candidate = &Candidate{ID: digest(raw), Revision: r.Revision, Author: a.Actor, Description: bytes.Clone(a.Grouping)}
		g.Proposal = &p
		g.Feedback = nil
		g.Task = groupTask(s, r.Revision, "group-review")
	}
	return nil
}

func replayWithGroups(s snapshot) ([]Item, GroupingView, error) {
	items := initial(s)
	g := GroupingView{Task: groupTask(s, 1, "group-propose"), Coverage: "PROVISIONAL; authority=0; accepted=false; completeness=UNKNOWN; absence=PROHIBITED. Structural communities are nominations, not semantic groups. Unassigned is not absent."}
	seen := map[TaskID]bool{}
	for _, r := range s.Submissions {
		if seen[r.Task] {
			return nil, g, ErrInvalid
		}
		if r.Task == g.Task.ID {
			if err := applyGroup(s, items, &g, r); err != nil {
				return nil, g, err
			}
		} else {
			if err := apply(s, items, r); err != nil {
				return nil, g, err
			}
			// Any description transition invalidates the pending grouping assignment.
			// Reviewed history remains immutable and dependency staleness is explicit.
			if g.Candidate != nil {
				g.Superseded = append(g.Superseded, *clone(g.Candidate))
			}
			g.Candidate = nil
			g.Proposal = nil
			g.Task = groupTask(s, g.Task.Revision+1, "group-propose")
		}
		seen[r.Task] = true
	}
	g.StructureReading = Selection{Structure: true}
	if s.Batch.Structure != nil {
		g.StructuralQualification = s.Batch.Structure.Qualification
	}
	renderGroups(items, &g)
	return items, g, nil
}

func renderGroups(items []Item, g *GroupingView) {
	eligible := map[string]bool{}
	for _, it := range items {
		if it.Reviewed != nil && !pending(it) {
			eligible[it.Reviewed.ID] = true
		}
	}
	// Render every immutable approved revision separately. Historical members
	// must never leak into current Groups after a description correction.
	for i := range g.History {
		h := &g.History[i]
		var p GroupProposal
		_ = json.Unmarshal(h.Candidate.Description, &p)
		byID := map[string]ReviewedDescription{}
		for _, d := range h.Descriptions {
			byID[d.Candidate] = d
		}
		for _, group := range p.Groups {
			row := ReadableGroup{Group: group}
			for _, id := range group.Members {
				row.Descriptions = append(row.Descriptions, byID[id])
			}
			h.Groups = append(h.Groups, row)
		}
	}
	if g.Reviewed != nil {
		last := g.History[len(g.History)-1].Groups
		for _, group := range last {
			for _, id := range group.Members {
				if !eligible[id] {
					g.Stale = true
				}
			}
		}
		if !g.Stale {
			g.Groups = last
		}
	}
	grouped := map[string]bool{}
	for _, group := range g.Groups {
		for _, id := range group.Members {
			grouped[id] = true
		}
	}
	// Include the last reviewed content even while its correction is pending.
	// Stale means no active groups, so all current reviewed IDs are unassigned.
	for _, d := range reviewedDescriptions(items) {
		if !grouped[d.Candidate] {
			g.Unassigned = append(g.Unassigned, d)
		}
	}
}
