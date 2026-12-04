//go:build darwin || linux

package applicationinventory

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	cat "lsp-trace/internal/provisionalfeaturecatalog"
	"lsp-trace/internal/publication"
)

type mixedProposal struct {
	Schema, RunID, TaskID string
	Judgments             [2]publication.StoredObject
	Items                 [2]mixedDescribeItem
	Decision              cat.NativeDecisionV3
	Authority             int
	Accepted              bool
}

func (m *mixedDescribeCursor) groupRevision() string {
	raw, _ := json.Marshal([]any{"ordinary-group-input.v1", m.Parent, m.Items, m.Judgments})
	return cat.NativeDigestV3(raw)
}

// CallerGroup is a supplied-decision operation, not a native catalog capability.
func (s DurableStore) CallerGroup(ctx context.Context, run, task string, input func() ([]byte, error), read bool) (any, error) {
	bad := func() (any, error) { return nil, ErrDurableInventory }
	h, old, e := s.headContext(ctx, run)
	if e != nil || h.TaskID != task || h.MixedDescribe == nil {
		return bad()
	}
	m := h.MixedDescribe
	t, e := s.mixedTask(ctx, h, task)
	if e != nil {
		return bad()
	}
	if read {
		if t.Contract.Operations["proposal"] == nil || !mixedDebit(&h, mixedSubmitCost) {
			return bad()
		}
		m.ProposalReads++
		if _, e = s.change(ctx, old, h); e != nil {
			return bad()
		}
		b, e := publication.ReadObject(s.Root, "inventory-group-proposal-", *m.Proposal)
		return json.RawMessage(b), e
	}
	if t.Contract.Operations["propose"] == nil || input == nil || !mixedDebit(&h, mixedSealCost) {
		return bad()
	}
	m.GroupClaim = true
	claim, e := s.change(ctx, old, h)
	if e != nil {
		return bad()
	}
	// Only the winner consumes stdin. A body failure leaves the paid claim spent.
	answer, e := input()
	if e != nil || ctx.Err() != nil || len(answer) > 65536 {
		return bad()
	}
	var d cat.NativeDecisionV3
	if cat.DecodeNativeV3(answer, &d) != nil || d.Predecessor != m.groupRevision() || d.Actor != t.Actor || d.Reason == "" || len(d.Reason) > 4096 || d.Affected == nil || len(d.Affected) != 0 || d.Groups == nil || len(d.Groups) > 100 {
		return bad()
	}
	groups, members := map[string]bool{}, map[string]bool{}
	for _, g := range d.Groups {
		if g.ID == "" || len(g.ID) > 256 || groups[g.ID] || g.Label == "" || len(g.Label) > 4096 || g.Reason == "" || len(g.Reason) > 4096 || len(g.Members) == 0 || len(g.Members) > 2 {
			return bad()
		}
		groups[g.ID] = true
		for _, id := range g.Members {
			if members[id] || (id != m.Items[0].Evidence.ID && id != m.Items[1].Evidence.ID) {
				return bad()
			}
			members[id] = true
		}
	}
	for i, x := range m.Items {
		b, e := publication.ReadObject(s.Root, "inventory-caller-judgment-", m.Judgments[i])
		var j struct {
			Schema, RunID, TaskID, VerifiedRouteHeader string
			Item                                       mixedDescribeItem
			Authority                                  int
			Accepted                                   bool
		}
		if e != nil || json.Unmarshal(b, &j) != nil || j.Schema != "lsp-trace.ordinary-caller-judgment.v2" || j.RunID != run || j.TaskID != m.id(i) || j.Item != x || j.Authority != 0 || j.Accepted || j.VerifiedRouteHeader != fmt.Sprintf("mixed-describe.v2 %s %s %s sha256:%s", run, j.TaskID, x.Lead, x.Input.ID) {
			return bad()
		}
		a, e := publication.ReadObject(s.Root, "inventory-admission-", x.Admission)
		var adm ownedAdmissionRecord
		if e != nil || strictInventory(a, &adm) != nil || adm.Evidence != x.Evidence || adm.RunID != run || adm.LeadID != x.Lead {
			return bad()
		}
		if _, e = publication.ReadObject(s.Root, "inventory-evidence-", x.Evidence); e != nil {
			return bad()
		}
	}
	p := mixedProposal{Schema: "lsp-trace.ordinary-group-proposal.v1", RunID: run, TaskID: task, Judgments: m.Judgments, Items: m.Items, Decision: d}
	b, e := json.Marshal(p)
	if e != nil || len(b) > 128<<10 {
		return bad()
	}
	r, e := publication.StoreObject(s.Root, "inventory-group-proposal-", b)
	if e != nil {
		return bad()
	}
	back, e := publication.ReadObject(s.Root, "inventory-group-proposal-", r)
	if e != nil || !bytes.Equal(back, b) {
		return bad()
	}
	m.Proposal = &r
	h.Status = "PROPOSAL_RETAINED"
	if _, e = s.change(ctx, claim, h); e != nil {
		return bad()
	}
	return s.mixedTask(ctx, h, task)
}
