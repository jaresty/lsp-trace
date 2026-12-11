package applicationinventory

import (
	"context"
	"encoding/json"
	"fmt"
	is "lsp-trace/internal/inventorysuccessor"
	sc "lsp-trace/internal/inventorysuccessor/sourcecontinuation"
	"lsp-trace/internal/lsp"
	pa "lsp-trace/internal/partitionaccounting"
	cat "lsp-trace/internal/provisionalfeaturecatalog"
	"lsp-trace/internal/publication"
	"lsp-trace/sessionruntime"
)

// StageCandidateOriginal transfers only the current operation's owned batch.
// Leave A's body allowance fully charged; spend at most half the unused body
// slice on B's transfer, leaving the other half for bounded verification.
func StageCandidateOriginal(ctx context.Context, r *publication.Root, run string, c is.RangeCapture, owner sessionruntime.PrivateDiscoveryOwnedMethods, rows []pa.Candidate, priorBytes int) ([]publication.StoredObject, error) {
	var zero []publication.StoredObject
	raw, e := readCaptureReceipt(ctx, r, run, 0, c)
	var rec rangeReceipt
	if e != nil || json.Unmarshal(raw, &rec) != nil || rec.Run != run {
		return zero, ErrDurableInventory
	}
	left := 1 << 20
	for _, s := range rec.Slots {
		if s.Source.Bytes < 0 || s.Source.Bytes > left {
			return zero, ErrDurableInventory
		}
		left -= s.Source.Bytes
	}
	left -= len(raw)
	if left <= 0 {
		return zero, ErrDurableInventory
	}
	end, ok := ctx.Deadline()
	summary, live := owner.FolderSummary()
	if !ok || !live || len(rows) == 0 || len(rows) > 16 || summary.Count() != len(rows) {
		return zero, fmt.Errorf("singleton owned selection unavailable: %w", ErrDurableInventory)
	}
	b, e := cat.NewReservedCompletionStep(end, uint64(left)*16, c.Used, 0)
	if e != nil {
		return zero, e
	}
	batch, e := sc.OpenMixedFolderBatch(ctx, owner, b)
	if e != nil {
		return zero, e
	}
	refs := make([]publication.StoredObject, 0, len(rows))
	remaining := left/2 - priorBytes
	if remaining <= 0 {
		return zero, ErrDurableInventory
	}
	for i, row := range rows {
		target := summary.ID(i)
		lead := fmt.Sprintf("range-%06d-suffix-%d-%s", 0, row.Ordinal, target)
		ref, e := sc.StageMixedFolderInput(ctx, r, run, lead, target, batch, b)
		if e != nil {
			return zero, e
		}
		if !ref.Valid() || ref.Bytes > remaining {
			return zero, ErrDurableInventory
		}
		data, e := publication.ReadObject(r, "inventory-preparation-source-", ref)
		var v struct {
			Run, Lead, RequestID string
			Trace                json.RawMessage
			Unit                 struct {
				ID, URI, SourceDigest        string
				SelectionRange, DisplayRange lsp.Range
			}
		}
		var tr struct{ Target, LeadID string }
		if e != nil || json.Unmarshal(data, &v) != nil || v.Run != run || v.Lead != lead || v.RequestID == "" || v.Unit.ID != cat.NativeDigestV3(v.Trace) || json.Unmarshal(v.Trace, &tr) != nil || tr.Target != target || tr.LeadID != lead || v.Unit.URI != row.URI || v.Unit.SourceDigest != fmt.Sprintf("sha256:%x", row.SourceDigest) || v.Unit.SelectionRange != row.Selection || v.Unit.DisplayRange != row.Declaration {
			return zero, ErrDurableInventory
		}
		remaining -= ref.Bytes
		refs = append(refs, ref)
	}
	return refs, nil
}
