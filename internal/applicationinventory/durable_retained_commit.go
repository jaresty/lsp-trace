//go:build darwin || linux

package applicationinventory

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	is "lsp-trace/internal/inventorysuccessor"
	cat "lsp-trace/internal/provisionalfeaturecatalog"
	"lsp-trace/internal/publication"
	"time"
)

type retainedBatchRecord = is.InventoryRetainedRecordV1

// CompleteRetainedAcquisition accepts only the original-consuming successor's
// opaque result. Neither JSON descriptors nor a fresh/reopened head can recreate
// that result. Semantic Sequence, Admit and Seal are never involved.
func (s DurableStore) CompleteRetainedAcquisition(ctx context.Context, run, expected string, result is.InventoryRetainedResultV1) (InventoryJobStatus, error) {
	if ctx == nil || ctx.Err() != nil {
		return InventoryJobStatus{}, ErrDurableInventory
	}
	h, old, e := s.headContext(ctx, run)
	if e != nil || (h.Schema != retainedAcquisitionHeadVersion && h.Schema != is.InventoryLinuxHeadVersionV1) || cat.NativeDigestV3(old) != expected || h.Status != "CLAIMED" || h.Native == nil || h.Acquisition == nil || h.Acquisition.Slot == nil {
		return InventoryJobStatus{}, ErrDurableInventory
	}
	ctx, cancel := context.WithDeadline(ctx, time.Unix(0, h.Deadline))
	defer cancel()
	evidence, e := result.Take(ctx, s.Root, old)
	if e != nil {
		return InventoryJobStatus{}, e
	}
	if evidence.RunID != run || evidence.ParentHead != expected || evidence.Denominator != h.Acquisition.Denominator || evidence.BatchOrdinal != h.Native.Ordinal || len(evidence.Families) == 0 || len(evidence.Families) > 4098 {
		return InventoryJobStatus{}, ErrDurableInventory
	}
	if uint64(len(evidence.Families)) > ^uint64(0)-h.Acquisition.Next.Ordinal {
		return InventoryJobStatus{}, ErrDurableInventory
	}
	for i, f := range evidence.Families {
		if f.URI != h.Acquisition.Slot.URI || f.Ordinal != h.Acquisition.Next.Ordinal+uint64(i) || f.Ordinal < h.Acquisition.Next.Ordinal {
			return InventoryJobStatus{}, ErrDurableInventory
		}
	}
	record := retainedBatchRecord{Schema: is.InventoryRetainedPrefixSchemaV2(evidence.Schema), RunID: run, Index: h.Acquisition.Retained, Previous: h.Acquisition.Prefix, Evidence: evidence}
	raw, e := json.Marshal(record)
	if e != nil || len(raw) > 8<<20 {
		return InventoryJobStatus{}, ErrDurableInventory
	}
	ref, e := publication.StoreObject(s.Root, "inventory-retained-batch-", raw)
	if e != nil {
		return InventoryJobStatus{}, e
	}
	got, e := publication.ReadObject(s.Root, "inventory-retained-batch-", ref)
	if e != nil || !bytes.Equal(raw, got) {
		return InventoryJobStatus{}, ErrDurableInventory
	}
	a := *h.Acquisition
	n, objects, ok := is.InventoryRetainedRecordFootprintV1(ref.Bytes, evidence)
	if !ok || n > ^uint64(0)-a.HistoryBytes || objects > ^uint64(0)-a.HistoryObjects {
		return InventoryJobStatus{}, ErrDurableInventory
	}
	a.HistoryBytes += n
	a.HistoryObjects += objects
	a.Prefix = ref
	a.Retained++
	a.Unknown = a.Unknown || evidence.Unknown
	a.Slot = nil
	a.Next.Member++
	a.Next.Symbol = 0
	a.Next.Family = "SYMBOLS"
	a.Next.Ordinal += uint64(len(evidence.Families))
	h.Acquisition = &a
	h.Native = nil
	h.Status = "PARTIAL"
	h.TaskID = ""
	h.Deadline = 0
	next, e := encodeInventoryHead(h)
	if e != nil {
		return InventoryJobStatus{}, e
	}
	_, _, _, found, e := is.VerifyRetainedEnumerationMemberV1(ctx, s.Root, run, next, a.Next.Segment, a.Next.Member)
	if e != nil {
		return InventoryJobStatus{}, e
	}
	a.Done = !found
	next, e = encodeInventoryHead(h)
	if e != nil {
		return InventoryJobStatus{}, e
	}
	if !bytes.Equal(evidence.ReservationClaim, old) || result.ValidateTerminal(ctx, s.Root, record, ref, next) != nil {
		return InventoryJobStatus{}, ErrDurableInventory
	}
	if _, e = s.change(ctx, old, h); e != nil {
		return InventoryJobStatus{}, e
	}
	return s.JobStatus(ctx, run)
}

// InspectRetainedAcquisition purchases a NEW processing grant from this run's
// remaining allowance. expected binds the current head; requested must belong
// to its prefix (zero selects the latest acquisition record). Historical source
// leases are never renewed. All errors after reservation remain durably spent.
func (s DurableStore) InspectRetainedAcquisition(ctx context.Context, run, expected string, requested publication.StoredObject) (is.InventoryRetainedInspectionDataV1, error) {
	bad := func() (is.InventoryRetainedInspectionDataV1, error) {
		return is.InventoryRetainedInspectionDataV1{}, ErrDurableInventory
	}
	h, old, e := s.headContext(ctx, run)
	if e == nil && h.OrdinaryReader != nil && h.RetainedInput != nil && h.Status == "INPUT_ADMITTED" && cat.NativeDigestV3(old) == expected {
		return s.inspectOrdinary(ctx, h, old, requested)
	}
	if e != nil || (h.Schema != retainedAcquisitionHeadVersion && h.Schema != is.InventoryLinuxHeadVersionV1) || cat.NativeDigestV3(old) != expected || h.Acquisition == nil || h.Status != "PARTIAL" || h.Acquisition.Slot != nil || h.Acquisition.Inspection != nil || h.Native != nil || h.Acquisition.Retained == 0 || requested != (publication.StoredObject{}) && !requested.Valid() {
		return bad()
	}
	c, e := s.ownedConfig(h)
	if e != nil {
		return bad()
	}
	budget, v, e := retainedInspectionFunding(h, c)
	if e != nil {
		return is.InventoryRetainedInspectionDataV1{}, e
	}
	end := time.Now().Add(15 * time.Second)
	ctx, cancel := context.WithDeadline(ctx, end)
	defer cancel()
	nonce, e := newDurableID()
	if e != nil {
		return bad()
	}
	a := *h.Acquisition
	a.Inspection = &is.InventoryRetainedInspectionClaimV1{ParentHead: expected, Nonce: nonce, Prefix: a.Prefix, Requested: requested, Deadline: end.UnixNano()}
	a.HistoryH += budget.Required
	for i, n := range v {
		a.HistoryVector[i] += n
		a.Charged[i] += n
	}
	h.Acquisition = &a
	h.Status = "INSPECTING"
	h.TaskID = nonce
	h.Deadline = end.UnixNano()
	h.Used += budget.Required
	h.Work = h.Used * 32
	h.Packets++
	if !h.completionValid() {
		return bad()
	}
	claimed, e := encodeInventoryHead(h)
	if e != nil || len(claimed) > inventoryHeadLimit(h) {
		return bad()
	}
	proof, e := publication.CommitBoundFile(ctx, s.Root, inventoryHeadName(run), old, claimed)
	if e != nil {
		return is.InventoryRetainedInspectionDataV1{}, e
	}
	result, e := is.VerifyRetainedInspectionFromCommitV1(ctx, proof)
	if e != nil {
		return is.InventoryRetainedInspectionDataV1{}, e
	}
	data, receipt, e := result.Take(ctx, s.Root, claimed)
	if e != nil {
		return bad()
	}
	record := retainedBatchRecord{Schema: "lsp-trace.inventory-retained-prefix.v1", RunID: run, Kind: "INSPECTION", Index: a.Inspections, Previous: a.Prefix, Inspection: &receipt}
	if ctx.Err() != nil {
		return bad()
	}
	body, e := json.Marshal(record)
	if e != nil || len(body) > is.InventoryInspectionReceiptBytesV1 || ctx.Err() != nil {
		return bad()
	}
	ref, e := publication.StoreObject(s.Root, "inventory-retained-batch-", body)
	if e != nil || ctx.Err() != nil {
		return bad()
	}
	got, e := publication.ReadVerifiedBoundFileCheckedContext(ctx, s.Root, "inventory-retained-batch-"+ref.ID+".json", int64(ref.Bytes))
	if e != nil || !bytes.Equal(got, body) || ctx.Err() != nil {
		return bad()
	}
	if a.Inspections == ^uint64(0) || uint64(ref.Bytes) > ^uint64(0)-a.HistoryBytes || a.HistoryObjects == ^uint64(0) {
		return bad()
	}
	a.Inspections++
	a.Inspection = nil
	a.HistoryBytes += uint64(ref.Bytes)
	a.HistoryObjects++
	a.Prefix = ref
	h.Status = "PARTIAL"
	h.TaskID = ""
	h.Deadline = 0
	next, e := encodeInventoryHead(h)
	if e != nil || !h.completionValid() || result.ValidateTerminal(ctx, s.Root, record, ref, next) != nil {
		return bad()
	}
	if _, e = s.change(ctx, claimed, h); e != nil {
		return is.InventoryRetainedInspectionDataV1{}, e
	}
	data.Head = cat.NativeDigestV3(next)
	return data, nil
}

func retainedInspectionFunding(h durableInventoryHead, c OwnedInventoryConfig) (InventoryOperationBudget, [14]uint64, error) {
	var v [14]uint64
	if h.Acquisition == nil || c.AcquisitionLimits == nil || h.Packets >= 1<<20 {
		return InventoryOperationBudget{}, v, ErrDurableInventory
	}
	a := h.Acquisition
	if a.Inspections > ^uint64(0)-a.Retained {
		return InventoryOperationBudget{}, v, ErrDurableInventory
	}
	q, v, ok := is.InventoryRetainedInspectionQuoteForPolicyV3(a.Retained+a.Inspections, a.HistoryBytes, a.HistoryObjects, c.LinuxPolicy)
	if !ok || q > ^uint64(0)-a.HistoryH {
		return InventoryOperationBudget{}, v, ErrDurableInventory
	}
	b, ok := quoteInventoryOperation("inspect-retained", "H_LOGICAL_BYTES", h.acquisitionUsed(), h.Limit, q)
	if !ok {
		return b, v, ErrDurableInventory
	}
	if e := b.requireFunding(); e != nil {
		return b, v, e
	}
	spent, valid := retainedLinuxSpent(h)
	if !valid {
		return b, v, ErrDurableInventory
	}
	for i, n := range v {
		if n > ^uint64(0)-a.HistoryVector[i] {
			return b, v, ErrDurableInventory
		}
		if r := h.OrdinaryReader; r != nil && h.RetainedInput != nil {
			base := h.RetainedInput.Allocation[i]
			if base > ^uint64(0)-spent[i] {
				return b, v, ErrDurableInventory
			}
			spent[i] += base
			if n != 0 && r.Inspections > (^uint64(0)-spent[i])/n {
				return b, v, ErrDurableInventory
			}
			spent[i] += n * r.Inspections
		}
		x, ok := quoteInventoryOperation("inspect-retained", fmt.Sprintf("NATIVE_VECTOR_%02d", i), spent[i], c.AcquisitionLimits.Vector[i], n)
		if !ok {
			return b, v, ErrDurableInventory
		}
		if e := x.requireFunding(); e != nil {
			return x, v, e
		}
	}
	return b, v, nil
}
