//go:build darwin || linux

package applicationinventory

import (
	"context"
	"encoding/json"
	"fmt"
	pa "lsp-trace/internal/partitionaccounting"
	"regexp"

	sc "lsp-trace/internal/inventorysuccessor/sourcecontinuation"
	cat "lsp-trace/internal/provisionalfeaturecatalog"
)

// A native description does not have the mixed pipeline's admission and
// judgment objects. Keep its own evidence identity, never synthetic receipts.
type discoveryMember struct{ Anchor, File, Evidence string }
type discoveryGroup struct {
	ID, Name, Description string
	Members               []discoveryMember
}
type discoveryInventory struct {
	DecisionSteps                                                   []decisionStep             `json:",omitempty"`
	MixedTraces                                                     map[string]json.RawMessage `json:",omitempty"`
	PartitionAccounting                                             *pa.Coverage               `json:",omitempty"`
	Schema, RunID, Status, Completeness, Feature, Consumer, Absence string
	Authority                                                       int
	Accepted                                                        bool
	ReviewMode                                                      cat.ReviewModeV3
	ReviewIdentity, ProposalRevision, ReviewedRevision              string
	UntouchedGaps                                                   []string
	Dispositions                                                    []Disposition
	Groups                                                          []discoveryGroup
	Explanation                                                     portableExplanation
	EvidenceIDs                                                     map[string]string
}

var selectedIdentifier = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,127}$`)

// No language policy is retained here. Quote only the identifier bytes at an
// actual provider selection within a single bounded ASCII display range. This
// establishes spelling, not a parsed declaration, call, or consumer.
func attributeDiscoverySelection(o *portableObservation, body string) {
	o.Status = "UNKNOWN"
	o.Identifier = ""
	o.SoleCallSpelling = ""
	o.Basis = "Provider-reported zero-based ranges. No attributable excerpt; no absence or target is inferred."
	if len(body) > 4096 || o.Start.Line != o.End.Line || o.Start.Character < 0 || o.End.Character-o.Start.Character != len(body) || o.SelectionStart.Line != o.Start.Line || o.SelectionEnd.Line != o.Start.Line {
		return
	}
	for i := 0; i < len(body); i++ {
		if body[i] < 32 || body[i] > 126 {
			return
		}
	}
	start, end := o.SelectionStart.Character-o.Start.Character, o.SelectionEnd.Character-o.Start.Character
	if start < 0 || end <= start || end > len(body) || !selectedIdentifier.MatchString(body[start:end]) {
		return
	}
	o.Status = "OBSERVED_SELECTION_SPELLING"
	o.Identifier = body[start:end]
	o.Excerpt = body[start:end]
	o.Basis = "Exact selection-range spelling in captured source; not a verified behavior, consumer or runtime target."
}

func discoveryProjectionCost(proposed, reviewed int) uint64 {
	return 16*(uint64(proposed)+uint64(reviewed)) + 2*localInventoryBytes + 16384
}

func projectDiscoveryInventory(ctx context.Context, b *sc.CallerBudgetV3, r Report, run string, proposal, review []byte) ([]byte, error) {
	// Charge parsing, per-item projection, bounded encoding and detached copies
	// inside the permanently claimed review slice, before reading or allocating.
	if e := b.Reserve(ctx, discoveryProjectionCost(len(proposal), len(review))); e != nil {
		return nil, e
	}
	var p cat.NativeCatalogWireV3
	if cat.DecodeNativeV3(proposal, &p) != nil {
		return nil, ErrDurableInventory
	}
	return projectReviewedInventory(r, run, cat.ProposalProjectionV3{Revision: p.Revision, Actor: p.Actor, Reason: p.Reason, Groups: p.Groups}, review, nil, false)
}
func projectReviewedInventory(r Report, run string, p cat.ProposalProjectionV3, review []byte, steps []decisionStep, compact bool) ([]byte, error) {
	var c cat.NativeCatalogWireV3
	if cat.DecodeNativeV3(review, &c) != nil || p.Revision != c.Predecessor || c.Revision != r.CatalogRevision || c.Authority != 0 || c.Accepted || c.ReviewMode != r.ReviewMode || !portableText(p.Reason) || !portableText(c.Reason) {
		return nil, ErrDurableInventory
	}
	d := discoveryInventory{
		DecisionSteps: steps, Schema: "lsp-trace.ordinary-discovery-inventory.v1", RunID: run, Status: c.Status, Completeness: c.Completeness,
		Feature: c.Feature, Consumer: c.Consumer, Absence: c.Absence, Authority: c.Authority, Accepted: c.Accepted,
		ReviewMode: c.ReviewMode, ReviewIdentity: c.ReviewIdentity, ProposalRevision: p.Revision, ReviewedRevision: c.Revision,
		PartitionAccounting: r.PartitionAccounting, UntouchedGaps: r.UntouchedGaps, Dispositions: r.Dispositions, Groups: []discoveryGroup{}, EvidenceIDs: map[string]string{},
	}
	x := &d.Explanation
	x.Items = map[string]portableItem{}
	x.ProposedGroups = []portableGroup{}
	x.ProposalRole = p.Actor
	x.ReviewRole = c.Actor
	x.ProposalReason = p.Reason
	x.ReviewReason = c.Reason
	x.AffectedProposalGroups = c.Affected
	x.FileSemantics = "workspace-relative display label; not an open path"
	x.AuditNote = "Caller-supplied judgments and sequential review are unauthenticated. Evidence identifiers are optional audit references."
	members := map[string]discoveryMember{}
	for i, ev := range c.Evidence {
		var rec struct {
			Canonical json.RawMessage `json:"canonical_semantic"`
		}
		if json.Unmarshal(ev.Record, &rec) != nil || len(rec.Canonical) == 0 {
			return nil, ErrDurableInventory
		}
		input, e := json.Marshal(struct{ Unit any }{ev.Unit})
		if e != nil {
			return nil, e
		}
		receipt, e := json.Marshal(struct{ Judgment json.RawMessage }{rec.Canonical})
		if e != nil {
			return nil, e
		}
		item, e := makePortableItem(ev.Unit.Workspace, input, receipt)
		if e != nil {
			return nil, e
		}
		attributeDiscoverySelection(&item.Observation, ev.Unit.Body)
		anchor := fmt.Sprintf("item-%d", i+1)
		members[ev.ID] = discoveryMember{anchor, item.File, ev.ID}
		x.Items[anchor] = item
		d.EvidenceIDs[anchor] = ev.ID
		if len(ev.MixedTrace) > 0 {
			if cat.NativeDigestV3(ev.MixedTrace) != ev.Unit.ID {
				return nil, ErrDurableInventory
			}
			if d.MixedTraces == nil {
				d.MixedTraces = map[string]json.RawMessage{}
			}
			d.MixedTraces[anchor] = ev.MixedTrace
		}
	}
	for _, decision := range []struct {
		groups   []cat.NativeGroupV3
		reviewed bool
	}{{p.Groups, false}, {c.Groups, true}} {
		for _, g := range decision.groups {
			if !portableText(g.ID) || !portableText(g.Label) || !portableText(g.Reason) {
				return nil, ErrDurableInventory
			}
			pg := portableGroup{ID: g.ID, Name: g.Label, Description: g.Reason}
			rg := discoveryGroup{ID: g.ID, Name: g.Label, Description: g.Reason}
			for _, id := range g.Members {
				m, ok := members[id]
				if !ok {
					return nil, ErrDurableInventory
				}
				pg.Members = append(pg.Members, m.Anchor)
				rg.Members = append(rg.Members, m)
			}
			if decision.reviewed {
				d.Groups = append(d.Groups, rg)
			} else {
				x.ProposedGroups = append(x.ProposedGroups, pg)
			}
		}
	}
	var raw []byte
	var e error
	if compact {
		// v2 normalizes only presentation data. An anchor names both the item
		// (including its file) and EvidenceIDs entry. Trace bytes are unchanged.
		d.Schema = "lsp-trace.ordinary-discovery-inventory.v2"
		groups := make([]portableGroup, 0, len(d.Groups))
		for _, g := range d.Groups {
			v := portableGroup{ID: g.ID, Name: g.Name, Description: g.Description}
			for _, m := range g.Members {
				if d.EvidenceIDs[m.Anchor] != m.Evidence || x.Items[m.Anchor].File != m.File {
					return nil, ErrDurableInventory
				}
				v.Members = append(v.Members, m.Anchor)
			}
			groups = append(groups, v)
		}
		bases := map[string]string{}
		index := map[string]string{}
		for i := range c.Evidence {
			a := fmt.Sprintf("item-%d", i+1)
			item := x.Items[a]
			basis := item.Observation.Basis
			key := index[basis]
			if key == "" {
				key = fmt.Sprintf("basis-%d", len(bases)+1)
				index[basis] = key
				bases[key] = basis
			}
			item.Observation.Basis = key
			x.Items[a] = item
		}
		raw, e = json.Marshal(struct {
			*discoveryInventory
			Groups           []portableGroup
			ObservationBases map[string]string
		}{&d, groups, bases})
	} else {
		raw, e = json.Marshal(d)
	}
	if e != nil || len(raw) > localInventoryBytes {
		return nil, ErrDurableInventory
	}
	return raw, nil
}
