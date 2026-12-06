//go:build darwin || linux

package inventorysuccessor

import (
	"bytes"
	"context"
	cat "lsp-trace/internal/provisionalfeaturecatalog"
	"lsp-trace/internal/publication"
	"time"
)

type admittedInspectionReader struct {
	ID                        string
	Input                     publication.StoredObject
	Spent, Pages, Inspections uint64
	InspectDeadline           int64
}

// InspectAdmittedOriginals consumes a real, exact-head debit CAS. The frozen
// historical predecessor is data, not authority. Validate its digest and the
// full acquisition transition chain before releasing any original bytes.
func InspectAdmittedOriginals(ctx context.Context, proof publication.BoundFileCommit, parent []byte) (InventoryRetainedInspectionDataV1, error) {
	var zero InventoryRetainedInspectionDataV1
	bad := ErrPrivateDiscoveryOperationV2
	root, selector, before, after, e := proof.Take(ctx)
	if e != nil {
		return zero, e
	}
	p, pf, e := inventoryParentDecodeContextV1(ctx, before)
	if e != nil {
		return zero, bad
	}
	h, hf, e := inventoryParentDecodeContextV1(ctx, after)
	if e != nil {
		return zero, bad
	}
	var g RetainedPreparerClaim
	var prev, r admittedInspectionReader
	if h.Schema != InventoryRetainedHeadVersionV1 || h.Phase != "RetainedPreparation" || h.Status != "INPUT_ADMITTED" || h.Sequence != 1 || !h.Input.Valid() || h.Native != nil || h.Selected != nil || !h.State.Valid() || h.State.Bytes > 65536 || h.Limit > 1<<40 || selector != "inventory-run-"+h.RunID+".json" || retainedDecodeContextV1(ctx, hf["RetainedInput"], &g, true) != nil || retainedDecodeContextV1(ctx, pf["OrdinaryReader"], &prev, true) != nil || retainedDecodeContextV1(ctx, hf["OrdinaryReader"], &r, true) != nil || !r.Input.Valid() || !hashV2("sha256:"+r.ID) || r.Inspections == 0 || r.Inspections != prev.Inspections+1 {
		return zero, bad
	}
	end := time.Unix(0, r.InspectDeadline)
	if !time.Now().Before(end) || time.Until(end) > 15*time.Second {
		return zero, bad
	}
	ctx, cancel := retainedVerificationContextV1(ctx, end)
	defer cancel()
	prev.Inspections, prev.InspectDeadline = r.Inspections, r.InspectDeadline
	if prev != r {
		return zero, bad
	}
	for _, k := range []string{"OrdinaryReader", "Used", "Work", "Packets"} {
		delete(pf, k)
		delete(hf, k)
	}
	if !retainedFieldsEqualContextV1(ctx, pf, hf) {
		return zero, bad
	}
	orig, of, e := inventoryParentDecodeContextV1(ctx, parent)
	if e != nil || g.Parent != cat.NativeDigestV3(parent) || orig.RunID != h.RunID || g.RunID != h.RunID || orig.State != h.State || orig.Limit != h.Limit || orig.Phase != "RetainedAcquisition" || orig.Status != "PARTIAL" {
		return zero, bad
	}
	a, e := retainedProgressContextV1(ctx, of)
	if e != nil || !bytes.Equal(hf["Acquisition"], of["Acquisition"]) || a.Retained != 1 || a.Inspections != 0 || !a.Done || g.Prefix != a.Prefix {
		return zero, bad
	}
	q, v, ok := InventoryRetainedInspectionQuoteV1(1, a.HistoryBytes, a.HistoryObjects)
	prep, allocation := RetainedPreparerQuote()
	if !ok || q == 0 || g.H != prep || g.Allocation != allocation || !g.Output.Valid() || p.acquisitionUsed() > h.Limit || q > p.acquisitionRemaining() || h.Used != p.Used+q || h.Work != 32*h.Used || p.Packets >= 1<<20 || h.Packets != p.Packets+1 {
		return zero, bad
	}
	// Reconcile absolute scalar spending against the authenticated parent as
	// well as the relative debit. Forging a lower starting balance must not
	// purchase a read. Subtraction is bounded at each step.
	remaining := h.Used
	for _, charge := range []uint64{orig.Used, prep, g.CallerBytes, r.Spent} {
		if charge > remaining {
			return zero, bad
		}
		remaining -= charge
	}
	if remaining/q != r.Inspections || remaining%q != 0 || orig.Packets > h.Packets || r.Inspections > h.Packets-orig.Packets || r.Pages > h.Packets-orig.Packets-r.Inspections || h.Packets-orig.Packets-r.Inspections-r.Pages != 2 {
		return zero, bad
	}
	raw, e := publication.ReadVerifiedBoundFileCheckedContext(ctx, root, "inventory-owned-config-"+h.State.ID+".json", int64(h.State.Bytes))
	var c retainedConfigV1
	if e != nil || cat.NativeDigestV3(raw) != "sha256:"+h.State.ID || retainedDecodeContextV1(ctx, raw, &c, false) != nil || !inventoryRetainedConfigMatchesHeadV1(h.Schema, c) || c.AcquisitionLimits == nil || !c.AcquisitionLimits.PrepareFirst || c.BudgetBytes != h.Limit {
		return zero, bad
	}
	for i, n := range v {
		lim := c.AcquisitionLimits.Vector[i]
		if a.Charged[i] > lim || allocation[i] > lim-a.Charged[i] || n != 0 && r.Inspections > (lim-a.Charged[i]-allocation[i])/n {
			return zero, bad
		}
	}
	members, e := retainedEnumerationMembersV1(ctx, root, h.RunID, parent)
	if e != nil {
		return zero, e
	}
	capture := &retainedInspectionCaptureV1{requested: a.Prefix}
	if verifyRetainedHistoryV1(ctx, root, parent, c, members, capture) != nil || !capture.found {
		return zero, bad
	}
	current, e := publication.ReadVerifiedBoundFileCheckedContext(ctx, root, selector, int64(len(after)))
	if e != nil || !bytes.Equal(current, after) || ctx.Err() != nil {
		return zero, bad
	}
	capture.data.RunID = h.RunID
	capture.data.Prefix = a.Prefix
	capture.data.Head = cat.NativeDigestV3(after)
	capture.data.Qualification = "RETAINED_CHAIN_AND_ARTIFACT_BINDINGS_VERIFIED; historical bytes, not renewed originals or semantic admission"
	return capture.data, nil
}
