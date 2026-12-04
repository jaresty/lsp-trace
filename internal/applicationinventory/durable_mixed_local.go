//go:build darwin || linux

package applicationinventory

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"lsp-trace/internal/publication"
	"path/filepath"
)

const localPrefix = "inventory-local-provisional-"

type localMember struct {
	Anchor                        string `json:",omitempty"`
	File                          string
	Evidence, Judgment, Admission publication.StoredObject
}
type localGroup struct {
	ID, Name, Description string
	Members               []localMember
}

// LocalInventory describes recorded caller decisions, not accepted features.
type LocalInventory struct {
	Groups                []localGroup
	Schema, Status, RunID string
	Review, Proposal      publication.StoredObject
	Authority             int
	Accepted              bool
	Completeness          string
	Explanation           *portableExplanation `json:",omitempty"`
}

func (s DurableStore) attachLocal(t *DurableTask, ref publication.StoredObject, inv *LocalInventory) {
	t.Inventory = inv
	t.InventoryPath = filepath.Join(s.Directory, localPrefix+ref.ID+".json")
	t.Summary = fmt.Sprintf("%d groups in local provisional inventory: %s", len(inv.Groups), t.InventoryPath)
}

// projectLocal is entered only within a reserved write or verification slice.
// Follow the exact stored references, never consult the moved source tree.
func (s DurableStore) projectLocal(h durableInventoryHead, p mixedProposal) (*LocalInventory, error) {
	m := h.MixedDescribe
	if p.Schema != "lsp-trace.ordinary-caller-review.v1" || p.RunID != h.RunID || p.TaskID != h.TaskID || p.Decision.Predecessor != "sha256:"+m.Proposal.ID || p.Items != m.Items || p.Judgments != m.Judgments || p.Authority != 0 || p.Accepted {
		return nil, ErrDurableInventory
	}
	proposalRaw, e := publication.ReadObject(s.Root, "inventory-group-proposal-", *m.Proposal)
	if e != nil {
		return nil, e
	}
	inv := &LocalInventory{Groups: []localGroup{}, Schema: "lsp-trace.ordinary-local-inventory.v1", Status: "PROVISIONAL", RunID: h.RunID, Review: *m.Review, Proposal: *m.Proposal, Completeness: "UNKNOWN"}
	cfg, e := s.ownedConfig(h)
	if e != nil || cfg.AcquisitionLimits == nil {
		return nil, ErrDurableInventory
	}
	portable := cfg.AcquisitionLimits.PortableInventory
	if portable {
		inv.Schema = "lsp-trace.ordinary-local-inventory.v2"
		inv.Explanation = &portableExplanation{Items: map[string]portableItem{}, AuditNote: "RunID, Review, Proposal, Evidence, Judgment and Admission identify optional external audit records; the explanation does not require them."}
	}
	attributed := cfg.AcquisitionLimits.AttributedInventory
	if attributed {
		if cfg.Enumeration.Selection == nil {
			return nil, ErrDurableInventory
		}
		inv.Schema = "lsp-trace.ordinary-local-inventory.v3"
		inv.Explanation.FileSemantics = "workspace-relative display label; not an open path"
	}
	byID := map[string]localMember{}
	for i, x := range m.Items {
		var judgment []byte
		for _, v := range []struct {
			prefix string
			ref    publication.StoredObject
		}{{"inventory-caller-judgment-", m.Judgments[i]}, {"inventory-admission-", x.Admission}, {"inventory-evidence-", x.Evidence}} {
			data, e := publication.ReadObject(s.Root, v.prefix, v.ref)
			if v.prefix == "inventory-caller-judgment-" {
				judgment = data
			}
			if e != nil {
				return nil, e
			}
		}
		raw, e := publication.ReadObject(s.Root, "inventory-input-", x.Input)
		var in struct{ Unit struct{ ID, URI string } }
		if e != nil || json.Unmarshal(raw, &in) != nil || in.Unit.ID != x.Unit || in.Unit.URI == "" {
			return nil, ErrDurableInventory
		}
		member := localMember{File: in.Unit.URI, Evidence: x.Evidence, Judgment: m.Judgments[i], Admission: x.Admission}
		if portable {
			var item portableItem
			var e error
			if attributed {
				item, e = projectPortableItem(cfg.Enumeration.Workspace, raw, judgment, cfg.Enumeration.Selection)
			} else {
				item, e = makePortableItem(cfg.Enumeration.Workspace, raw, judgment)
			}
			if e != nil {
				return nil, e
			}
			member.Anchor = fmt.Sprintf("item-%d", i+1)
			member.File = item.File
			inv.Explanation.Items[member.Anchor] = item
		}
		byID[x.Evidence.ID] = member
	}
	for _, g := range p.Decision.Groups {
		out := localGroup{ID: g.ID, Name: g.Label, Description: g.Reason}
		for _, id := range g.Members {
			member, ok := byID[id]
			if !ok {
				return nil, ErrDurableInventory
			}
			out.Members = append(out.Members, member)
		}
		inv.Groups = append(inv.Groups, out)
	}
	if portable {
		if e := inv.finishExplanation(proposalRaw, p, byID); e != nil {
			return nil, e
		}
	}
	return inv, nil
}

// LocalResult verifies the committed object and its projection, without creating one.
func (s DurableStore) LocalResult(ctx context.Context, run, task, rev string) (json.RawMessage, error) {
	h, old, e := s.headContext(ctx, run)
	if e != nil || h.MixedDescribe == nil || task != h.TaskID {
		return nil, ErrDurableInventory
	}
	m := h.MixedDescribe
	t, e := s.mixedTask(ctx, h, task)
	if e != nil || t.Contract.Operations["local-result"] == nil || rev != "sha256:"+m.Review.ID || !mixedDebit(&h, mixedSealCost) {
		return nil, ErrDurableInventory
	}
	m.LocalReads++
	if _, e = s.change(ctx, old, h); e != nil {
		return nil, e
	}
	raw, e := publication.ReadObject(s.Root, "inventory-caller-review-", *m.Review)
	var p mixedProposal
	if e != nil || strictInventory(raw, &p) != nil {
		return nil, ErrDurableInventory
	}
	inv, e := s.projectLocal(h, p)
	if e != nil {
		return nil, e
	}
	want, e := json.Marshal(inv)
	if e != nil {
		return nil, e
	}
	got, e := publication.ReadObject(s.Root, localPrefix, *m.Local)
	if e != nil || !bytes.Equal(got, want) || ctx.Err() != nil {
		return nil, ErrDurableInventory
	}
	return got, nil
}
