package applicationinventory

import (
	"context"
	"encoding/json"
	"lsp-trace/internal/censusacquisition"
	is "lsp-trace/internal/inventorysuccessor"
	"lsp-trace/internal/lsp"
	cat "lsp-trace/internal/provisionalfeaturecatalog"
	"lsp-trace/internal/publication"
	"lsp-trace/internal/scopejob"
	"lsp-trace/sessionruntime"
	"sync/atomic"
	"time"
)

type PreparedOrdinal struct {
	committedTerminal bool
	config            OwnedInventoryConfig
	caller            context.Context
	end               time.Time
	witness           *is.PreparedWitness
	taken             *atomic.Bool
	store             DurableStore
	h                 durableInventoryHead
	after             []byte
	proof             publication.BoundFileCommit
}

func (s DurableStore) ClaimPreparedOrdinal(ctx context.Context, run, head string) (*PreparedOrdinal, error) {
	return s.claimPrepared(ctx, run, head, false)
}
func (s DurableStore) ClaimTerminalPrepared(ctx context.Context, run, head string) (*PreparedOrdinal, error) {
	return s.claimPrepared(ctx, run, head, true)
}
func (s DurableStore) claimPrepared(ctx context.Context, run, head string, terminal bool) (*PreparedOrdinal, error) {
	var config OwnedInventoryConfig
	h, b, e := s.headWithFolderConfig(ctx, run, &config)
	charge, eligible := h.preparedOrdinalQuote()
	if terminal && e == nil && h.preparedTerminalAction() == "terminal-prepared" {
		v, ok := h.NativePrep.Cursor.LookupQuote(h.PreparedPeer.Next)
		charge, eligible = v+is.LookupHeadControl, ok
	}
	if e != nil || cat.NativeDigestV3(b) != head || !eligible || terminal && h.preparedTerminalAction() != "terminal-prepared" {
		return nil, ErrDurableInventory
	}
	if charge > h.acquisitionRemaining() {
		return nil, preparedShortfall("prepared-range admission", charge, h.acquisitionRemaining())
	}
	x := h.NativePrep
	caller := ctx
	end := x.operationEnd(ctx, time.Now())
	ctx, cancel := x.operationContext(ctx)
	defer cancel()
	var aggregate uint64
	if terminal {
		a := h.PreparedAudit
		aggregate = a.AggregateQuote(x.Plan.Ranges)
		a.AggregatePaid = aggregate
		a.Debit += aggregate
		h.Used += aggregate
		h.Work = 32 * h.Used
		b, e = s.commitPrep(ctx, h, b)
		if e != nil {
			return nil, e
		}
	}
	q := is.PreparedPeerHead{}
	if h.PreparedPeer != nil {
		q = *h.PreparedPeer
	}
	debit := is.PreparedPeerCost(q.Next, x.Plan.SourceDebit)
	if x.Cursor.RangePricing {
		var ok bool
		q, debit, ok = q.LookupClaim(x.Cursor, h.acquisitionRemaining())
		if !ok {
			return nil, ErrDurableInventory
		}
	} else {
		q.Spent = true
		q.Debit += debit
	}
	h.PreparedPeer = &q
	h.Used += debit
	h.Work = h.Used * 32
	a, e := encodeInventoryHead(h)
	if e != nil || len(a) > inventoryHeadLimit(h) || !retainedAcquisitionHeadValid(h) {
		return nil, ErrDurableInventory
	}
	proof, e := publication.CommitBoundFile(ctx, s.Root, inventoryHeadName(run), b, a)
	if e != nil {
		return nil, e
	}
	var witness *is.PreparedWitness
	if x.Cursor.RangePricing {
		witness, e = is.ReadPaidPreparedWitness(ctx, proof)
		if e != nil {
			return nil, e
		}
		remaining, funded := h.acquisitionBalance(aggregate + debit)
		if !funded {
			return nil, ErrDurableInventory
		}
		next, charge, ok := q.ServiceClaim(witness.SourceQuote(), remaining)
		if !ok {
			required := q.ServiceControl() + witness.SourceQuote()
			if required > remaining {
				return nil, preparedShortfall("prepared-range-service (lookup spent)", required, remaining)
			}
			return nil, ErrDurableInventory
		}
		h.PreparedPeer = &next
		h.Used += charge
		h.Work = h.Used * 32
		after, err := encodeInventoryHead(h)
		if err != nil || len(after) > inventoryHeadLimit(h) || !retainedAcquisitionHeadValid(h) {
			return nil, ErrDurableInventory
		}
		proof, e = publication.CommitBoundFile(ctx, s.Root, inventoryHeadName(run), a, after)
		if e != nil {
			return nil, e
		}
		a = after
	}
	return &PreparedOrdinal{config: config, caller: caller, end: end, witness: witness, taken: new(atomic.Bool), store: s, h: h, after: a, proof: proof}, nil
}

// FrozenProvider returns the route validated with this exact paid head. It
// supplies construction data only; Execute still consumes the one-shot proof.
func (o *PreparedOrdinal) FrozenProvider() (*OrdinaryProviderRoute, *scopejob.SelectionPolicy) {
	if o == nil || o.config.AcquisitionLimits == nil || o.config.Enumeration == nil {
		return nil, nil
	}
	return o.config.AcquisitionLimits.Provider, o.config.Enumeration.Selection
}

func (o *PreparedOrdinal) Options() ([]byte, time.Time) {
	return append([]byte(nil), o.h.NativePrep.Options...), o.end
}
func (o *PreparedOrdinal) Execute(makeRange func(int, []sessionruntime.PrivateDiscoveryMember) (sessionruntime.PrivateDiscoveryConstruction, error), discover func([]censusacquisition.SourceFile, func(string, lsp.Position) error) func(context.Context, *sessionruntime.PrivateDiscoverySession) error) (string, bool, error) {
	if o == nil || o.taken == nil || !o.taken.CompareAndSwap(false, true) {
		return "", false, ErrDurableInventory
	}
	h, s := o.h, o.store
	x, q := h.NativePrep, h.PreparedPeer
	ctx, cancel := x.operationContext(o.caller)
	defer cancel()
	if ctx.Err() != nil {
		return "", false, ctx.Err()
	}
	var lim struct{ CompletionByteLimit, CompletionPacketLimit uint64 }
	if json.Unmarshal(x.Options, &lim) != nil {
		return "", false, ErrDurableInventory
	}
	root, e := s.Root.OpenPrivateChild("durable", false)
	if e != nil {
		return "", false, e
	}
	defer root.Close()
	manifest := FrozenRangeManifest{Deadline: x.Deadline, ByteLimit: lim.CompletionByteLimit, PacketLimit: lim.CompletionPacketLimit}
	manifest.Snapshot.Run = h.RunID
	manifest.Snapshot.Plan.Identity = x.Plan.Identity
	c := &FolderRangeCapture{Root: root, Deadline: time.Time{}, ByteLimit: manifest.ByteLimit, PacketLimit: manifest.PacketLimit}
	var prior is.CapturedRangePrefix
	if q.Next != 0 {
		raw, e := publication.ReadObjectContext(ctx, s.Root, "folder-prefix-", q.Prefix)
		if e != nil || json.Unmarshal(raw, &prior) != nil || prior.Ordinal+1 != int(q.Next) || !q.PriorReceiptMatches(prior.Captured.Ref) {
			return "", false, ErrDurableInventory
		}
		if q.LargePrior != nil {
			c, e = restoreBoundRangeCapture(ctx, root, manifest, prior, *q.LargePrior)
		} else {
			c, e = restoreRangeCapture(ctx, root, manifest, prior)
		}
		if e != nil {
			return "", false, e
		}
	}
	if x.OperationOnly {
		c.operationOnly = true
		c.Deadline = o.end
	}
	service := is.ServicePreparedOrdinal
	if o.witness != nil {
		service = o.witness.Service
	}
	transfer := c.Transfer
	var eligibleInline is.RangeCapture
	if x.CallerBoundInlineCapture && x.CallerBoundFinalization && x.validDeadlines() && x.Cursor.RangePricing && o.witness != nil && q.Spent && q.Next+1 < x.Plan.Ranges {
		service = func(ctx context.Context, proof publication.BoundFileCommit, makeRange func(int, []sessionruntime.PrivateDiscoveryMember) (sessionruntime.PrivateDiscoveryConstruction, error), discover func([]censusacquisition.SourceFile, func(string, lsp.Position) error) func(context.Context, *sessionruntime.PrivateDiscoverySession) error, capture is.RangeCaptureFunc) (is.CapturedRangePrefix, error) {
			return o.witness.ServiceInlineCompletion(ctx, o.caller, proof, makeRange, discover, capture)
		}
		transfer = func(source context.Context, ordinal int, run, plan, obs string, owner sessionruntime.PrivateDiscoveryOwnedMethods) (is.RangeCapture, error) {
			if ordinal != int(q.Next) || run != h.RunID || plan != x.Plan.Identity || obs == "" {
				return is.RangeCapture{}, ErrDurableInventory
			}
			got, err := c.transfer(source, o.caller, ordinal, run, plan, obs, owner)
			if err == nil && got.InlineEmpty {
				eligibleInline = got
			}
			return got, err
		}
	}
	next, e := service(ctx, o.proof, makeRange, discover, transfer)
	if e != nil {
		return "", false, e
	}
	if next.Ordinal != int(q.Next) || next.Captured.Ref.Bytes > 16<<10 {
		return "", false, ErrDurableInventory
	}
	next.Before = prior.Captured
	next.Previous = q.Prefix
	readback := ctx
	if eligibleInline.InlineEmpty && next.Captured.InlineEmpty && eligibleInline.Ref == next.Captured.Ref && eligibleInline.Observation == next.Observation && eligibleInline.Used == next.Captured.Used {
		readback = o.caller
	}
	_, e = restoreRangeCapture(readback, root, manifest, next)
	if e != nil {
		return "", false, e
	}
	if q.Next+1 != x.Plan.Ranges {
		return o.finalizeNonterminal(ctx, next)
	}
	ref, e := s.storePreparedRangePrefix(ctx, next)
	if e != nil {
		return "", false, e
	}
	h.TerminalReceipt = &ref
	raw, e := s.commitPrep(fastTerminalCommitContext(ctx), h, o.after)
	o.committedTerminal = e == nil
	return cat.NativeDigestV3(raw), false, e
}

func (s DurableStore) storePreparedRangePrefix(ctx context.Context, next is.CapturedRangePrefix) (publication.StoredObject, error) {
	b, e := json.Marshal(next)
	if e != nil || len(b) > is.FolderRangePrefixMax || ctx.Err() != nil {
		return publication.StoredObject{}, ErrDurableInventory
	}
	return publication.StoreObjectContext(ctx, s.Root, "folder-prefix-", b)
}

// finalizeNonterminal consumes the already verified capture under the spent
// ordinal's exact owner authority and the original operation context.
func (o *PreparedOrdinal) finalizeNonterminal(ctx context.Context, next is.CapturedRangePrefix) (string, bool, error) {
	h, s := o.h, o.store
	// The internal timer still governs service, transfer, and restoration.
	// Only the marked, already-verified nonterminal completion may use the
	// original caller, retaining its deadline, cancellation, and values.
	if x := h.NativePrep; x.CallerBoundFinalization && x.validDeadlines() {
		ctx = o.caller
	}
	ref, e := s.storePreparedRangePrefix(ctx, next)
	if e != nil {
		return "", false, e
	}
	v := *h.PreparedPeer
	v.Spent = false
	v.Next++
	v.Prefix = ref
	v.LargePrior = nil
	if next.Captured.Ref.Bytes > 16<<10 {
		prior := next.Captured.Ref
		v.LargePrior = &prior
	}
	h.PreparedPeer = &v
	raw, e := s.commitPrep(ctx, h, o.after)
	return cat.NativeDigestV3(raw), h.preparedOrdinalReady(), e
}

// The last live peer is handed off once, only after its committed receipt.
func (o *PreparedOrdinal) completeTerminal(fn func(context.Context, is.FolderPartitionsV2, []is.PartitionExecutionV2, time.Time) error) error {
	if !o.committedTerminal || fn == nil {
		return ErrDurableInventory
	}
	o.committedTerminal = false
	ctx, stop := o.h.NativePrep.operationContext(o.caller)
	defer stop()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	p, d, ok := o.witness.TakeTerminal()
	if !ok {
		return ErrDurableInventory
	}
	var expiry time.Time
	if !o.h.NativePrep.OperationOnly {
		expiry = time.Unix(0, o.h.NativePrep.Deadline)
	}
	return fn(ctx, p, d, expiry)
}

func preparedShortfall(operation string, required, available uint64) error {
	return &InventoryBudgetShortfall{Budget: InventoryOperationBudget{Operation: operation, Currency: "acquisition bytes", Required: required, Remaining: available, Shortfall: required - available}}
}
