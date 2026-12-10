package applicationinventory

import (
	"context"
	"errors"
	"time"

	is "lsp-trace/internal/inventorysuccessor"
	cat "lsp-trace/internal/provisionalfeaturecatalog"
	"lsp-trace/internal/publication"
)

func (o *PreparedOrdinal) CommitDescribeHandoff(controller *publication.Root, head string, bounds [14]uint64, ordinaryDefault bool, fallback func() time.Time) (string, error) {
	var next string
	err := o.completeTerminal(func(ctx context.Context, p is.FolderPartitionsV2, done []is.PartitionExecutionV2, expiry time.Time) error {
		h, b, e := o.store.headContext(ctx, o.h.RunID)
		if e != nil || cat.NativeDigestV3(b) != head || h.TerminalReceipt == nil || h.TerminalHandoff != nil || h.TerminalHandoffSpent {
			return ErrDurableInventory
		}
		operationOnly := expiry.IsZero() && ordinaryDefault && !finitePreparedDescribeFixture()
		if expiry.IsZero() && !operationOnly {
			expiry = fallback()
		}
		ref, end, e := p.FreezePreparedDescribeHandoff(ctx, controller, done, head, *h.TerminalReceipt, bounds, expiry, operationOnly)
		if e != nil {
			return e
		}
		h.TerminalHandoff = &ref
		h.TerminalHandoffEnd = end
		if end != is.PreparedDescribeUntimedEnd {
			var cancel context.CancelFunc
			ctx, cancel = context.WithDeadline(ctx, time.Unix(0, end))
			defer cancel()
		}
		preparedDescribeFault("before-handoff")
		raw, e := o.store.commitPrep(ctx, h, b)
		if e != nil {
			return e
		}
		preparedDescribeFault("after-handoff")
		next = cat.NativeDigestV3(raw)
		return nil
	})
	return next, err
}

func (s DurableStore) ConsumeDescribeHandoff(ctx context.Context, run, head string, issue func(context.Context, []byte, time.Time, is.DiscoveryProducer, is.DiscoveryCompletion, []string) (DurableTask, error)) error {
	h, b, e := s.headContext(ctx, run)
	if err := ctx.Err(); err != nil {
		return err
	}
	if e != nil || cat.NativeDigestV3(b) != head || h.preparedTerminalAction() != "prepare-describe" {
		return ErrDurableInventory
	}
	if h.TerminalHandoffEnd != is.PreparedDescribeUntimedEnd {
		var cancel context.CancelFunc
		ctx, cancel = context.WithDeadline(ctx, time.Unix(0, h.TerminalHandoffEnd))
		defer cancel()
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	base := h
	base.TerminalHandoff = nil
	base.TerminalHandoffEnd = 0
	raw, e := encodeInventoryHead(base)
	if e != nil {
		return e
	}
	predecessor := cat.NativeDigestV3(raw)
	h.TerminalHandoffSpent = true
	after, e := encodeInventoryHead(h)
	if e != nil || !retainedAcquisitionHeadValid(h) || len(after) > inventoryHeadLimit(h) {
		return ErrDurableInventory
	}
	const claimLockWait = 250 * time.Millisecond
	ctx = publication.WithPreparationQuotaLockWait(ctx, claimLockWait)
	proof, e := publication.CommitBoundFileWithLockWait(ctx, s.Root, inventoryHeadName(run), b, after, claimLockWait)
	if e != nil {
		if errors.Is(e, publication.ErrBoundFileQuotaBusy) {
			return errors.Join(publication.ErrBoundFileBusy, e)
		}
		return e
	}
	preparedDescribeFault("after-spent")
	var task DurableTask
	return is.ConsumePreparedDescribeHandoff(ctx, proof, predecessor, func(ctx context.Context, expiry time.Time, producer is.DiscoveryProducer, completion is.DiscoveryCompletion, coverage []string) error {
		var e error
		task, e = issue(ctx, h.NativePrep.Options, expiry, producer, completion, coverage)
		if e == nil {
			preparedDescribeFault("after-accepted")
		}
		return e
	}, func(ctx context.Context) error { return s.LinkPartitionTask(ctx, run, task) })
}
