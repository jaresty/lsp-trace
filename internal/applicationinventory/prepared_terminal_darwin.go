package applicationinventory

import (
	"context"
	"encoding/json"
	is "lsp-trace/internal/inventorysuccessor"
	cat "lsp-trace/internal/provisionalfeaturecatalog"
	"lsp-trace/internal/publication"
	"time"
)

// Work on copies until the exact-head CAS succeeds. Errors never buy reads;
// after an indeterminate commit the durable spent window cannot be replayed.
func debitPreparedPages(ctx context.Context, h *durableInventoryHead, working *is.PreparedTerminalAudit, claimed *[]byte, extra uint64, commit func(context.Context, durableInventoryHead, []byte) ([]byte, error)) error {
	charge, ok := is.PreparedPageCharge(extra)
	if !ok || h.PreparedAudit == nil || h.PreparedAudit == working || !h.PreparedAudit.Spent || !working.Spent || charge > h.acquisitionRemaining() || h.Used > ^uint64(0)/32-charge {
		return ErrDurableInventory
	}
	next := *h
	ledger := *h.PreparedAudit
	ledger.PageDebit += charge
	ledger.Debit += charge
	next.PreparedAudit = &ledger
	next.Used += charge
	next.Work = next.Used * 32
	b, e := commit(ctx, next, *claimed)
	if e != nil {
		return e
	}
	*h = next
	*claimed = b
	working.PageDebit += charge
	working.Debit += charge
	return nil
}

// Selection only. The command must still CAS this exact predecessor before IO.
func (h durableInventoryHead) preparedTerminalAction() string {
	if h.Status == "CLAIMED" && h.TerminalHandoff != nil && !h.TerminalHandoffSpent && (h.TerminalHandoffEnd == is.PreparedDescribeUntimedEnd || time.Now().UnixNano() < h.TerminalHandoffEnd) {
		return "prepare-describe"
	}
	x, q := h.NativePrep, h.PreparedPeer
	if x == nil || q == nil || q.Price == nil || q.Spent || x.Stage != "PREPARED" || !x.liveAt(time.Now()) || !x.Cursor.RangePricing || q.Next+1 != x.Plan.Ranges || h.TerminalReceipt != nil {
		return ""
	}
	a := h.PreparedAudit
	remaining := q.Next
	if a != nil {
		if a.Spent || a.AggregatePaid != 0 {
			return ""
		}
		remaining = a.Remaining
	}
	if remaining > 0 {
		if is.PreparedAuditQuote(remaining) <= h.acquisitionRemaining() {
			return "verify-prepared"
		}
		return ""
	}
	lookup, ok := x.Cursor.LookupQuote(q.Next)
	if !ok || a == nil || a.Source != q.Price.Source {
		return ""
	}
	available := h.acquisitionRemaining()
	agg := a.AggregateQuote(x.Plan.Ranges)
	if agg > available || lookup+is.LookupHeadControl > available-agg {
		return ""
	}
	return "terminal-prepared"
}
func (s DurableStore) PreparedTerminalAction(ctx context.Context, run, head string) string {
	h, b, e := s.headContext(ctx, run)
	if e != nil || cat.NativeDigestV3(b) != head {
		return ""
	}
	return h.preparedTerminalAction()
}
func (s DurableStore) VerifyPreparedWindow(ctx context.Context, run, head string) (string, string, error) {
	bad := ErrDurableInventory
	h, b, e := s.headContext(ctx, run)
	if e != nil || cat.NativeDigestV3(b) != head || h.preparedTerminalAction() != "verify-prepared" {
		return "", "", bad
	}
	x, q := h.NativePrep, h.PreparedPeer
	ctx, cancel := context.WithDeadline(ctx, x.operationEnd(ctx, time.Now()))
	defer cancel()
	a := h.PreparedAudit
	if a == nil {
		a = &is.PreparedTerminalAudit{Remaining: q.Next, Link: q.Prefix}
		h.PreparedAudit = a
	}
	cost := is.PreparedAuditQuote(a.Remaining)
	a.Spent = true
	a.Debit += cost
	h.Used += cost
	h.Work = h.Used * 32
	claimed, e := s.commitPrep(ctx, h, b)
	if e != nil {
		return "", "", e
	}
	root, e := s.Root.OpenPrivateChild("durable", false)
	if e != nil {
		return "", "", e
	}
	closed := false
	defer func() {
		if !closed {
			_ = root.Close()
		}
	}()
	var lim struct{ CompletionByteLimit, CompletionPacketLimit uint64 }
	if json.Unmarshal(x.Options, &lim) != nil {
		return "", "", bad
	}
	m := FrozenRangeManifest{Deadline: x.Deadline, ByteLimit: lim.CompletionByteLimit, PacketLimit: lim.CompletionPacketLimit}
	m.Snapshot.Run = run
	m.Snapshot.Plan.Identity = x.Plan.Identity
	index := is.PreparedIndex{Plan: x.Plan, Cursor: x.Cursor, Stage: x.Stage}
	// Keep the spent predecessor's progress unchanged on supplementary claims.
	// Until final publication only the debit is durable, never a partial advance.
	progress := *a
	a = &progress
	var pay func(uint64) error
	if x.OperationOnly && x.PreparedDirectCleanup && x.Cursor.RangePricing {
		pay = func(extra uint64) error {
			return debitPreparedPages(ctx, &h, a, &claimed, extra, s.commitPrep)
		}
	}
	n := min(a.Remaining, uint64(is.PreparedAuditWindow()))
	for range n {
		ref := a.Link
		var row is.CapturedRangePrefix
		rev, e := publication.VisitVerifiedPage(ctx, s.Root, "folder-prefix-"+ref.ID+".json", int64(ref.Bytes), "sha256:"+ref.ID, func(b []byte) error { return json.Unmarshal(b, &row) })
		if e != nil || row.Ordinal != int(a.Remaining-1) || a.Remaining != q.Next && row.Captured != a.Expected {
			return "", "", bad
		}
		if _, e = restoreRangeCapture(ctx, root, m, row); e != nil {
			return "", "", e
		}
		if e = a.Advance(ctx, s.Root, run, "sha256:"+h.Enumeration.Last, index, row, rev, pay); e != nil {
			return "", "", e
		}
	}
	closed = true
	if e := root.Close(); e != nil {
		return "", "", e
	}
	a.Spent = false
	h.PreparedAudit = a
	next, e := s.commitPrep(ctx, h, claimed)
	if e != nil {
		return "", "", e
	}
	return cat.NativeDigestV3(next), h.preparedTerminalAction(), nil
}
