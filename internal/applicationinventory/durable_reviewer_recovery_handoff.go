//go:build darwin || linux

package applicationinventory

import (
	"bytes"
	"context"
	"encoding/json"

	sc "lsp-trace/internal/inventorysuccessor/sourcecontinuation"
	cat "lsp-trace/internal/provisionalfeaturecatalog"
	"lsp-trace/internal/publication"
)

// validatedRecoveryDescriptions is confined to one verifyRecoveryPlan call.
// No value escapes that operation or enters a wire document. stateBytes owns the
// exact state used for reconstruction, including ordered descriptions/evidence;
// stateRef and root bind the capability as well as its content identity.
type validatedRecoveryDescriptions struct {
	root         *publication.Root
	stateRef     publication.StoredObject
	stateBytes   []byte
	descriptions []sc.InventoryDescriptionHandoff
}

func (h validatedRecoveryDescriptions) recheck(ctx context.Context, s DurableStore, stateRef publication.StoredObject, v durableInventoryState, b *cat.CallerBudgetV3) ([]sc.BoundSelectedDescriptionV3, error) {
	// Preserve the former second pass's ordering validation and cancellation.
	if err := validateDescriptionOrder(ctx, v, b); err != nil {
		return nil, err
	}
	raw, err := json.Marshal(v)
	if err != nil || h.root != s.Root || h.stateRef != stateRef || !bytes.Equal(h.stateBytes, raw) || len(h.descriptions) != len(v.Descriptions) {
		return nil, ErrReviewerRecoveryBinding
	}
	if err = b.Reserve(ctx, uint64(len(raw))*2); err != nil { // state encoding + comparison
		return nil, recoveryFailure(ctx, b, ErrReviewerRecoveryBudget)
	}
	out := make([]sc.BoundSelectedDescriptionV3, 0, len(h.descriptions))
	for _, disposition := range v.Report.Dispositions {
		if disposition.Status != "DESCRIBED_UNMATCHED" && disposition.Status != "DESCRIBED_WITH_MEMBERSHIP" {
			continue
		}
		i := len(out)
		var admission, evidence publication.StoredObject
		if len(v.PreparedAdmissions) == 2 {
			admission, evidence = v.PreparedAdmissions[i], v.Prepared[i]
		}
		d, err := h.descriptions[i].Recheck(ctx, s.Root, v.Descriptions[i], b, v.RunID, disposition.LeadID, admission, evidence)
		if err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, nil
}
