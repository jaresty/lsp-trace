//go:build darwin || linux

package applicationinventory

import is "lsp-trace/internal/inventorysuccessor"

// Shape-only adapter selected solely by the V3 marker. Independent consumers
// check that marker against the immutable configuration. Subtract exactly the
// checked V3 supplement from a disposable copy before the unchanged V1 shape
// validator; never alter stored charges, limits, history, or legacy semantics.
func retainedOriginalV3LegacyShape(h durableInventoryHead) (durableInventoryHead, bool) {
	if h.Acquisition == nil || h.Acquisition.Batches == 0 {
		return h, true
	}
	a := *h.Acquisition
	oldH, oldV, oldOK := is.InventoryRetainedBatchQuoteV1(a.BatchQueries)
	newH, newV, newOK := is.InventoryRetainedBatchQuoteForPolicyV3(a.BatchQueries, &is.InventoryLinuxConfigV1{OriginalRetention: is.InventoryOriginalRetentionPolicyV3})
	if !oldOK || !newOK || newH < oldH {
		return h, false
	}
	delta := newH - oldH
	if delta != 0 && a.Batches > h.Used/delta {
		return h, false
	}
	h.Used -= a.Batches * delta
	h.Work = 32 * h.Used
	for i, n := range newV {
		if n < oldV[i] {
			return h, false
		}
		d := n - oldV[i]
		if d != 0 && a.Batches > a.Charged[i]/d {
			return h, false
		}
		a.Charged[i] -= a.Batches * d
	}
	h.Acquisition = &a
	return h, true
}
