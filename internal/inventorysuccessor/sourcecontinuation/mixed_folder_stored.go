package sourcecontinuation

import (
	"context"
	"lsp-trace/internal/acquisition"
	"lsp-trace/internal/programc"
	"lsp-trace/internal/publication"
	"lsp-trace/sessionruntime"
)

type StoredQuery struct {
	Query    sessionruntime.PrivateDiscoveryGroupingQuery
	Wire     int64
	Original publication.StoredObject
}
type storedBatchView struct {
	session sessionruntime.SessionLeaseRequest
	queries []StoredQuery
	root    *publication.Root
	arcs    []byte // canonical value retained by this batch, never a provider handle
	arcRef  []byte // encoded reference in this root
}

func (x *MixedFolderBatch) queryCount() int {
	if x.stored != nil {
		return len(x.stored.queries)
	}
	return x.owner.GroupingQueryCount()
}
func (x *MixedFolderBatch) query(i int) (sessionruntime.PrivateDiscoveryGroupingQuery, bool) {
	if x.stored != nil {
		if i < 0 || i >= len(x.stored.queries) {
			return sessionruntime.PrivateDiscoveryGroupingQuery{}, false
		}
		return x.stored.queries[i].Query, true
	}
	return x.owner.GroupingQuery(i)
}

// OpenStoredFolderBatch has no provider, session manager or take capability.
func OpenStoredFolderBatch(ctx context.Context, root *publication.Root, r acquisition.Result, lease sessionruntime.SessionLeaseRequest, queries []StoredQuery, b *CallerBudgetV3) (*MixedFolderBatch, error) {
	x := &MixedFolderBatch{stored: &storedBatchView{session: lease, queries: queries, root: root}, remaining: map[string]int{}, documents: map[int]mixedDocument{}}
	for i, v := range queries {
		if v.Query.Method != "textDocument/documentSymbol" {
			continue
		}
		if !v.Original.Valid() || b.Reserve(ctx, uint64(v.Original.Bytes)) != nil {
			return nil, ErrSelectedConsumerV3
		}
		raw, e := publication.ReadObject(root, "folder-original-", v.Original)
		if e != nil {
			return nil, e
		}
		d, e := decodeMixedDocument(raw, lease, v.Query.URI)
		if e != nil || v.Wire != int64(d.pair.Key.ID) {
			return nil, ErrSelectedConsumerV3
		}
		x.documents[i] = d
	}
	w, e := programc.ProjectFolderMixed(r, 1)
	if e != nil {
		return nil, e
	}
	x.w = w
	for i, t := range r.Targets {
		if _, dup := x.remaining[t.Requested.ID]; dup {
			return nil, ErrSelectedConsumerV3
		}
		x.remaining[t.Requested.ID] = i
	}
	return x, nil
}
