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

type TwoRangeManifest struct {
	Snapshot               is.TwoRangeSnapshot
	Options                json.RawMessage
	Deadline               int64
	ByteLimit, PacketLimit uint64
}
type TwoRangeFreezer struct {
	store    DurableStore
	run      string
	before   []byte
	h        durableInventoryHead
	ref      publication.StoredObject
	manifest TwoRangeManifest
}

func (s DurableStore) FreezeRanges(ctx context.Context, p *is.FolderPartitionsV2, run, workspace string, options []byte, dl time.Time, bytes, packets uint64) (*TwoRangeFreezer, error) {
	h, b, e := s.headContext(ctx, run)
	q := p.FreezeDebit()
	if e != nil || h.Phase != "FirstFolderPartitionsV2" || h.Status != "CLAIMED" || h.TwoRange != nil || q == 0 || q > h.acquisitionRemaining() || time.Until(dl) <= 0 || time.Until(dl) > 180*time.Second || len(options) > 8192 {
		return nil, ErrDurableInventory
	}
	h.TwoRange = &twoRangeHead{Stage: "FREEZING", Debit: q, Deadline: dl.UnixNano()}
	h.Used += q
	h.Work = h.Used * 32
	after, e := encodeInventoryHead(h)
	if e != nil || !retainedAcquisitionHeadValid(h) {
		return nil, ErrDurableInventory
	}
	proof, e := publication.CommitBoundFile(ctx, s.Root, inventoryHeadName(run), b, after)
	b = after
	if e != nil {
		return nil, e
	}
	snap, e := p.FreezeTwoRanges(ctx, workspace, proof)
	if e != nil || snap.Run != run {
		return nil, ErrDurableInventory
	}
	m := TwoRangeManifest{snap, options, dl.UnixNano(), bytes, packets}
	raw, e := json.Marshal(m)
	if e != nil || len(raw) > 128<<10 {
		return nil, ErrDurableInventory
	}
	ref, e := publication.StoreObject(s.Root, "folder-frozen-", raw)
	if e != nil {
		return nil, e
	}
	return &TwoRangeFreezer{s, run, b, h, ref, m}, nil
}
func (f *TwoRangeFreezer) Yield(ctx context.Context, p is.FolderPartitionsV2, d is.PartitionExecutionV2, c *FolderRangeCapture) (string, error) {
	ctx, cancel := context.WithDeadline(ctx, time.Unix(0, f.manifest.Deadline))
	defer cancel()
	x, e := p.CapturedFirst(ctx, d)
	if e != nil {
		return "", e
	}
	if _, e = restoreFirstCapture(ctx, c.Root, f.manifest, x); e != nil {
		return "", e
	}
	b, e := json.Marshal(x)
	if e != nil || len(b) > 16384 {
		return "", ErrDurableInventory
	}
	ref, e := publication.StoreObject(f.store.Root, "folder-prefix-", b)
	if e != nil {
		return "", e
	}
	h := f.h
	h.TwoRange = &twoRangeHead{Stage: "NEXT_1", Debit: h.TwoRange.Debit, Deadline: f.manifest.Deadline, Snapshot: f.ref, Prefix: ref}
	if time.Now().UnixNano() >= h.TwoRange.Deadline {
		return "", ErrDurableInventory
	}
	after, e := f.store.change(ctx, f.before, h)
	if e != nil {
		return "", e
	}
	return cat.NativeDigestV3(after), nil
}
func restoreFirstCapture(ctx context.Context, r *publication.Root, m TwoRangeManifest, x is.TwoRangePrefix) (*FolderRangeCapture, error) {
	c := x.Captured
	run := m.Snapshot.Run
	raw, e := readCaptureReceipt(ctx, r, run, 0, c)
	var rec rangeReceipt
	if e != nil || json.Unmarshal(raw, &rec) != nil || rec.Run != run || rec.Plan != m.Snapshot.Plan.Identity || rec.Ordinal != 0 || rec.Previous != (publication.StoredObject{}) || rec.Before != 0 || rec.Used == 0 || rec.Used != c.Used || rec.Observation != x.Observation || c.Observation != x.Observation || rec.Members != c.Members || rec.Deadline != m.Deadline || rec.ByteLimit != m.ByteLimit || rec.PacketLimit != m.PacketLimit || rec.InlineEmpty != c.InlineEmpty || !(rec.Status == "CLAIMED" && !c.InlineEmpty || rec.Status == "EMPTY_RECEIPT" && c.InlineEmpty) {
		return nil, ErrDurableInventory
	}
	rec.Slots = nil
	rec.Status = "CAPTURED"
	rec.Receipt = c.Ref
	want, _ := json.Marshal(rec)
	got, e := publication.ReadVerifiedBoundFileCheckedContext(ctx, r, fmt.Sprintf("folder-range-%s-000000", run), 2048)
	if e != nil || !bytes.Equal(got, want) {
		return nil, ErrDurableInventory
	}
	return &FolderRangeCapture{Root: r, Deadline: time.Unix(0, m.Deadline), ByteLimit: m.ByteLimit, PacketLimit: m.PacketLimit, used: rec.Used, next: 1, previous: c.Ref, plan: rec.Plan, run: run}, nil
}
func (s DurableStore) ClaimSecondRange(ctx context.Context, run, expected string, r *publication.Root) (m TwoRangeManifest, x is.TwoRangePrefix, c *FolderRangeCapture, proof publication.BoundFileCommit, err error) {
	h, b, e := s.headContext(ctx, run)
	if e != nil || cat.NativeDigestV3(b) != expected || h.TwoRange == nil || h.TwoRange.Stage != "NEXT_1" || h.Status != "CLAIMED" || time.Now().UnixNano() >= h.TwoRange.Deadline {
		return m, x, nil, proof, ErrDurableInventory
	}
	ctx, cancel := context.WithDeadline(ctx, time.Unix(0, h.TwoRange.Deadline))
	defer cancel()
	h.TwoRange.Stage = "SPENT_1"
	after, e := encodeInventoryHead(h)
	if e != nil || !retainedAcquisitionHeadValid(h) {
		return m, x, nil, proof, ErrDurableInventory
	}
	if proof, e = publication.CommitBoundFile(ctx, s.Root, inventoryHeadName(run), b, after); e != nil {
		return m, x, nil, proof, e
	}
	get := func(ns string, ref publication.StoredObject, v any) error {
		raw, e := publication.ReadObject(s.Root, ns, ref)
		if e != nil || json.Unmarshal(raw, v) != nil {
			return ErrDurableInventory
		}
		return nil
	}
	if get("folder-frozen-", h.TwoRange.Snapshot, &m) != nil || get("folder-prefix-", h.TwoRange.Prefix, &x) != nil || m.Snapshot.Run != run || m.Deadline != h.TwoRange.Deadline {
		return m, x, nil, proof, ErrDurableInventory
	}
	c, e = restoreFirstCapture(ctx, r, m, x)
	return m, x, c, proof, e
}
