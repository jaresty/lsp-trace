//go:build darwin || linux

package applicationinventory

import (
	"context"
	is "lsp-trace/internal/inventorysuccessor"
	"lsp-trace/internal/publication"
	"time"
)

// Inspection records spending on the reader, never advancing the immutable
// acquisition prefix to which the admission is bound. A failed read stays paid.
func (s DurableStore) inspectOrdinary(ctx context.Context, h durableInventoryHead, old []byte, requested publication.StoredObject) (is.InventoryRetainedInspectionDataV1, error) {
	var zero is.InventoryRetainedInspectionDataV1
	if _, err := s.ordinaryTask(ctx, h, ""); err != nil {
		return zero, err
	}
	var parent []byte
	if !retainedPreparerParent(h, &parent) || requested != (publication.StoredObject{}) && requested != h.Acquisition.Prefix {
		return zero, ErrDurableInventory
	}
	c, e := s.ownedConfig(h)
	if e != nil {
		return zero, e
	}
	q, _, e := retainedInspectionFunding(h, c)
	if e != nil {
		return zero, e
	}
	end := time.Now().Add(15 * time.Second)
	ctx, cancel := context.WithDeadline(ctx, end)
	defer cancel()
	h.OrdinaryReader.Inspections++
	h.OrdinaryReader.InspectDeadline = end.UnixNano()
	h.Used += q.Required
	h.Work = 32 * h.Used
	h.Packets++
	after, e := encodeInventoryHead(h)
	if e != nil || len(after) > inventoryHeadLimit(h) || !h.completionValid() {
		return zero, ErrDurableInventory
	}
	proof, e := publication.CommitBoundFile(ctx, s.Root, inventoryHeadName(h.RunID), old, after)
	if e != nil {
		return zero, e
	}
	return is.InspectAdmittedOriginals(ctx, proof, parent)
}
