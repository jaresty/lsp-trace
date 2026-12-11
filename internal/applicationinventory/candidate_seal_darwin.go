package applicationinventory

import (
	"context"
	cat "lsp-trace/internal/provisionalfeaturecatalog"
	"lsp-trace/internal/publication"
	"time"
)

func (s DurableStore) BindCandidateSeal(ctx context.Context, run, expected string, ref publication.StoredObject) (string, error) {
	h, old, e := s.headContext(ctx, run)
	if e != nil || cat.NativeDigestV3(old) != expected || h.Candidate == nil || !h.Candidate.Join || !h.Candidate.Spent || !ref.Valid() || ref.Bytes > 32768 || h.Candidate.Handoff.Valid() {
		return "", ErrDurableInventory
	}
	h.Candidate.Handoff = ref
	raw, e := s.change(ctx, old, h)
	return cat.NativeDigestV3(raw), e
}
func (s DurableStore) ClaimCandidateSeal(ctx context.Context, run, expected string) (ok bool, opts []byte, end time.Time, p publication.BoundFileCommit, err error) {
	h, old, e := s.headContext(ctx, run)
	if e != nil || h.Candidate == nil || !h.Candidate.Join {
		return
	}
	c := h.Candidate
	end = time.Unix(0, c.Deadline)
	if h.Status != "CLAIMED" || cat.NativeDigestV3(old) != expected || !c.Spent || !c.Handoff.Valid() || c.SealSpent || !time.Now().Before(end) {
		return true, nil, end, p, ErrDurableInventory
	}
	ctx, cancel := context.WithDeadline(ctx, end)
	defer cancel()
	c.SealSpent = true
	raw, e := encodeInventoryHead(h)
	if e != nil || !retainedAcquisitionHeadValid(h) {
		return true, nil, end, p, ErrDurableInventory
	}
	p, e = publication.CommitBoundFile(ctx, s.Root, inventoryHeadName(run), old, raw)
	return true, c.Options, end, p, e
}
