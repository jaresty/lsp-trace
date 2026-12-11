package applicationinventory

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	is "lsp-trace/internal/inventorysuccessor"
	"lsp-trace/internal/lsp"
	pa "lsp-trace/internal/partitionaccounting"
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
	h.Candidate = &candidateHead{Join: b.Join, Eligible: b.Eligible, Cursor: b.Cursor, Deadline: b.Deadline, Frozen: b.Frozen, Caps: b.Caps, Options: options, Debit: candidateControl}
	h.Used += candidateControl
	h.Work = h.Used * 32
	if !retainedAcquisitionHeadValid(h) {
		return "", ErrDurableInventory
	}
	raw, e := s.change(ctx, old, h)
	return cat.NativeDigestV3(raw), e
}
func (s DurableStore) AdvanceCandidate(ctx context.Context, run string, handoff is.CandidateBatchHandoff) (string, error) {
	expected, cursor, ok := handoff.Bound(run)
	if !ok {
		return "", ErrDurableInventory
	}
	h, old, e := s.headContext(ctx, run)
	c := h.Candidate
	if e != nil || c == nil || !c.Spent || !c.Join || c.Handoff.Valid() || c.SealSpent || cat.NativeDigestV3(old) != expected || len(cursor) != 71 || c.Cursor == cursor || time.Now().UnixNano() >= c.Deadline || !debitCandidateBatch(&h) {
		return "", ErrDurableInventory
	}
	c.Cursor = cursor
	c.Spent = false
	if !retainedAcquisitionHeadValid(h) {
		return "", ErrDurableInventory
	}
	v, e := s.change(ctx, old, h)
	return cat.NativeDigestV3(v), e
}
func debitCandidateBatch(h *durableInventoryHead) bool {
	if h.Candidate == nil || h.acquisitionRemaining() < candidateControl || h.Used > ^uint64(0)/32-candidateControl || h.Candidate.Debit > h.Used {
		return false
	}
	h.Candidate.Debit += candidateControl
	h.Used += candidateControl
	h.Work = h.Used * 32
	return true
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
	return is.CandidateBoundary{Join: c.Join, Eligible: c.Eligible, Cursor: c.Cursor, Deadline: c.Deadline, Frozen: c.Frozen, Caps: c.Caps}, c.Options, p, e
}
func VerifyCandidateCapture(ctx context.Context, r *publication.Root, run, plan string, c is.RangeCapture) error {
	return verifyCandidateOriginals(ctx, r, run, plan, c, nil, nil)
}
func CandidateOriginals(ctx context.Context, r *publication.Root, run, plan string, c is.RangeCapture, rows []pa.Candidate) (int64, error) {
	var end int64
	err := verifyCandidateOriginals(ctx, r, run, plan, c, rows, &end)
	return end, err
}
func verifyCandidateOriginals(ctx context.Context, r *publication.Root, run, plan string, c is.RangeCapture, rows []pa.Candidate, expiry *int64) error {
	if !c.Ref.Valid() || c.Ref.Bytes > 16384 {
		return ErrDurableInventory
	}
	raw, e := readCaptureReceipt(ctx, r, run, 0, c)
	var rec rangeReceipt
	if e != nil || json.Unmarshal(raw, &rec) != nil || rec.Run != run || rec.Plan != plan || rec.Ordinal != 0 || rec.Members != c.Members || rec.Observation != c.Observation || rec.Used != c.Used {
		return ErrDurableInventory
	}
	matched := map[int]bool{}
	total := 0
	slots := rec.Slots
	for i := 0; i < c.CandidateOriginalCount(); i++ {
		prefix, ref := c.CandidateOriginal(i)
		slots = append(slots, rangeSlot{Lead: prefix, Source: ref})
	}
	for idx, slot := range slots {
		if slot.Unavailable != "" {
			if rows != nil {
				return ErrDurableInventory
			}
			continue
		}
		if !slot.Source.Valid() || slot.Source.Bytes > 1<<20-total {
			return ErrDurableInventory
		}
		total += slot.Source.Bytes
		data, e := publication.ReadObject(r, "inventory-preparation-source-", slot.Source)
		if e != nil {
			return e
		}
		if rows != nil {
			var original struct {
				Run, Lead, RequestID string
				Trace                json.RawMessage
				Unit                 struct {
					ID, URI, SourceDigest        string
					DisplayRange, SelectionRange lsp.Range
				}
			}
			if json.Unmarshal(data, &original) != nil {
				return ErrDurableInventory
			}
			var trace struct{ Target, LeadID string }
			if json.Unmarshal(original.Trace, &trace) != nil {
				return ErrDurableInventory
			}
			expected := is.PartitionLeadID(0, trace.Target)
			prefix := slot.Lead
			if idx >= len(rec.Slots) {
				slot.Lead += trace.Target
				expected = slot.Lead
			}
			if original.Run != run || original.Lead != slot.Lead || original.RequestID == "" || original.Unit.ID != cat.NativeDigestV3(original.Trace) {
				return ErrDurableInventory
			}
			if trace.Target == "" || trace.LeadID != slot.Lead || expected != slot.Lead {
				return ErrDurableInventory
			}
			found := -1
			for i, v := range rows {
				if v.Outcome == "CONFIRMED" && v.URI == original.Unit.URI && fmt.Sprintf("sha256:%x", v.SourceDigest) == original.Unit.SourceDigest && v.Declaration == original.Unit.DisplayRange && v.Selection == original.Unit.SelectionRange {
					if found != -1 {
						return ErrDurableInventory
					}
					found = i
				}
			}
			if found < 0 || matched[found] || c.CandidateOriginalCount() > 0 && (found >= 16) != (idx >= len(rec.Slots)) || idx >= len(rec.Slots) && fmt.Sprintf("range-%06d-suffix-%d-", 0, rows[found].Ordinal) != prefix {
				return ErrDurableInventory
			}
			matched[found] = true
		}
	}
	if expiry != nil {
		*expiry = rec.Deadline
		for i, v := range rows {
			if v.Outcome == "CONFIRMED" && !matched[i] {
				return ErrDurableInventory
			}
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
