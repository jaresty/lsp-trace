//go:build darwin || linux

package applicationinventory

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	pa "lsp-trace/internal/partitionaccounting"
	"regexp"

	is "lsp-trace/internal/inventorysuccessor"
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
	return projectReviewedInventory(r, run, cat.ProposalProjectionV3{Revision: p.Revision, Actor: p.Actor, Reason: p.Reason, Groups: p.Groups}, review, nil, nil)
}

// Run the independent JSON oracle only after the sizing writer admits the model.
func encodeOrdinaryFixtureParity(stream *portableStream, d discoveryInventory, dst io.Writer) error {
	stream.model = d
	n, digest, err := stream.pass(stream.ctx, dst)
	if err != nil {
		return err
	}
	oracle, err := json.Marshal(d)
	if err != nil || !validFixtureSizingBytes(len(oracle), stream.upper) || len(oracle) != n || cat.NativeDigestV3(oracle) != digest {
		return fmt.Errorf("%w: ASSERT_ORDINARY_V1_PROJECTED_PARITY", ErrDurableInventory)
	}
	stream.bytes, stream.digest = n, digest
	return nil
}

func projectReviewedInventory(r Report, run string, p cat.ProposalProjectionV3, review []byte, steps []decisionStep, stream *portableStream) ([]byte, error) {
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
	// Detach the portable rows before adding evidence references; never edit the receipt.
	if a := d.PartitionAccounting; a != nil {
		cp := *a
		cp.Ranges = append([]pa.Range(nil), a.Ranges...)
		for i, r := range cp.Ranges {
			if r.Candidates != nil {
				rows := *r.Candidates
				rows.Rows = append([]pa.Candidate(nil), rows.Rows...)
				cp.Ranges[i].Candidates = &rows
			}
		}
		d.PartitionAccounting = &cp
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
		if stream != nil && !stream.ordinaryV1 {
			if ev.ID == "" || members[ev.ID].Anchor != "" || len(ev.MixedTrace) == 0 || cat.NativeDigestV3(ev.MixedTrace) != ev.Unit.ID {
				return nil, ErrDurableInventory
			}
			linkCandidateEvidence(d.PartitionAccounting, ev)
			members[ev.ID] = discoveryMember{Anchor: fmt.Sprintf("item-%d", i+1), Evidence: ev.ID}
			continue
		}
		item, e := projectEvidenceItem(ev)
		if e != nil {
			return nil, e
		}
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
			linkCandidateEvidence(d.PartitionAccounting, ev)
		}
	}
	// Evidence matching above needs the private URI. Only the detached export
	// rows lose it; their frozen member path, ordinals and digest remain.
	if a := d.PartitionAccounting; a != nil {
		for _, r := range a.Ranges {
			if r.Candidates != nil {
				for i := range r.Candidates.Rows {
					r.Candidates.Rows[i].URI = ""
				}
			}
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
	if stream != nil && stream.ordinaryV1 {
		return nil, encodeOrdinaryFixtureParity(stream, d, io.Discard)
	}
	if stream != nil {
		d.Schema = "lsp-trace.ordinary-discovery-inventory.v2"
		groups := make([]portableGroup, 0, len(d.Groups))
		for _, g := range d.Groups {
			v := portableGroup{ID: g.ID, Name: g.Name, Description: g.Description}
			for _, m := range g.Members {
				v.Members = append(v.Members, m.Anchor)
			}
			groups = append(groups, v)
		}
		d.Groups = nil
		// Membership indexes are global. Values below are produced in evidence order;
		// neither pass builds a projected item map nor joins all trace encodings.
		section := func(f func(cat.SelectedEvidenceV3) (any, error)) streamEntries {
			return func(yield func(string, any) error) error {
				for i, ev := range c.Evidence {
					v, e := f(ev)
					if e != nil {
						return e
					}
					if e = yield(fmt.Sprintf("item-%d", i+1), v); e != nil {
						return e
					}
				}
				return nil
			}
		}
		bases := map[string]string{}
		index := map[string]string{}
		items := section(func(ev cat.SelectedEvidenceV3) (any, error) {
			item, e := projectEvidenceItem(ev)
			if e != nil {
				return nil, e
			}
			basis := item.Observation.Basis
			k := index[basis]
			if k == "" {
				if stream.bytes != 0 {
					return nil, ErrDurableInventory
				}
				k = fmt.Sprintf("basis-%d", len(bases)+1)
				index[basis] = k
				bases[k] = basis
			}
			item.Observation.Basis = k
			return item, nil
		})
		type explanation struct {
			*portableExplanation
			Items streamEntries
		}
		stream.model = struct {
			*discoveryInventory
			Groups                   []portableGroup
			Explanation              explanation
			MixedTraces, EvidenceIDs streamEntries
			ObservationBases         map[string]string
		}{&d, groups, explanation{x, items}, section(func(ev cat.SelectedEvidenceV3) (any, error) { return ev.MixedTrace, nil }), section(func(ev cat.SelectedEvidenceV3) (any, error) { return ev.ID, nil }), bases}
		var e error
		stream.bytes, stream.digest, e = stream.pass(stream.ctx, io.Discard)
		return nil, e
	}
	raw, e := json.Marshal(d)
	if e != nil || len(raw) > localInventoryBytes {
		return nil, ErrDurableInventory
	}
	return raw, nil
}

// Link only the exact selected source from the retained range trace, not a name or file match.
func linkCandidateEvidence(a *pa.Coverage, ev cat.SelectedEvidenceV3) {
	if a == nil {
		return
	}
	var trace struct{ LeadID, Target string }
	if json.Unmarshal(ev.MixedTrace, &trace) != nil || trace.Target == "" {
		return
	}
	u := ev.Unit
	for i := range a.Ranges {
		r := &a.Ranges[i]
		if r.Candidates == nil || r.Observation == "" {
			continue
		}
		var match *pa.Candidate
		for j := range r.Candidates.Rows {
			c := &r.Candidates.Rows[j]
			if trace.LeadID != is.PartitionLeadID(r.Ordinal, trace.Target) && trace.LeadID != fmt.Sprintf("range-%06d-suffix-%d-%s", r.Ordinal, c.Ordinal, trace.Target) {
				continue
			}
			if c.Outcome != "CONFIRMED" || c.URI != u.URI || fmt.Sprintf("sha256:%x", c.SourceDigest) != u.SourceDigest {
				continue
			}
			d, s := c.Declaration, c.Selection
			if d.Start.Line != u.DisplayRange.Start.Line || d.Start.Character != u.DisplayRange.Start.Character || d.End.Line != u.DisplayRange.End.Line || d.End.Character != u.DisplayRange.End.Character || s.Start.Line != u.SelectionRange.Start.Line || s.Start.Character != u.SelectionRange.Start.Character || s.End.Line != u.SelectionRange.End.Line || s.End.Character != u.SelectionRange.End.Character {
				continue
			}
			if match != nil {
				return
			}
			match = c
		}
		if match != nil {
			match.Evidence = ev.ID
			return
		}
	}
}

func projectEvidenceItem(ev cat.SelectedEvidenceV3) (portableItem, error) {
	var rec struct {
		Canonical json.RawMessage `json:"canonical_semantic"`
	}
	if json.Unmarshal(ev.Record, &rec) != nil || len(rec.Canonical) == 0 {
		return portableItem{}, ErrDurableInventory
	}
	input, e := json.Marshal(struct{ Unit any }{ev.Unit})
	if e != nil {
		return portableItem{}, e
	}
	receipt, e := json.Marshal(struct{ Judgment json.RawMessage }{rec.Canonical})
	if e != nil {
		return portableItem{}, e
	}
	item, e := makePortableItem(ev.Unit.Workspace, input, receipt)
	if e != nil {
		return portableItem{}, e
	}
	attributeDiscoverySelection(&item.Observation, ev.Unit.Body)
	return item, nil
}
