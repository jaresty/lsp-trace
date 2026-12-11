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

func (s DurableStore) YieldCandidate(ctx context.Context, run string, live *is.CommittedCursorTransferError, options []byte) (string, error) {
	b := live.CandidateBoundary()
	h, old, e := s.headContext(ctx, run)
	if e != nil || b.Cursor == "" || time.Now().UnixNano() >= b.Deadline || h.Candidate != nil || h.acquisitionRemaining() < candidateControl {
		return "", ErrDurableInventory
	}
	ctx, cancel := context.WithDeadline(ctx, time.Unix(0, b.Deadline))
	defer cancel()
	h.Candidate = &candidateHead{Cursor: b.Cursor, Deadline: b.Deadline, Frozen: b.Frozen, Caps: b.Caps, Options: options, Debit: candidateControl}
	h.Used += candidateControl
	h.Work = h.Used * 32
	if !retainedAcquisitionHeadValid(h) {
		return "", ErrDurableInventory
	}
	raw, e := s.change(ctx, old, h)
	return cat.NativeDigestV3(raw), e
}
func (s DurableStore) claimCandidate(ctx context.Context, run, expected string, h durableInventoryHead, old []byte) (b is.CandidateBoundary, opts []byte, p publication.BoundFileCommit, err error) {
	c := h.Candidate
	if c.Spent || cat.NativeDigestV3(old) != expected || time.Now().UnixNano() >= c.Deadline {
		return b, nil, p, ErrDurableInventory
	}
	ctx, cancel := context.WithDeadline(ctx, time.Unix(0, c.Deadline))
	defer cancel()
	c.Spent = true
	raw, e := encodeInventoryHead(h)
	if e != nil || !retainedAcquisitionHeadValid(h) {
		return b, nil, p, ErrDurableInventory
	}
	p, e = publication.CommitBoundFile(ctx, s.Root, inventoryHeadName(run), old, raw)
	return is.CandidateBoundary{Cursor: c.Cursor, Deadline: c.Deadline, Frozen: c.Frozen, Caps: c.Caps}, c.Options, p, e
}
func VerifyCandidateCapture(ctx context.Context, r *publication.Root, run, plan string, c is.RangeCapture) error {
	if !c.Ref.Valid() || c.Ref.Bytes > 16384 {
		return ErrDurableInventory
	}
	raw, e := readCaptureReceipt(ctx, r, run, 0, c)
	var rec rangeReceipt
	if e != nil || json.Unmarshal(raw, &rec) != nil || rec.Run != run || rec.Plan != plan || rec.Ordinal != 0 || rec.Members != c.Members || rec.Observation != c.Observation || rec.Used != c.Used {
		return ErrDurableInventory
	}
	total := 0
	for _, slot := range rec.Slots {
		if slot.Unavailable != "" {
			continue
		}
		if !slot.Source.Valid() || slot.Source.Bytes > 1<<20-total {
			return ErrDurableInventory
		}
		total += slot.Source.Bytes
		if _, e := publication.ReadObject(r, "inventory-preparation-source-", slot.Source); e != nil {
			return e
		}
	}
	rec.Slots = nil
	rec.Status = "CAPTURED"
	rec.Receipt = c.Ref
	expected, _ := json.Marshal(rec)
	actual, e := publication.ReadVerifiedBoundFileCheckedContext(ctx, r, fmt.Sprintf("folder-range-%s-%06d", run, 0), 2048)
	if e != nil || !bytes.Equal(expected, actual) {
		return ErrDurableInventory
	}
	return nil
}
