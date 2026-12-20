package applicationinventory

import (
	"context"
	"encoding/json"
	is "lsp-trace/internal/inventorysuccessor"
	cat "lsp-trace/internal/provisionalfeaturecatalog"
	"lsp-trace/internal/publication"
	"lsp-trace/internal/scopejob"
	"time"
)

// Untimed heads are new execution authority. Historical timed heads remain
// readable, but are not converted into renewed execution permission.
func (x *nativePrepHead) operationEnd(_ context.Context, now time.Time) time.Time {
	if x != nil && x.validDeadlines() && x.OperationOnly && x.Deadline == 0 && x.InitialClaimDeadline == 0 && x.OperationWindow == 0 {
		return time.Time{}
	}
	return now
}

func (x *nativePrepHead) operationContext(ctx context.Context) (context.Context, context.CancelFunc) {
	if end := x.operationEnd(ctx, time.Now()); !end.IsZero() {
		child, cancel := context.WithCancel(ctx)
		cancel()
		return child, cancel
	}
	return context.WithCancel(ctx)
}

func (s DurableStore) commitPrep(ctx context.Context, h durableInventoryHead, b []byte) ([]byte, error) {
	a, e := encodeInventoryHead(h)
	if e != nil || !retainedAcquisitionHeadValid(h) || len(a) > inventoryHeadLimit(h) || ctx.Err() != nil {
		return nil, ErrDurableInventory
	}
	_, e = publication.CommitBoundFile(ctx, s.Root, inventoryHeadName(h.RunID), b, a)
	return a, e
}

// Only admission of a new preparation can stamp this policy. Reading or
// resuming an existing preparation never infers it from OperationOnly.
func freshOrdinaryCallerBoundFinalization(cfg OwnedInventoryConfig, folderExpiry time.Time) bool {
	return cfg.Schema == retainedAcquisitionConfigVersion && cfg.ResourcePolicy == scopejob.InventoryReadbackFunding &&
		cfg.PreparedOperationOnly && cfg.AcquisitionLifetime != nil && *cfg.AcquisitionLifetime == 0 && folderExpiry.IsZero()
}

// This policy is stamped only by fresh ordinary folder admission. The
// absolute deadline and CallerBoundFinalization are independent policies.
func freshOrdinaryPreparedCleanup(cfg OwnedInventoryConfig, options []byte) bool {
	var route struct{ FolderInvocation bool }
	return cfg.Schema == retainedAcquisitionConfigVersion && cfg.ResourcePolicy == scopejob.InventoryReadbackFunding &&
		cfg.AcquisitionLimits != nil && cfg.AcquisitionLimits.FirstFolder && cfg.AcquisitionLifetime != nil && *cfg.AcquisitionLifetime == 0 &&
		json.Unmarshal(options, &route) == nil && route.FolderInvocation
}

func (s DurableStore) BeginNativePrep(ctx context.Context, run string, d *is.VerifiedFolderDenominator, options []byte, folderExpiry time.Time, window time.Duration) (string, error) {
	var cfg OwnedInventoryConfig
	h, b, e := s.headWithFolderConfig(ctx, run, &cfg)
	if e != nil || cfg.Enumeration == nil || h.NativePrep != nil || h.TwoRange != nil || !folderExpiry.IsZero() || window != 0 {
		return "", ErrDurableInventory
	}
	p, dl, ok := d.PreparationAnchor(cat.NativeDigestV3(b))
	if dl != 0 || len(options) == 0 || len(options) > 8192 || !ok || p.SourceDebit > h.acquisitionRemaining() || prepHeadCharge > h.acquisitionRemaining()-p.SourceDebit {
		return "", ErrDurableInventory
	}
	q := prepHeadCharge + p.SourceDebit
	h.NativePrep = &nativePrepHead{CallerBoundCursorCompletion: freshOrdinaryCallerBoundFinalization(cfg, folderExpiry) && freshOrdinaryPreparedCleanup(cfg, options), Options: options, Plan: p, Cursor: is.NativePrepCursor{Next: p.Root, RangePricing: true}, Deadline: 0, OperationOnly: true, PreparedDirectCleanup: freshOrdinaryPreparedCleanup(cfg, options), CallerBoundInlineCapture: freshOrdinaryCallerBoundFinalization(cfg, folderExpiry) && freshOrdinaryPreparedCleanup(cfg, options), CallerBoundFinalization: freshOrdinaryCallerBoundFinalization(cfg, folderExpiry), InitialClaimDeadline: dl, OperationWindow: window, Debit: q, Stage: "READY"}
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
	ctx, stop := x.operationContext(ctx)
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
