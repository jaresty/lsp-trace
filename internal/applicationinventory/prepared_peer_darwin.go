package applicationinventory

import (
	"context"
	"encoding/json"
	"lsp-trace/internal/censusacquisition"
	is "lsp-trace/internal/inventorysuccessor"
	"lsp-trace/internal/lsp"
	cat "lsp-trace/internal/provisionalfeaturecatalog"
	"lsp-trace/internal/publication"
	"lsp-trace/sessionruntime"
	"sync/atomic"
	"time"
)

type PreparedOrdinal struct {
	taken *atomic.Bool
	store DurableStore
	h     durableInventoryHead
	after []byte
	proof publication.BoundFileCommit
}

func (s DurableStore) ClaimPreparedOrdinal(ctx context.Context, run, head string) (*PreparedOrdinal, error) {
	h, b, e := s.headContext(ctx, run)
	if e != nil || cat.NativeDigestV3(b) != head || !h.preparedOrdinalReady() {
		return nil, ErrDurableInventory
	}
	x := h.NativePrep
	ctx, cancel := context.WithDeadline(ctx, time.Unix(0, x.Deadline))
	defer cancel()
	q := is.PreparedPeerHead{}
	if h.PreparedPeer != nil {
		q = *h.PreparedPeer
	}
	debit := is.PreparedPeerCost(q.Next, x.Plan.SourceDebit)
	q.Spent = true
	q.Debit += debit
	h.PreparedPeer = &q
	h.Used += debit
	h.Work = h.Used * 32
	a, e := encodeInventoryHead(h)
	if e != nil || len(a) > inventoryHeadLimit(h) || !retainedAcquisitionHeadValid(h) {
		return nil, ErrDurableInventory
	}
	proof, e := publication.CommitBoundFile(ctx, s.Root, inventoryHeadName(run), b, a)
	if e != nil {
		return nil, e
	}
	return &PreparedOrdinal{taken: new(atomic.Bool), store: s, h: h, after: a, proof: proof}, nil
}
func (o *PreparedOrdinal) Options() ([]byte, time.Time) {
	return append([]byte(nil), o.h.NativePrep.Options...), time.Unix(0, o.h.NativePrep.Deadline)
}
func (o *PreparedOrdinal) Execute(ctx context.Context, makeRange func(int, []sessionruntime.PrivateDiscoveryMember) (sessionruntime.PrivateDiscoveryConstruction, error), discover func([]censusacquisition.SourceFile, func(string, lsp.Position) error) func(context.Context, *sessionruntime.PrivateDiscoverySession) error) (string, bool, error) {
	if o == nil || o.taken == nil || !o.taken.CompareAndSwap(false, true) {
		return "", false, ErrDurableInventory
	}
	h, s := o.h, o.store
	x, q := h.NativePrep, h.PreparedPeer
	ctx, cancel := context.WithDeadline(ctx, time.Unix(0, x.Deadline))
	defer cancel()
	var lim struct{ CompletionByteLimit, CompletionPacketLimit uint64 }
	if json.Unmarshal(x.Options, &lim) != nil {
		return "", false, ErrDurableInventory
	}
	root, e := s.Root.OpenPrivateChild("durable", false)
	if e != nil {
		return "", false, e
	}
	defer root.Close()
	manifest := FrozenRangeManifest{Deadline: x.Deadline, ByteLimit: lim.CompletionByteLimit, PacketLimit: lim.CompletionPacketLimit}
	manifest.Snapshot.Run = h.RunID
	manifest.Snapshot.Plan.Identity = x.Plan.Identity
	c := &FolderRangeCapture{Root: root, Deadline: time.Unix(0, x.Deadline), ByteLimit: manifest.ByteLimit, PacketLimit: manifest.PacketLimit}
	var prior is.CapturedRangePrefix
	if q.Next != 0 {
		raw, e := publication.ReadObject(s.Root, "folder-prefix-", q.Prefix)
		if e != nil || json.Unmarshal(raw, &prior) != nil || prior.Ordinal+1 != int(q.Next) {
			return "", false, ErrDurableInventory
		}
		c, e = restoreRangeCapture(ctx, root, manifest, prior)
		if e != nil {
			return "", false, e
		}
	}
	next, e := is.ServicePreparedOrdinal(ctx, o.proof, makeRange, discover, c.Transfer)
	if e != nil {
		return "", false, e
	}
	if next.Ordinal != int(q.Next) {
		return "", false, ErrDurableInventory
	}
	next.Before = prior.Captured
	next.Previous = q.Prefix
	if _, e = restoreRangeCapture(ctx, root, manifest, next); e != nil {
		return "", false, e
	}
	b, e := json.Marshal(next)
	if e != nil || len(b) > is.FolderRangePrefixMax || ctx.Err() != nil {
		return "", false, ErrDurableInventory
	}
	ref, e := publication.StoreObject(s.Root, "folder-prefix-", b)
	if e != nil {
		return "", false, e
	}
	v := *q
	v.Spent = false
	v.Next++
	v.Prefix = ref
	h.PreparedPeer = &v
	raw, e := s.commitPrep(ctx, h, o.after)
	return cat.NativeDigestV3(raw), h.preparedOrdinalReady(), e
}
