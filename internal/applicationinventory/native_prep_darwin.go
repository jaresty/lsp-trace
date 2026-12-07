package applicationinventory

import (
	"context"
	is "lsp-trace/internal/inventorysuccessor"
	cat "lsp-trace/internal/provisionalfeaturecatalog"
	"lsp-trace/internal/publication"
	"time"
)

// operationEnd never renews a previously claimed operation. Legacy heads
// lack a separate folder grant and stay bounded by the original deadline.
func (x *nativePrepHead) operationEnd(ctx context.Context, now time.Time) time.Time {
	end := time.Unix(0, x.Deadline)
	if !x.validDeadlines() {
		return now
	}
	if x.OperationWindow != 0 {
		if cap := now.Add(x.OperationWindow); cap.Before(end) {
			end = cap
		}
	}
	if d, ok := ctx.Deadline(); ok && d.Before(end) {
		end = d
	}
	return end
}

func (s DurableStore) commitPrep(ctx context.Context, h durableInventoryHead, b []byte) ([]byte, error) {
	a, e := encodeInventoryHead(h)
	if e != nil || !retainedAcquisitionHeadValid(h) || len(a) > inventoryHeadLimit(h) || ctx.Err() != nil {
		return nil, ErrDurableInventory
	}
	_, e = publication.CommitBoundFile(ctx, s.Root, inventoryHeadName(h.RunID), b, a)
	return a, e
}
func (s DurableStore) BeginNativePrep(ctx context.Context, run string, d *is.VerifiedFolderDenominator, options []byte, folderExpiry time.Time, window time.Duration) (string, error) {
	h, b, e := s.headContext(ctx, run)
	if e != nil || h.NativePrep != nil || h.TwoRange != nil {
		return "", ErrDurableInventory
	}
	p, dl, ok := d.PreparationAnchor(cat.NativeDigestV3(b))
	if folderExpiry.UnixNano() < dl || time.Until(folderExpiry) > 180*time.Second || window <= 0 || window > 15*time.Second || len(options) == 0 || len(options) > 8192 || !ok || p.SourceDebit > h.acquisitionRemaining() || prepHeadCharge > h.acquisitionRemaining()-p.SourceDebit {
		return "", ErrDurableInventory
	}
	ctx, stop := context.WithDeadline(ctx, time.Unix(0, dl))
	defer stop()
	q := prepHeadCharge + p.SourceDebit
	h.NativePrep = &nativePrepHead{Options: options, Plan: p, Cursor: is.NativePrepCursor{Next: p.Root, RangePricing: true}, Deadline: folderExpiry.UnixNano(), InitialClaimDeadline: dl, OperationWindow: window, Debit: q, Stage: "READY"}
	h.Used += q
	h.Work = h.Used * 32
	a, e := s.commitPrep(ctx, h, b)
	return cat.NativeDigestV3(a), e
}
func (s DurableStore) PrepareNativePage(ctx context.Context, run, head string) (string, bool, error) {
	h, b, e := s.headContext(ctx, run)
	x := h.NativePrep
	if e != nil || cat.NativeDigestV3(b) != head || x == nil || x.Stage != "READY" || !x.Cursor.Next.Valid() || x.Cursor.Next.Bytes > 256<<10 || h.Enumeration.Config.Bytes > 128<<10 {
		return "", false, ErrDurableInventory
	}
	ctx, stop := context.WithDeadline(ctx, x.operationEnd(ctx, time.Now()))
	defer stop()
	q, ok := prepPageGrant(h.Enumeration.Config.Bytes, x.Cursor.Next.Bytes, prepBound(x.Plan.PrepPageBound), h.acquisitionRemaining())
	if !ok {
		return "", false, ErrDurableInventory
	}
	x.Stage = "SPENT"
	x.Debit += q
	h.Used += q
	h.Work = h.Used * 32
	a, e := s.commitPrep(ctx, h, b)
	if e != nil {
		return "", false, e
	}
	cfg, e := s.enumerationConfig(ctx, h)
	if e != nil {
		return "", false, e
	}
	cur, e := freezeNativePage(ctx, s.Root, run, *cfg.Enumeration, x.Plan, x.Cursor)
	if e != nil {
		return "", false, e
	}
	x.Cursor = cur
	x.Stage = "READY"
	done := cur.Rows == x.Plan.Regular
	if done {
		x.Stage = "PREPARED"
	}
	a, e = s.commitPrep(ctx, h, a)
	return cat.NativeDigestV3(a), done, e
}
