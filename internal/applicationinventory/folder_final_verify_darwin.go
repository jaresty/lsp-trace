package applicationinventory

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	is "lsp-trace/internal/inventorysuccessor"
	cat "lsp-trace/internal/provisionalfeaturecatalog"
	"lsp-trace/internal/publication"
	"runtime/trace"
	"time"
)

// A bounded verification operation. No construction factory, provider,
// discovery producer, semantic task or grant is accepted or produced here.
func (s DurableStore) VerifyFolderFinalWindow(ctx context.Context, run, expected string) (head string, more bool, err error) {
	work, e := s.ClaimFolderFinalWindow(ctx, run, expected)
	if e != nil {
		return "", false, e
	}
	return work()
}

// ClaimFolderFinalWindow returns the sole in-process reader of an acknowledged
// verification debit. A copied closure shares Take; a stored head is not one.
func (s DurableStore) ClaimFolderFinalWindow(ctx context.Context, run, expected string) (func() (string, bool, error), error) {
	bad := ErrDurableInventory
	h, b, e := s.headContext(ctx, run)
	if e != nil || cat.NativeDigestV3(b) != expected || h.Status != "CLAIMED" || h.TwoRange == nil || h.TwoRange.Stage != "VERIFY_READY" || h.TwoRange.Audit == nil {
		return nil, bad
	}
	x := h.TwoRange
	v := x.Audit
	end := time.Now().Add(15 * time.Second)
	if original := time.Unix(0, x.Deadline); original.Before(end) {
		end = original
	}
	if outer, ok := ctx.Deadline(); ok && outer.Before(end) {
		end = outer
	}
	parent := ctx
	ctx, cancel := context.WithDeadline(parent, end)
	defer cancel()
	n := min(v.Remaining, is.FinalAuditWindow)
	q := is.FinalAuditCharge(n)
	if ctx.Err() != nil || q == 0 || q > h.acquisitionRemaining() {
		return nil, bad
	}
	windowBalance := h.acquisitionRemaining() - q
	h.Used += q
	h.Work = h.Used * 32
	v.Spend += q
	x.Stage = "VERIFY_SPENT"
	if !retainedAcquisitionHeadValid(h) {
		return nil, bad
	}
	after, e := encodeInventoryHead(h)
	if e != nil {
		return nil, e
	}
	proof, e := publication.CommitBoundFile(ctx, s.Root, inventoryHeadName(run), b, after)
	if e != nil {
		return nil, e
	}
	return func() (head string, more bool, err error) {
		ctx, cancel := context.WithDeadline(parent, end)
		defer cancel()
		r, key, _, pre, e := proof.Take(ctx)
		if e != nil || r != s.Root || key != inventoryHeadName(run) || !bytes.Equal(pre, after) {
			return "", false, bad
		}
		d, e := s.Root.OpenPrivateChild("durable", false)
		if e != nil {
			return "", false, e
		}
		closed := false
		defer func() {
			if !closed {
				err = errors.Join(err, d.Close())
			}
		}()
		raw, e := publication.ReadObject(s.Root, "folder-frozen-", x.Snapshot)
		var m FrozenRangeManifest
		if e != nil || json.Unmarshal(raw, &m) != nil || !m.Snapshot.AuditV1 || m.Snapshot.Run != run || m.Deadline != x.Deadline || x.Next+1 != len(m.Snapshot.Pages) {
			return "", false, bad
		}
		// Disk progresses only in spend, never in unsealed row progress.
		disk := h
		dx := *x
		dv := *v
		disk.TwoRange = &dx
		dx.Audit = &dv
		balance := windowBalance
		debit := func(extra uint64, doc bool) error {
			cost, ok := is.PreparedPageCharge(extra)
			if doc {
				cost, ok = is.FinalDocumentCharge(extra)
			}
			if !ok || cost > balance || cost > disk.acquisitionRemaining() || disk.Used > ^uint64(0)/32 || cost > ^uint64(0)/32-disk.Used {
				return bad
			}
			dv.Spend += cost
			dv.Supplement += cost
			disk.Used += cost
			disk.Work = disk.Used * 32
			if !retainedAcquisitionHeadValid(disk) {
				return bad
			}
			b, err := s.change(ctx, after, disk)
			if err != nil {
				return err
			}
			after = b
			balance -= cost
			h.Used = disk.Used
			h.Work = disk.Work
			v.Spend = dv.Spend
			v.Supplement = dv.Supplement
			return nil
		}
		for k := 0; k < n; k++ {
			i := v.Remaining - 1
			ref := v.Link
			if !ref.Valid() || ref.Bytes > is.FolderRangePrefixMax {
				return "", false, bad
			}
			var row is.CapturedRangePrefix
			rev, e := publication.VisitVerifiedPage(ctx, s.Root, "folder-prefix-"+ref.ID+".json", int64(ref.Bytes), "sha256:"+ref.ID, func(b []byte) error { return json.Unmarshal(b, &row) })
			if e != nil || row.Ordinal != i || row.Captured != v.Expected || !row.Captured.Ref.Valid() || row.Captured.Ref.Bytes > 16384 {
				return "", false, bad
			}
			if _, e = restoreRangeCapture(ctx, d, m, row); e != nil {
				return "", false, e
			}
			w, src, e := is.ReadFrozenAuditRow(ctx, r, m.Snapshot, row, ref, rev, func(n uint64) error { return debit(n, false) }, func(n uint64) error { return debit(n, true) })
			if e != nil {
				return "", false, e
			}
			buf, e := json.Marshal(w)
			if e != nil || len(buf) > 2048 || ctx.Err() != nil {
				return "", false, bad
			}
			cr, e := publication.PublishBoundFile(r, is.FinalRangeWitnessName(run, i), buf, func(got []byte) error {
				if !bytes.Equal(buf, got) {
					return bad
				}
				return ctx.Err()
			})
			if e != nil || cr == nil || !cr.NamespaceAtomic || cr.DirectorySyncStatus != publication.DirectorySyncComplete || cr.CloseStatus != publication.CloseComplete || cr.VerificationStatus != "VERIFIED" {
				return "", false, bad
			}
			v.Remaining--
			v.Expected = row.Before
			v.Link = row.Previous
			v.SourceDebit += src
			v.Root = is.FinalRangeFold(v.Root, buf)
		}
		closed = true
		if e = d.Close(); e != nil {
			return "", false, e
		}
		more = v.Remaining != 0
		if more {
			x.Stage = "VERIFY_READY"
		} else {
			x.Stage = "NEXT"
		}
		if !retainedAcquisitionHeadValid(h) || ctx.Err() != nil {
			return "", false, bad
		}
		if trace.IsEnabled() {
			trace.Logf(ctx, "folder.final.verify-window", "rows=%d remaining=%d debit=%d", n, v.Remaining, q)
		}
		next, e := s.change(ctx, after, h)
		if e != nil {
			return "", false, e
		}
		return cat.NativeDigestV3(next), more, nil
	}, nil
}
