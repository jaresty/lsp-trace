package inventorysuccessor

import (
	"context"
	"encoding/json"
	"lsp-trace/internal/publication"
)

// Preparation only. Nothing in this chain is accepted by range service.
func (d *VerifiedFolderDenominator) PreparationAnchor(head string) (StagedNativePlan, int64, bool) {
	return d.prepPlan, d.prepDeadline, d.prepHead != "" && head == d.prepHead && d.prepPlan.Ranges > PreparedRouteThreshold()
}

// Read the single immutable input page named by the caller; no source or cursor effects.
func ReadNativePrepInput(r *publication.Root, run string, ref publication.StoredObject) (nativePage, error) {
	return ReadNativePrepInputContext(context.Background(), r, run, ref)
}

func ReadNativePrepInputContext(ctx context.Context, r *publication.Root, run string, ref publication.StoredObject) (nativePage, error) {
	var p nativePage
	if !ref.Valid() || ref.Bytes > 256<<10 {
		return p, ErrDiscoveryProvenance
	}
	b, e := publication.ReadObjectContext(ctx, r, nativePrefix, ref)
	if e != nil || json.Unmarshal(b, &p) != nil || p.Run != run || len(p.Rows) == 0 || len(p.Rows) > nativeRows {
		return nativePage{}, ErrDiscoveryProvenance
	}
	return p, nil
}
