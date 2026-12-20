package applicationinventory

import (
	"context"
	is "lsp-trace/internal/inventorysuccessor"
	cat "lsp-trace/internal/provisionalfeaturecatalog"
	"lsp-trace/internal/publication"
	"time"
)

// An additional byte debit from the existing acquisition balance. The bounded
// subprotocol binds one frozen manifest and one exact ordinal per claim; it does
// not change the enumeration, capture, task or provider packet ceilings.
// The on-disk field name TwoRange and NEXT_1/SPENT_1 are the legacy two-range
// encoding. Paged chains require a positive Next and NEXT/SPENT instead.
type twoRangeHead struct {
	DocumentReadWork uint64              `json:",omitempty"`
	Audit            *is.FinalRangeAudit `json:",omitempty"`
	Next             int                 `json:",omitempty"`
	Stage            string
	Debit            uint64
	Deadline         int64
	Snapshot, Prefix publication.StoredObject
}

func (x twoRangeHead) valid() bool {
	if x.Debit < 4<<20 || x.Debit > 64<<20 || x.Deadline < 0 {
		return false
	}
	if x.Next < 0 || x.Next >= 512 {
		return false
	}
	if x.Audit != nil {
		if x.Snapshot.Bytes > 16<<10 || x.Prefix.Bytes > 4<<10 || !x.Audit.Valid(x.Next, x.Stage) || !x.Snapshot.Valid() || !x.Prefix.Valid() {
			return false
		}
	} else if x.Stage == "VERIFY_READY" || x.Stage == "VERIFY_SPENT" {
		return false
	}
	switch x.Stage {
	case "FREEZING":
		return x.Next == 0 && x.Snapshot == (publication.StoredObject{}) && x.Prefix == (publication.StoredObject{})
	case "NEXT_1", "SPENT_1", "NEXT", "SPENT", "VERIFY_READY", "VERIFY_SPENT":
		if (x.Next == 0) != (x.Stage == "NEXT_1" || x.Stage == "SPENT_1") {
			return false
		}
		return x.Snapshot.Valid() && x.Snapshot.Bytes <= 128<<10 && x.Prefix.Valid() && x.Prefix.Bytes <= 16384
	}
	return false
}

var verifyDocumentRangeStatus func(context.Context, DurableStore, string, twoRangeHead) error

func (s DurableStore) FolderRangeReady(ctx context.Context, run, expected string) bool {
	h, b, e := s.headContext(ctx, run)
	if c := h.Candidate; c != nil {
		return e == nil && h.Status == "CLAIMED" && !c.Spent && time.Now().UnixNano() < c.Deadline && cat.NativeDigestV3(b) == expected
	}
	ready := e == nil && h.Status == "CLAIMED" && h.TwoRange != nil && (h.TwoRange.Stage == "NEXT_1" || h.TwoRange.Stage == "NEXT") && h.TwoRange.Deadline == 0 && ctx.Err() == nil && cat.NativeDigestV3(b) == expected
	if ready && h.TwoRange.DocumentReadWork != 0 {
		return verifyDocumentRangeStatus != nil && verifyDocumentRangeStatus(ctx, s, run, *h.TwoRange) == nil
	}
	return ready
}

func (s DurableStore) NativePrepReady(ctx context.Context, run, expected string) bool {
	h, b, e := s.headContext(ctx, run)
	return e == nil && h.NativePrep != nil && h.NativePrep.Stage == "READY" && h.NativePrep.liveAt(time.Now()) && cat.NativeDigestV3(b) == expected
}

func (s DurableStore) FolderVerifyReady(ctx context.Context, run, expected string) bool {
	h, b, e := s.headContext(ctx, run)
	return e == nil && h.Status == "CLAIMED" && h.TwoRange != nil && h.TwoRange.Stage == "VERIFY_READY" && h.TwoRange.Deadline == 0 && ctx.Err() == nil && cat.NativeDigestV3(b) == expected
}

// Terminal verification is a separate protocol: never claim the final ordinal
// here. Neither a prepared nor captured prefix can publish inventory.
func (x nativePrepHead) liveAt(now time.Time) bool {
	return x.validDeadlines() && (x.OperationOnly || now.UnixNano() < x.Deadline)
}

func (h durableInventoryHead) preparedOrdinalQuote() (uint64, bool) {
	x := h.NativePrep
	if x == nil || x.Stage != "PREPARED" || len(x.Options) == 0 || x.Plan.PrepPageBound == 0 || !x.liveAt(time.Now()) {
		return 0, false
	}
	var n uint64
	if q := h.PreparedPeer; q != nil {
		if q.Spent {
			return 0, false
		}
		n = q.Next
	}
	if n+1 >= x.Plan.Ranges {
		return 0, false
	}
	if x.Cursor.RangePricing {
		read, ok := x.Cursor.LookupQuote(n)
		return read + is.LookupHeadControl, ok
	}
	return is.PreparedPeerCost(n, x.Plan.SourceDebit), true
}
func (h durableInventoryHead) preparedOrdinalReady() bool {
	charge, ok := h.preparedOrdinalQuote()
	return ok && charge <= h.acquisitionRemaining()
}
func (s DurableStore) PreparedOrdinalReady(ctx context.Context, run, head string) bool {
	h, b, e := s.headContext(ctx, run)
	return e == nil && cat.NativeDigestV3(b) == head && h.preparedOrdinalReady()
}
