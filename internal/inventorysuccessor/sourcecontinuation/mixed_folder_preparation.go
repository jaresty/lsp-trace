package sourcecontinuation

import (
	"context"
	"encoding/json"
	"lsp-trace/internal/describerequest"
	dw "lsp-trace/internal/describeworker"
	cat "lsp-trace/internal/provisionalfeaturecatalog"
	"lsp-trace/internal/publication"
	tp "lsp-trace/internal/targetpacket"
)

// Private data, never a serialized live owner. Both request identity and its
// frozen formatter deadline come from take's exact original selection.
type stagedMixedSelection struct {
	Run, Lead, RequestID string
	DeadlineMS           int
	Unit                 tp.PrivateSourceUnit
	Trace, Packet        json.RawMessage
}

func StageMixedFolderInput(ctx context.Context, root *publication.Root, run, lead, target string, batch *MixedFolderBatch, b *CallerBudgetV3) (publication.StoredObject, error) {
	var zero publication.StoredObject
	sel, e := batch.take(ctx, lead, target, b)
	if e != nil {
		return zero, e
	}
	u := sel.unit
	// Trace is already canonical encoder output from take. RawMessage enters
	// the same encoder unchanged. Independently bound all source strings at
	// sixfold JSON escaping plus fixed keys, numeric ranges and delimiters.
	n := len(run) + len(lead) + len(sel.request.RecordID) + len(u.Version) + len(u.ID) + len(u.InputID) + len(u.URI) + len(u.SourceDigest) + len(u.Revision) + len(u.Privacy) + len(u.Workspace) + len(u.SessionID) + len(u.DocumentVersion) + len(u.PositionEncoding) + len(u.SymbolID) + len(u.Body) + len(u.ClaimCeiling)
	upper := len(sel.trace) + len(sel.packet) + 6*n + 4096
	if b.Reserve(ctx, uint64(upper)) != nil {
		return zero, ErrSelectedConsumerV3
	}
	raw, e := json.Marshal(stagedMixedSelection{run, lead, sel.request.RecordID, sel.request.Envelope.DeadlineMS, u, sel.trace, sel.packet})
	if e != nil || len(raw) > upper || len(raw) > 1<<20 || b.Reserve(ctx, uint64(len(raw))*8+4096) != nil {
		return zero, ErrSelectedConsumerV3
	}
	return publication.StoreObject(root, "inventory-preparation-source-", raw)
}
func PrepareStagedFolderInput(ctx context.Context, root *publication.Root, ref publication.StoredObject, run, lead, actor string, pins dw.HostPinsV2, limits dw.SuppliedResponseLimits, b *CallerBudgetV3) (publication.StoredObject, uint64, error) {
	bad := func(e error) (publication.StoredObject, uint64, error) { return publication.StoredObject{}, 0, e }
	if !ref.Valid() || ref.Bytes > 1<<20 || b.Reserve(ctx, uint64(ref.Bytes)*24+32768) != nil {
		return bad(ErrSelectedConsumerV3)
	}
	raw, e := publication.ReadObject(root, "inventory-preparation-source-", ref)
	if e != nil {
		return bad(e)
	}
	var v stagedMixedSelection
	if durableStrict(raw, &v) != nil || v.Run != run || v.Lead != lead || v.Unit.ID != cat.NativeDigestV3(v.Trace) {
		return bad(ErrSelectedConsumerV3)
	}
	q, e := describerequest.FormatMixedFolderRequest(v.Unit, v.Packet, v.DeadlineMS, 1<<20)
	if e != nil || q.RecordID != v.RequestID {
		return bad(ErrSelectedConsumerV3)
	}
	return retainMixedSelection(ctx, root, run, lead, MixedFolderSelection{unit: v.Unit, request: q, trace: v.Trace}, actor, pins, limits, b)
}
