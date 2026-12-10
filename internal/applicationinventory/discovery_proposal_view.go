//go:build darwin || linux

package applicationinventory

import (
	"context"
	sc "lsp-trace/internal/inventorysuccessor/sourcecontinuation"
	cat "lsp-trace/internal/provisionalfeaturecatalog"
	"lsp-trace/internal/publication"
)

// The verified store and committed state bind the compact proposal to the exact
// successor catalog and task. It is not a review input or publication permit.
type decisionStep struct {
	Phase, TaskID, InputDigest string
	Sequence                   int
}
type storedProposalView struct {
	Step          decisionStep
	Catalog, View publication.StoredObject
}

func observedDecision(h durableInventoryHead) decisionStep {
	return decisionStep{h.Phase, h.TaskID, "sha256:" + h.Input.ID, h.Sequence}
}

// All group strings originate in the bounded submitted decision. Allow 3x
// UTF-8 replacement, 6x JSON escaping and fixed seal/lineage metadata.
func decisionViewUpper(answer int) (int, bool) {
	if answer <= 0 || answer > 65536 {
		return 0, false
	}
	return 4096 + 18*answer, true
}
func decisionViewWrite(n int) uint64 { return uint64(n)*12 + 8192 }
func decisionViewRead(n int) uint64  { return uint64(n)*6 + 4096 }
func (s DurableStore) retainProposalView(ctx context.Context, b *sc.CallerBudgetV3, h durableInventoryHead, catalog publication.StoredObject, c cat.NativeCatalogV3, answer int) (*storedProposalView, error) {
	upper, ok := decisionViewUpper(answer)
	if !ok || h.Phase != "GroupDecision" || !catalog.Valid() {
		return nil, ErrDurableInventory
	}
	raw, e := c.ProposalProjectionBytes(ctx, upper)
	if e != nil {
		return nil, e
	}
	if e = b.Reserve(ctx, uint64(len(raw))*8+4096); e != nil {
		return nil, e
	}
	ref, e := publication.StoreObject(s.Root, "inventory-proposal-view-", raw)
	if e != nil {
		return nil, e
	}
	return &storedProposalView{observedDecision(h), catalog, ref}, nil
}
func (s DurableStore) projectFromProposalView(ctx context.Context, b *sc.CallerBudgetV3, h durableInventoryHead, v durableInventoryState, r Report, review []byte, stream *portableStream, fixtureSizing ...int) ([]byte, error) {
	p := v.ProposalView
	maxView, _ := decisionViewUpper(65536)
	proposalTask := h.PreviousTaskID
	if h.ProposalTaskID != "" {
		proposalTask = h.ProposalTaskID
	}
	if p == nil || h.RunID != v.RunID || h.Phase != "Reviewer" || p.Step.Phase != "GroupDecision" || p.Step.TaskID != proposalTask || p.Step.Sequence != h.Sequence-1 || p.Step.InputDigest != "sha256:"+v.Base.ID || p.Catalog != h.Input || p.Catalog != v.Proposed || !p.View.Valid() || p.View.Bytes > maxView {
		return nil, ErrDurableInventory
	}
	quote := decisionViewRead(p.View.Bytes) + discoveryProjectionCost(p.View.Bytes, len(review))
	if h.Completion.CommitmentReview {
		if stream == nil || stream.upper != h.Completion.StreamUpper {
			return nil, ErrDurableInventory
		}
		quote -= 2 * localInventoryBytes // replace legacy aggregate encoding allowance
		quote += streamProjectionQuote(stream.upper)
		quote += normalizedDisplayQuote(uint64(len(v.Descriptions)))
	}
	upper := h.Completion.OrdinaryV1Upper
	if len(fixtureSizing) == 1 {
		upper = fixtureSizing[0]
		if upper <= 0 {
			return nil, ErrDurableInventory
		}
	}
	if upper != 0 {
		if stream == nil || !stream.ordinaryV1 || stream.upper != upper || stream.rawMax != h.Completion.fixtureRawMax() || h.Completion.CommitmentReview {
			return nil, ErrDurableInventory
		}
		// Replace the aggregate v1 encoding allowance, retaining ordinary join
		// costs. The publication reservation still covers actual file bytes.
		var ok bool
		quote, ok = capacitySum(quote-2*localInventoryBytes, ordinaryV1ProjectionQuote(upper))
		if !ok {
			return nil, ErrDurableInventory
		}
	}
	println("projection reservation:", quote)
	if e := b.Reserve(ctx, quote); e != nil {
		return nil, e
	}
	raw, e := publication.ReadObject(s.Root, "inventory-proposal-view-", p.View)
	if e != nil {
		return nil, e
	}
	var view cat.ProposalProjectionV3
	if cat.DecodeNativeV3(raw, &view) != nil || view.Predecessor == "" || view.Actor != v.Interpreter {
		return nil, ErrDurableInventory
	}
	return projectReviewedInventory(r, h.RunID, view, review, []decisionStep{p.Step, observedDecision(h)}, stream)
}

// Charge the extra anchor and basis tables before normalizing the copy.
func normalizedDisplayQuote(items uint64) uint64 { return 4096 + items*2048 }
