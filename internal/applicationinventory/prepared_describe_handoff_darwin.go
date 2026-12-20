package applicationinventory

import (
	"context"
	"errors"
	"time"

	is "lsp-trace/internal/inventorysuccessor"
	cat "lsp-trace/internal/provisionalfeaturecatalog"
	"lsp-trace/internal/publication"
)

func (o *PreparedOrdinal) CommitDescribeHandoff(controller *publication.Root, head string, bounds [14]uint64, _ bool, _ func() time.Time) (string, error) {
	var next string
	err := o.completeTerminal(func(ctx context.Context, p is.FolderPartitionsV2, done []is.PartitionExecutionV2, expiry time.Time) error {
		h, b, e := o.store.headContext(ctx, o.h.RunID)
		if e != nil || cat.NativeDigestV3(b) != head || h.TerminalReceipt == nil || h.TerminalHandoff != nil || h.TerminalHandoffSpent {
			return ErrDurableInventory
		}
		if !expiry.IsZero() {
			return ErrDurableInventory
		}
		operationOnly := true
		ref, end, e := p.FreezeDescribeHandoff(ctx, controller, done, head, *h.TerminalReceipt, bounds, expiry, operationOnly)
		if e != nil {
			return e
		}
		h.TerminalHandoff = &ref
		h.TerminalHandoffEnd = end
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

// commitDescribeClaim preserves the publication exact-head capability boundary.
func commitDescribeClaim(ctx context.Context, root *publication.Root, selector string, before, after []byte) (publication.BoundFileCommit, error) {
	// Zero selects the existing caller-context-only quota lock loop, including
	// staging and final namespace admission. Override any inherited wait policy.
	ctx = publication.WithPreparationQuotaLockWait(ctx, 0)
	return publication.CommitBoundFile(ctx, root, selector, before, after)
}

// CommitFolderDescribeHandoff binds an already completed indexed capture to its
// current owner. It neither stages source pages nor manufactures a prepared audit.
func (s DurableStore) CommitFolderDescribeHandoff(ctx context.Context, run string, p is.FolderPartitionsV2, done []is.PartitionExecutionV2, controller *publication.Root, bounds [14]uint64) (string, error) {
	h, b, e := s.headContext(ctx, run)
	if e != nil || h.Status != "CLAIMED" || h.Phase != "FirstFolderPartitionsV2" || h.NativePrep != nil || h.TerminalReceipt != nil || h.TerminalHandoff != nil || h.TerminalHandoffSpent || h.Candidate != nil {
		return "", ErrDurableInventory
	}
	ref, end, e := p.FreezeDescribeHandoff(ctx, controller, done, cat.NativeDigestV3(b), publication.StoredObject{}, bounds, time.Time{}, true)
	if e != nil {
		return "", e
	}
	h.TerminalHandoff, h.TerminalHandoffEnd = &ref, end
	raw, e := encodeInventoryHead(h)
	if e != nil || !retainedAcquisitionHeadValid(h) {
		return "", ErrDurableInventory
	}
	_, e = commitDescribeClaim(ctx, s.Root, inventoryHeadName(run), b, raw)
	if e != nil {
		return "", e
	}
	return cat.NativeDigestV3(raw), nil
}

func (s DurableStore) ConsumeDescribeHandoff(ctx context.Context, run, head string, issue func(context.Context, []byte, time.Time, is.DiscoveryProducer, is.DiscoveryCompletion, []string) (DurableTask, error)) error {
	h, b, e := s.headContext(ctx, run)
	if err := ctx.Err(); err != nil {
		return err
	}
	if e != nil || cat.NativeDigestV3(b) != head || h.preparedTerminalAction() != "prepare-describe" {
		return ErrDurableInventory
	}
	if h.TerminalHandoffEnd > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithDeadline(ctx, time.Unix(0, h.TerminalHandoffEnd))
		defer cancel()
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	// The whole fresh claim/observation/child/link chain follows caller
	// cancellation, including quota locks inherited by callbacks.
	ctx = publication.WithPreparationQuotaLockWait(ctx, 0)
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
	proof, e := commitDescribeClaim(ctx, s.Root, inventoryHeadName(run), b, after)
	if e != nil {
		if errors.Is(e, publication.ErrBoundFileQuotaBusy) {
			return errors.Join(publication.ErrBoundFileBusy, e)
		}
		return e
	}
	preparedDescribeFault("after-spent")
	var task DurableTask
	return is.ConsumeDescribeHandoff(ctx, proof, predecessor, func(ctx context.Context, expiry time.Time, producer is.DiscoveryProducer, completion is.DiscoveryCompletion, coverage []string) error {
		var e error
		var options []byte
		if h.NativePrep != nil {
			options = h.NativePrep.Options
		}
		task, e = issue(ctx, options, expiry, producer, completion, coverage)
		if e == nil {
			preparedDescribeFault("after-accepted")
		}
		return e
	}, func(ctx context.Context) error { return s.LinkPartitionTask(ctx, run, task) })
}
