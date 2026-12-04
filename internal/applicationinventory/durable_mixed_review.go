//go:build darwin || linux

package applicationinventory

import (
	"bytes"
	"context"
	"encoding/json"
	cat "lsp-trace/internal/provisionalfeaturecatalog"
	"lsp-trace/internal/publication"
	"slices"
)

// The route identifies a proposal, not a person. The single-use claim precedes
// stdin ingestion; reads and a competing claim cannot reuse the same head CAS.
func (s DurableStore) CallerReview(ctx context.Context, run, task, revision, operation string, input func() ([]byte, error)) (any, error) {
	bad := func() (any, error) { return nil, ErrDurableInventory }
	h, old, e := s.headContext(ctx, run)
	if e != nil || task != h.TaskID || h.MixedDescribe == nil {
		return bad()
	}
	m := h.MixedDescribe
	t, e := s.mixedTask(ctx, h, task)
	if e != nil || (operation != "review" && operation != "review-decision") || t.Contract.Operations[operation] == nil || m.Proposal == nil || revision != "sha256:"+m.Proposal.ID {
		return bad()
	}
	const prefix = "inventory-caller-review-"
	if operation == "review-decision" {
		if !mixedDebit(&h, mixedSubmitCost) {
			return bad()
		}
		m.ProposalReads++
		if _, e = s.change(ctx, old, h); e != nil {
			return bad()
		}
		raw, e := publication.ReadObject(s.Root, prefix, *m.Review)
		return json.RawMessage(raw), e
	}
	cfg, e := s.ownedConfig(h)
	if e != nil || cfg.AcquisitionLimits == nil {
		return bad()
	}
	cost := mixedSealCost
	if cfg.AcquisitionLimits.LocalInventory {
		m.LocalClaim = true
		cost += mixedSealCost
	}
	if input == nil || !mixedDebit(&h, cost) {
		return bad()
	}
	m.ReviewClaim = true
	h.Status = "UNCERTAIN_SPENT"
	claim, e := s.change(ctx, old, h)
	if e != nil {
		return bad()
	}
	raw, e := input()
	if e != nil || len(raw) > 65536 || ctx.Err() != nil {
		return bad()
	}
	b, e := publication.ReadObject(s.Root, "inventory-group-proposal-", *m.Proposal)
	var p mixedProposal
	if e != nil || strictInventory(b, &p) != nil || p.Schema != "lsp-trace.ordinary-group-proposal.v1" || p.RunID != run || p.TaskID != task || p.Items != m.Items || p.Judgments != m.Judgments || p.Accepted || p.Authority != 0 {
		return bad()
	}
	var d cat.NativeDecisionV3
	if cat.DecodeNativeV3(raw, &d) != nil || d.Actor != t.Actor || d.Predecessor != revision || d.Reason == "" || len(d.Reason) > 4096 || d.Groups == nil || len(d.Groups) > 100 || d.Affected == nil || len(d.Affected) > 100 {
		return bad()
	}
	next := map[string]cat.NativeGroupV3{}
	seen := map[string]bool{}
	for _, g := range d.Groups {
		if _, ok := next[g.ID]; ok || g.ID == "" || len(g.ID) > 256 || g.Label == "" || len(g.Label) > 4096 || g.Reason == "" || len(g.Reason) > 4096 || len(g.Members) == 0 || len(g.Members) > 2 {
			return bad()
		}
		for _, id := range g.Members {
			if seen[id] || (id != m.Items[0].Evidence.ID && id != m.Items[1].Evidence.ID) {
				return bad()
			}
			seen[id] = true
		}
		next[g.ID] = g
	}
	changed := map[string]bool{}
	for _, g := range p.Decision.Groups {
		n, ok := next[g.ID]
		a, b := slices.Clone(n.Members), slices.Clone(g.Members)
		slices.Sort(a)
		slices.Sort(b)
		if !ok || n.Label != g.Label || n.Reason != g.Reason || !slices.Equal(a, b) {
			changed[g.ID] = true
		}
	}
	for _, id := range d.Affected {
		if !changed[id] {
			return bad()
		}
		delete(changed, id)
	}
	if len(changed) != 0 {
		return bad()
	}
	p.Schema = "lsp-trace.ordinary-caller-review.v1"
	p.Decision = d
	b, e = json.Marshal(p)
	if e != nil || len(b) > 128<<10 {
		return bad()
	}
	r, e := publication.StoreObject(s.Root, prefix, b)
	if e != nil {
		return bad()
	}
	back, e := publication.ReadObject(s.Root, prefix, r)
	if e != nil || !bytes.Equal(back, b) {
		return bad()
	}
	m.Review = &r
	var inventory *LocalInventory
	if m.LocalClaim {
		inventory, e = s.projectLocal(h, p)
		if e != nil {
			return bad()
		}
		raw, e := json.Marshal(inventory)
		if e != nil || len(raw) > 128<<10 {
			return bad()
		}
		ref, e := publication.StoreObject(s.Root, localPrefix, raw)
		if e != nil {
			return bad()
		}
		m.Local = &ref
	}
	h.Phase, h.Status = "Reviewed", "REVIEW_RETAINED"
	if _, e = s.change(ctx, claim, h); e != nil {
		return bad()
	}
	t, e = s.mixedTask(ctx, h, task)
	if e != nil {
		return bad()
	}
	if inventory != nil {
		s.attachLocal(&t, *m.Local, inventory)
	}
	return t, nil
}
