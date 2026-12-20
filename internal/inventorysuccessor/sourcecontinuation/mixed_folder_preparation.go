package sourcecontinuation

import (
	"bytes"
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
	if batch.stored != nil && batch.stored.root != root {
		return zero, ErrSelectedConsumerV3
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
	return publication.StoreObjectContext(ctx, root, "inventory-preparation-source-", raw)
}

// shareArcs finishes the stored trace encoding before take assigns its identity.
func (s *storedBatchView) shareArcs(ctx context.Context, root *publication.Root, trace []byte, b *CallerBudgetV3) ([]byte, error) {
	const field = `,"SharedPartitionArcs":`
	const next = `,"ReferenceGaps":`
	i := bytes.Index(trace, []byte(field))
	if root != s.root || i < 0 || ctx.Err() != nil {
		return nil, ErrSelectedConsumerV3
	}
	i += len(field)
	n := bytes.Index(trace[i:], []byte(next))
	if n <= 0 {
		return nil, ErrSelectedConsumerV3
	}
	value := trace[i : i+n]
	// A StoredObject's JSON representation exceeds a null or empty array.
	if len(s.arcRef) == 0 && (bytes.Equal(value, []byte("null")) || bytes.Equal(value, []byte("[]"))) {
		return trace, nil
	}
	if len(s.arcRef) == 0 {
		if b.Reserve(ctx, uint64(n)*9+4096) != nil {
			return nil, ErrSelectedConsumerV3
		}
		ref, err := publication.StoreObject(root, "folder-partition-arcs-", value)
		if err != nil {
			return nil, err
		}
		s.arcRef, err = json.Marshal(ref)
		if err != nil {
			return nil, err
		}
		s.arcs = bytes.Clone(value)
	} else if !bytes.Equal(value, s.arcs) {
		return nil, ErrSelectedConsumerV3
	}
	if len(s.arcRef) >= n {
		return trace, nil
	}
	copy(trace[i:], s.arcRef)
	end := i + len(s.arcRef)
	return trace[:end+copy(trace[end:], trace[i+n:])], nil
}

func PrepareStagedFolderInput(ctx context.Context, root *publication.Root, ref publication.StoredObject, run, lead, actor string, pins dw.HostPinsV2, limits dw.SuppliedResponseLimits, b *CallerBudgetV3) (publication.StoredObject, uint64, error) {
	bad := func(e error) (publication.StoredObject, uint64, error) { return publication.StoredObject{}, 0, e }
	if !ref.Valid() || ref.Bytes > 1<<20 || b.Reserve(ctx, uint64(ref.Bytes)*24+32768) != nil {
		return bad(ErrSelectedConsumerV3)
	}
	raw, e := publication.ReadObjectContext(ctx, root, "inventory-preparation-source-", ref)
	if e != nil {
		return bad(e)
	}
	var v stagedMixedSelection
	if durableStrict(raw, &v) != nil || v.Run != run || v.Lead != lead {
		return bad(ErrSelectedConsumerV3)
	}
	e = verifyMixedTrace(ctx, root, v.Trace, v.Unit.ID, b)
	if e != nil {
		return bad(e)
	}
	if ctx.Err() != nil {
		return bad(ErrSelectedConsumerV3)
	}
	q, e := describerequest.FormatMixedFolderRequest(v.Unit, v.Packet, v.DeadlineMS, 1<<20)
	if e != nil || q.RecordID != v.RequestID {
		return bad(ErrSelectedConsumerV3)
	}
	return retainMixedSelection(ctx, root, run, lead, MixedFolderSelection{unit: v.Unit, request: q, trace: v.Trace}, actor, pins, limits, b)
}

// Verify both the canonical bytes and their shared object without changing the
// trace subsequently bound into durable Describe evidence.
func verifyMixedTrace(ctx context.Context, root *publication.Root, trace json.RawMessage, id string, b *CallerBudgetV3) error {
	if ctx.Err() != nil || cat.NativeDigestV3(trace) != id {
		return ErrSelectedConsumerV3
	}
	const marker = `"SharedPartitionArcs":`
	start := bytes.Index(trace, []byte(marker+`{`))
	if start >= 0 {
		start += len(marker)
		n := bytes.IndexByte(trace[start:], '}') + 1
		var ref publication.StoredObject
		if n == 0 || durableStrict(trace[start:start+n], &ref) != nil || !ref.Valid() || ref.Bytes > 1<<20 || len(trace)-n+ref.Bytes > 1<<20 || b.Reserve(ctx, uint64(ref.Bytes)*24) != nil {
			return ErrSelectedConsumerV3
		}
		arcs, err := publication.ReadObject(root, "folder-partition-arcs-", ref)
		if err != nil {
			return err
		}
		if arcs[0] != '[' || !json.Valid(arcs) {
			return ErrSelectedConsumerV3
		}
	}
	return ctx.Err()
}
