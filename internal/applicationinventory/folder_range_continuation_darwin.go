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

type FrozenRangeManifest struct {
	Candidate              *is.CandidateBoundary `json:"-"`
	committed              []byte
	successor              *RangeYieldOwner
	Snapshot               is.FrozenRangeSnapshot
	Options                json.RawMessage
	Deadline               int64
	ByteLimit, PacketLimit uint64
}
type RangeYieldOwner struct {
	prior    is.CapturedRangePrefix
	store    DurableStore
	run      string
	before   []byte
	h        durableInventoryHead
	ref      publication.StoredObject
	manifest FrozenRangeManifest
}

func (s DurableStore) FreezeRanges(ctx context.Context, p *is.FolderPartitionsV2, run, workspace string, options []byte, dl time.Time, bytes, packets uint64) (*RangeYieldOwner, error) {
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
	snap, e := p.FreezeRangeSources(ctx, workspace, proof)
	if e != nil || snap.Run != run {
		return nil, ErrDurableInventory
	}
	m := FrozenRangeManifest{Snapshot: snap, Options: options, Deadline: dl.UnixNano(), ByteLimit: bytes, PacketLimit: packets}
	raw, e := json.Marshal(m)
	if e != nil || len(raw) > 128<<10 || len(snap.Pages) > 0 && len(raw) > is.FolderRangeIndexMax {
		return nil, ErrDurableInventory
	}
	ref, e := publication.StoreObject(s.Root, "folder-frozen-", raw)
	if e != nil {
		return nil, e
	}
	return &RangeYieldOwner{store: s, run: run, before: b, h: h, ref: ref, manifest: m}, nil
}
func (f *RangeYieldOwner) Yield(ctx context.Context, p is.FolderPartitionsV2, d is.PartitionExecutionV2, c *FolderRangeCapture) (string, error) {
	ctx, cancel := context.WithDeadline(ctx, time.Unix(0, f.manifest.Deadline))
	defer cancel()
	x, e := p.CapturedBoundary(ctx, d)
	if e != nil {
		return "", e
	}
	if d.Ordinal != f.h.TwoRange.Next {
		return "", ErrDurableInventory
	}
	if d.Ordinal > 0 {
		x.Before = f.prior.Captured
		x.Previous = f.h.TwoRange.Prefix
	}
	if _, e = restoreRangeCapture(ctx, c.Root, f.manifest, x); e != nil {
		return "", e
	}
	b, e := json.Marshal(x)
	if e != nil || len(b) > 16384 || len(f.manifest.Snapshot.Pages) > 0 && len(b) > is.FolderRangePrefixMax {
		return "", ErrDurableInventory
	}
	ref, e := publication.StoreObject(f.store.Root, "folder-prefix-", b)
	if e != nil {
		return "", e
	}
	h := f.h
	h.TwoRange = &twoRangeHead{DocumentReadWork: x.Captured.DocumentReadWork, Stage: "NEXT_1", Debit: h.TwoRange.Debit, Deadline: f.manifest.Deadline, Snapshot: f.ref, Prefix: ref}
	if len(f.manifest.Snapshot.Pages) > 0 {
		h.TwoRange.Next = d.Ordinal + 1
		h.TwoRange.Stage = "NEXT"
		if f.manifest.Snapshot.AuditV1 && d.Ordinal+2 == len(f.manifest.Snapshot.Pages) {
			h.TwoRange.Stage = "VERIFY_READY"
			h.TwoRange.Audit = &is.FinalRangeAudit{Remaining: d.Ordinal + 1, Link: ref, Expected: x.Captured}
		}
	}
	if time.Now().UnixNano() >= h.TwoRange.Deadline {
		return "", ErrDurableInventory
	}
	after, e := f.store.change(ctx, f.before, h)
	if e != nil {
		return "", e
	}
	return cat.NativeDigestV3(after), nil
}
func restoreRangeCapture(ctx context.Context, r *publication.Root, m FrozenRangeManifest, x is.CapturedRangePrefix) (*FolderRangeCapture, error) {
	if x.Captured.Ref.Bytes > 16<<10 {
		return nil, ErrDurableInventory
	}
	return restoreBoundRangeCapture(ctx, r, m, x, x.Captured.Ref)
}

// For a receipt above the base allowance, funded must come from the caller's
// committed read claim, not from the prefix about to be reopened.
func restoreBoundRangeCapture(ctx context.Context, r *publication.Root, m FrozenRangeManifest, x is.CapturedRangePrefix, funded publication.StoredObject) (*FolderRangeCapture, error) {
	c := x.Captured
	if !funded.Valid() || funded != c.Ref || funded.Bytes > maxCaptureReceiptBytes {
		return nil, ErrDurableInventory
	}
	run := m.Snapshot.Run
	if x.Ordinal < 0 || x.Ordinal == 0 && (x.Previous != (publication.StoredObject{}) || x.Before != (is.RangeCapture{})) || x.Ordinal > 0 && (!x.Previous.Valid() || x.Previous.Bytes > is.FolderRangePrefixMax || !x.Before.Ref.Valid() || x.Before.Used == 0) {
		return nil, ErrDurableInventory
	}
	raw, e := readCaptureReceipt(ctx, r, run, x.Ordinal, c)
	var rec rangeReceipt
	if e != nil || json.Unmarshal(raw, &rec) != nil || rec.Run != run || rec.Plan != m.Snapshot.Plan.Identity || rec.Ordinal != x.Ordinal || rec.Previous != x.Before.Ref || rec.Before != x.Before.Used || rec.Used <= rec.Before || rec.Used == 0 || rec.Used != c.Used || rec.Observation != x.Observation || c.Observation != x.Observation || rec.Members != c.Members || rec.Deadline != m.Deadline || rec.ByteLimit != m.ByteLimit || rec.PacketLimit != m.PacketLimit || rec.InlineEmpty != c.InlineEmpty || !(rec.Status == "CLAIMED" && !c.InlineEmpty || rec.Status == "EMPTY_RECEIPT" && c.InlineEmpty) {
		return nil, ErrDurableInventory
	}
	var cursor struct {
		TraversalMode string
		LastTraversal is.PartitionTraversalUsage
	}
	if len(x.Cursor) > 0 && json.Unmarshal(x.Cursor, &cursor) != nil {
		return nil, ErrDurableInventory
	}
	if rec.Traversal != (is.PartitionTraversalUsage{}) || cursor.TraversalMode != "" {
		if cursor.TraversalMode != is.PartitionTraversalPolicy || rec.Traversal.Mode != cursor.TraversalMode || rec.Traversal != cursor.LastTraversal {
			return nil, ErrDurableInventory
		}
	}
	rec.Slots = nil
	rec.Status = "CAPTURED"
	rec.Receipt = c.Ref
	want, _ := json.Marshal(rec)
	got, e := publication.ReadVerifiedBoundFileCheckedContext(ctx, r, fmt.Sprintf("folder-range-%s-%06d", run, x.Ordinal), 2048)
	if e != nil || !bytes.Equal(got, want) {
		return nil, ErrDurableInventory
	}
	return &FolderRangeCapture{Root: r, Deadline: time.Unix(0, m.Deadline), ByteLimit: m.ByteLimit, PacketLimit: m.PacketLimit, used: rec.Used, next: x.Ordinal + 1, previous: c.Ref, plan: rec.Plan, run: run}, nil
}
func (s DurableStore) ClaimNextRange(ctx context.Context, run, expected string, r *publication.Root) (m FrozenRangeManifest, x is.CapturedRangePrefix, c *FolderRangeCapture, proof publication.BoundFileCommit, err error) {
	h, b, e := s.headContext(ctx, run)
	if e == nil && h.Candidate != nil {
		bound, opts, q, err := s.claimCandidate(ctx, run, expected, h, b)
		m.Candidate = &bound
		m.Options = opts
		return m, x, nil, q, err
	}
	if e != nil || cat.NativeDigestV3(b) != expected || h.TwoRange == nil || (h.TwoRange.Stage != "NEXT_1" && h.TwoRange.Stage != "NEXT") || h.Status != "CLAIMED" || time.Now().UnixNano() >= h.TwoRange.Deadline {
		return m, x, nil, proof, ErrDurableInventory
	}
	ctx, cancel := context.WithDeadline(ctx, time.Unix(0, h.TwoRange.Deadline))
	defer cancel()
	if h.TwoRange.Next == 0 {
		h.TwoRange.Stage = "SPENT_1"
	} else {
		h.TwoRange.Stage = "SPENT"
	}
	after, e := encodeInventoryHead(h)
	if e != nil || !retainedAcquisitionHeadValid(h) {
		return m, x, nil, proof, ErrDurableInventory
	}
	if proof, e = publication.CommitBoundFile(ctx, s.Root, inventoryHeadName(run), b, after); e != nil {
		return m, x, nil, proof, e
	}
	get := func(ns string, ref publication.StoredObject, v any) error {
		raw, e := publication.ReadObject(s.Root, ns, ref)
		if ns == "folder-frozen-" {
			m.committed = raw
		}
		if e != nil || json.Unmarshal(raw, v) != nil {
			return ErrDurableInventory
		}
		return nil
	}
	if get("folder-frozen-", h.TwoRange.Snapshot, &m) != nil || get("folder-prefix-", h.TwoRange.Prefix, &x) != nil || m.Snapshot.Run != run || m.Deadline != h.TwoRange.Deadline {
		return m, x, nil, proof, ErrDurableInventory
	}
	if len(m.Snapshot.Pages) > 0 {
		if x.Ordinal+1 != h.TwoRange.Next || h.TwoRange.Next >= len(m.Snapshot.Pages) {
			return m, x, nil, proof, ErrDurableInventory
		}
		if h.TwoRange.Next+1 < len(m.Snapshot.Pages) {
			m.successor = &RangeYieldOwner{store: s, run: run, before: after, h: h, ref: h.TwoRange.Snapshot, manifest: m, prior: x}
		}
	}
	c, e = restoreRangeCapture(ctx, r, m, x)
	return m, x, c, proof, e
}

func (m FrozenRangeManifest) Intermediate() *RangeYieldOwner { return m.successor }

func (m FrozenRangeManifest) CommittedBytes() []byte { return m.committed }
