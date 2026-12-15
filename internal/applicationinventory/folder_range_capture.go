//go:build darwin || linux

package applicationinventory

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	is "lsp-trace/internal/inventorysuccessor"
	sc "lsp-trace/internal/inventorysuccessor/sourcecontinuation"
	pa "lsp-trace/internal/partitionaccounting"
	cat "lsp-trace/internal/provisionalfeaturecatalog"
	"lsp-trace/internal/publication"
	"lsp-trace/sessionruntime"
	"time"
)

// One transfer per completed frozen range. The absence-CAS claim is permanent:
// failure to publish or read back its receipt does not authorize another take.
type FolderRangeCapture struct {
	operationOnly          bool // prepared job has no lifetime deadline; Deadline still bounds this paid operation
	previous               publication.StoredObject
	Root                   *publication.Root
	Deadline               time.Time
	ByteLimit, PacketLimit uint64
	used                   uint64
	next                   int
	run, plan              string
}
type rangeSlot struct {
	Lead, Unavailable string
	Source            publication.StoredObject
}
type rangeReceipt struct {
	Traversal              is.PartitionTraversalUsage `json:",omitzero"`
	InlineEmpty            bool                       `json:",omitempty"`
	Run, Plan, Observation string
	Members                string
	Ordinal                int
	ByteLimit, PacketLimit uint64
	Before, Used, Forecast uint64
	OwnerDeadline          int64
	Status                 string
	Previous, Receipt      publication.StoredObject
	Deadline               int64
	Slots                  []rangeSlot
}

var ErrRangeSealSpent = errors.New("range membership seal spent; successor unconfirmed")
var ErrRangeCaptureSpent = errors.New("range transfer claimed; successor unconfirmed")

// RangeTransferByteRefusal is emitted only by the two transfer quote guards,
// before this invocation attempts a capture claim. It carries no authority.
type RangeTransferByteRefusal struct {
	Ordinal  int
	Scope    string
	capacity *CapacityRefusal
}

func (e *RangeTransferByteRefusal) Error() string                   { return e.capacity.Error() }
func (e *RangeTransferByteRefusal) Unwrap() error                   { return e.capacity }
func (e *RangeTransferByteRefusal) TransferByteRefusalOrdinal() int { return e.Ordinal }
func (e *RangeTransferByteRefusal) ByteMetrics() CapacityMetrics    { return *e.capacity.Metrics }

func rangeTransferByteRefusal(ordinal int, scope string, spent, requested, limit uint64) error {
	return &RangeTransferByteRefusal{ordinal, scope, capacityRefusal(CapacityBytes, "bytes", spent, requested, limit).(*CapacityRefusal)}
}

func (c *FolderRangeCapture) checkTransferBytes(ordinal int, amount uint64) error {
	if amount > durableRunLimit {
		return rangeTransferByteRefusal(ordinal, "per_transfer", 0, amount, durableRunLimit)
	}
	return c.checkCaptureTotal(ordinal, amount)
}

func (c *FolderRangeCapture) checkCaptureTotal(ordinal int, amount uint64) error {
	limit := c.ByteLimit
	if limit == 0 {
		limit = ^uint64(0) / 32
	}
	if c.used <= limit && amount > limit-c.used {
		return rangeTransferByteRefusal(ordinal, "capture_total", c.used, amount, limit)
	}
	if c.used > limit {
		return ErrDurableInventory
	}
	return nil
}

// Each slice pays for a contiguous prefix of the remaining selections. The
// first also pays for control and the sole owner open; it may stage none.
type captureSlice struct {
	end    int
	amount uint64
}

func planCaptureSlices(ordinal, count int, open, stage, cap uint64) ([]captureSlice, error) {
	if open > cap || count > 0 && stage > cap {
		return nil, rangeTransferByteRefusal(ordinal, "per_transfer", 0, max(open, stage), cap)
	}
	p := []captureSlice{{amount: open}}
	for i := 0; i < count; i++ {
		last := &p[len(p)-1]
		if stage > cap-last.amount {
			p = append(p, captureSlice{})
			last = &p[len(p)-1]
		}
		last.end, last.amount = i+1, last.amount+stage
	}
	return p, nil
}

func (c *FolderRangeCapture) Transfer(ctx context.Context, ordinal int, run, plan, obs string, owner sessionruntime.PrivateDiscoveryOwnedMethods) (is.RangeCapture, error) {
	return c.transfer(ctx, nil, ordinal, run, plan, obs, owner)
}
func (c *FolderRangeCapture) transfer(ctx context.Context, caller context.Context, ordinal int, run, plan, obs string, owner sessionruntime.PrivateDiscoveryOwnedMethods) (is.RangeCapture, error) {
	var zero is.RangeCapture
	if ctx == nil || c.Root == nil || !validDurableID(run) || plan == "" || obs == "" || ordinal != c.next || ordinal > 0 && (run != c.run || plan != c.plan) {
		return zero, &is.RangePreclaimRefusal{Cause: ErrDurableInventory, Reason: "capture_identity"}
	}
	if caller == nil && (ctx.Err() != nil || !time.Now().Before(c.Deadline)) {
		return zero, &is.RangePreclaimRefusal{Cause: ErrDurableInventory, Reason: "context_ended"}
	}
	dl, ok := ctx.Deadline()
	if !ok {
		return zero, &is.RangePreclaimRefusal{Cause: ErrDurableInventory, Reason: "missing_deadline"}
	}
	ctx, cancel := context.WithDeadline(ctx, c.Deadline)
	defer cancel()
	membership, bound := is.RangeTransferMembership(ctx, ordinal, run, plan, obs, owner)
	if !bound {
		return zero, &is.RangePreclaimRefusal{Cause: ErrDurableInventory, Reason: "transfer_binding"}
	}
	summary, live := owner.FolderSummary()
	count, n := summary.Count(), summary.Bytes()
	if owner.HasFolderMixed() {
		const maxBytes = 8 << 20
		switch {
		case !live:
			return zero, &is.RangePreclaimRefusal{Cause: ErrDurableInventory, Reason: "summary_unavailable"}
		case n > maxBytes:
			if membership == nil || count == 0 || count > 100 || (c.PacketLimit != 0 && uint64(ordinal) >= c.PacketLimit) {
				return zero, &is.RangePreclaimRefusal{Cause: ErrDurableInventory, Reason: "transfer_binding"}
			}
			prior := c.used
			members := membership()
			ref, err := c.storeRangeOriginals(ctx, ordinal, run, plan, obs, members, dl, owner)
			if err != nil {
				return zero, &is.RangePreclaimRefusal{Cause: err, Reason: "original_storage"}
			}
			seal, result, err := c.openRangeOriginals(ctx, ref, ordinal, run, plan, obs, members, dl)
			if err != nil {
				return zero, &is.RangePreclaimRefusal{Cause: err, Reason: "original_readback"}
			}
			remaining := uint64(durableRunLimit)
			if c.ByteLimit != 0 {
				if c.used >= c.ByteLimit {
					return zero, ErrDurableInventory
				}
				remaining = min(remaining, c.ByteLimit-c.used)
			}
			b, e := cat.NewReservedCompletionStep(dl, remaining, c.used, 0)
			if e != nil {
				return zero, e
			}
			queries := make([]sc.StoredQuery, len(seal.Queries))
			for i, q := range seal.Queries {
				queries[i] = sc.StoredQuery{Query: q.Query, Wire: q.Wire, Original: q.Original}
			}
			batch, e := sc.OpenStoredFolderBatch(ctx, c.Root, result, seal.Session, queries, b)
			if e != nil {
				return zero, e
			}
			beforeStage := c.used
			copyCapture := *c
			copyCapture.used = prior
			rec, claim, name, e := copyCapture.beginRange(ctx, ordinal, run, plan, obs, beforeStage-prior+remaining, remaining, dl, members)
			if e != nil {
				return zero, e
			}
			for _, t := range result.Targets {
				target := t.Requested.ID
				v := rangeSlot{Lead: is.PartitionLeadID(ordinal, target), Unavailable: batch.Unavailable(target)}
				if v.Unavailable == "" {
					v.Source, e = sc.StageMixedFolderInput(ctx, c.Root, run, v.Lead, target, batch, b)
					if e != nil {
						return zero, errors.Join(ErrRangeCaptureSpent, e)
					}
				}
				rec.Slots = append(rec.Slots, v)
			}
			raw, e := json.Marshal(rec)
			if e != nil || len(raw) > 16384 {
				return zero, ErrRangeCaptureSpent
			}
			ref, e = publication.StoreObject(c.Root, "folder-range-receipt-", raw)
			if e != nil {
				return zero, errors.Join(ErrRangeCaptureSpent, e)
			}
			got, e := publication.ReadObject(c.Root, "folder-range-receipt-", ref)
			if e != nil || !bytes.Equal(got, raw) || ctx.Err() != nil {
				return zero, ErrRangeCaptureSpent
			}
			// Publish the receipt pointer into the unique ordinal claim only after
			// verifying its immutable source manifest. A lost process cannot replay it.
			rec.Slots = nil
			rec.Receipt = ref
			rec.Status = "CAPTURED"
			sealed, _ := json.Marshal(rec)
			if _, e = publication.CommitBoundFile(ctx, c.Root, name, claim, sealed); e != nil {
				return zero, errors.Join(ErrRangeCaptureSpent, e)
			}
			c.previous = ref
			c.run, c.plan, c.used, c.next = run, plan, rec.Used, ordinal+1
			captured := is.RangeCapture{Ref: ref, Used: c.used, Observation: obs}
			if m := owner.FrozenDocumentManifest(); m != nil {
				captured.DocumentReadWork = m.ReadWork
			}
			return captured, nil
		}
	}
	if caller != nil && (count != 0 || n != 0) {
		caller = nil
		if ctx.Err() != nil || !time.Now().Before(c.Deadline) {
			return zero, &is.RangePreclaimRefusal{Cause: ErrDurableInventory, Reason: "context_ended"}
		}
	}
	// OpenMixedFolderBatch reserves 16n; each take reserves 4n. Allow a
	// bounded further 4n per target for encoding and retaining the staged
	// object. The stager enforces both of its actual reservations inside this
	// claim; an oversized object cannot escape the paid slice.
	control := uint64(32768 + 8192*count)
	amount := control + n*(16+8*uint64(count))
	slices, err := planCaptureSlices(ordinal, count, control+16*n, 8*n, durableRunLimit)
	if err != nil {
		return zero, err
	}
	if err := c.checkCaptureTotal(ordinal, amount); err != nil {
		return zero, err
	}
	if c.PacketLimit != 0 && uint64(ordinal) >= c.PacketLimit {
		return zero, capacityRefusal(CapacityPackets, "packets", uint64(ordinal), 1, c.PacketLimit)
	}
	if count == 0 {
		// No source take or semantic operation is authorized by this transition.
		// Validate the quote, then persist its debit and terminal receipt together.
		if c.used > ^uint64(0)/32-amount || (caller == nil && !time.Now().Before(dl)) || time.Until(dl) > 180*time.Second {
			return zero, ErrDurableInventory
		}
		rec := c.rangeRecord(ordinal, run, plan, obs, amount, n*16, dl, cat.NativeDigestV3([]byte("null")))
		rec.Traversal = is.RangeTraversalUsage(ctx)
		rec.InlineEmpty = true
		rec.Status = "EMPTY_RECEIPT"
		preimage, _ := json.Marshal(rec)
		ref := publication.StoredObject{ID: cat.NativeDigestV3(preimage)[7:], Bytes: len(preimage)}
		rec.Status = "CAPTURED"
		rec.Receipt = ref
		raw, _ := json.Marshal(rec)
		if !ref.Valid() || len(raw) > 2048 {
			return zero, ErrDurableInventory
		}
		if caller != nil {
			ctx = caller
			if ctx.Err() != nil {
				return zero, ctx.Err()
			}
		}
		if err := claimRange(ctx, c.Root, fmt.Sprintf("folder-range-%s-%06d", run, ordinal), raw); err != nil {
			return zero, err
		}
		if ctx.Err() != nil {
			return zero, errors.Join(ErrRangeCaptureSpent, ctx.Err())
		}
		c.previous = ref
		c.run, c.plan, c.used, c.next = run, plan, rec.Used, ordinal+1
		return is.RangeCapture{InlineEmpty: true, Ref: ref, Used: c.used, Observation: obs}, nil
	}
	// Validate every prepaid operation before the permanent absence claim.
	budgets := make([]*cat.CallerBudgetV3, len(slices))
	prior := c.used
	for i, s := range slices {
		budgets[i], err = cat.NewReservedCompletionStep(dl, s.amount, prior, 0)
		if err != nil {
			return zero, err
		}
		prior += s.amount
	}
	if err := budgets[0].Reserve(ctx, control); err != nil {
		return zero, err
	}
	rec, claim, name, e := c.beginRange(ctx, ordinal, run, plan, obs, amount, n*(16+5*uint64(count)), dl, membership())
	if e != nil {
		return zero, e
	}
	{
		batch, e := sc.OpenMixedFolderBatch(ctx, owner, budgets[0])
		if e != nil {
			return zero, errors.Join(ErrRangeCaptureSpent, e)
		}
		which := 0
		for i := 0; i < count; i++ {
			target := summary.ID(i)
			if i == slices[which].end {
				which++
			}
			b := budgets[which]
			v := rangeSlot{Lead: is.PartitionLeadID(ordinal, target), Unavailable: batch.Unavailable(target)}
			if v.Unavailable == "" {
				v.Source, e = sc.StageMixedFolderInput(ctx, c.Root, run, v.Lead, target, batch, b)
				if e != nil {
					return zero, errors.Join(ErrRangeCaptureSpent, e)
				}
			}
			rec.Slots = append(rec.Slots, v)
		}
	}
	raw, e := json.Marshal(rec)
	if e != nil || !captureReceiptFits(len(raw), control) {
		return zero, ErrRangeCaptureSpent
	}
	ref, e := publication.StoreObject(c.Root, "folder-range-receipt-", raw)
	if e != nil {
		return zero, errors.Join(ErrRangeCaptureSpent, e)
	}
	got, e := publication.ReadObject(c.Root, "folder-range-receipt-", ref)
	if e != nil || !bytes.Equal(got, raw) || ctx.Err() != nil {
		return zero, ErrRangeCaptureSpent
	}
	// Publish the receipt pointer into the unique ordinal claim only after
	// verifying its immutable source manifest. A lost process cannot replay it.
	rec.Slots = nil
	rec.Receipt = ref
	rec.Status = "CAPTURED"
	sealed, _ := json.Marshal(rec)
	if _, e = publication.CommitBoundFile(ctx, c.Root, name, claim, sealed); e != nil {
		return zero, errors.Join(ErrRangeCaptureSpent, e)
	}
	c.previous = ref
	c.run, c.plan, c.used, c.next = run, plan, rec.Used, ordinal+1
	result := is.RangeCapture{Ref: ref, Used: c.used, Observation: obs}
	if m := owner.FrozenDocumentManifest(); m != nil {
		result.DocumentReadWork = m.ReadWork
	}
	return result, nil
}

func claimRange(ctx context.Context, root *publication.Root, name string, claim []byte) error {
	verify := func(got []byte) error {
		if !bytes.Equal(got, claim) {
			return ErrDurableInventory
		}
		return nil
	}
	cr, e := publication.CompareAndReplaceBoundFile(ctx, root, name, publication.BoundFilePredecessor{Absent: true, Selector: name}, claim, verify)
	if e != nil || cr == nil || !cr.Committed || cr.Outcome != publication.CASOutcomeCommitted || cr.VerificationStatus != "VERIFIED" || cr.DirectorySyncStatus != publication.DirectorySyncComplete || cr.CloseStatus != publication.CloseComplete {
		return errors.Join(ErrRangeCaptureSpent, e)
	}
	return nil
}

// A failed seal never loses preceding range debits or in-flight seal work. No
// source object is opened and no semantic task is issued by this ledger.
func (s DurableStore) rangeSealBudget(ctx context.Context, deadline time.Time, run string, last is.RangeCapture, limit uint64) (*cat.CallerBudgetV3, error) {
	name := "folder-range-seal-" + run
	var old []byte
	var seal *fixtureSealDebit
	var cutoff int64
	if !deadline.IsZero() {
		cutoff = deadline.UnixNano()
	}
	record := func(ctx context.Context, prior, used uint64) error {
		if next, ok := ctx.Value(fixtureSealKey{}).(fixtureSealDebit); ok {
			if seal != nil {
				return ErrRangeCaptureSpent
			}
			next.Spent = used
			seal = &next
		}
		raw, e := json.Marshal(struct {
			Last        publication.StoredObject
			Prior, Used uint64
			Deadline    int64
			Seal        *fixtureSealDebit `json:",omitempty"`
		}{last.Ref, prior, used, cutoff, seal})
		if e != nil || len(raw) > 512 {
			return ErrDurableInventory
		}
		if old == nil {
			e = claimRange(ctx, s.Root, name, raw)
		} else {
			_, e = publication.CommitBoundFile(ctx, s.Root, name, old, raw)
		}
		if e == nil {
			old = raw
		}
		return e
	}
	if deadline.IsZero() {
		return cat.NewRecordedUntimedDataStep(limit, last.Used, sealRecordCost, record)
	}
	return cat.NewRecordedCompletionStep(deadline, limit, last.Used, sealRecordCost, record)
}

func (c *FolderRangeCapture) rangeRecord(ordinal int, run, plan, obs string, amount, forecast uint64, dl time.Time, members string) rangeReceipt {
	expiry := c.Deadline.UnixNano()
	if c.operationOnly {
		expiry = 0
	}
	return rangeReceipt{Run: run, Plan: plan, Observation: obs, Ordinal: ordinal, Members: members, ByteLimit: c.ByteLimit, PacketLimit: c.PacketLimit, Previous: c.previous, Status: "CLAIMED", OwnerDeadline: dl.UnixNano(), Forecast: forecast, Before: c.used, Used: c.used + amount, Deadline: expiry}
}
func (c *FolderRangeCapture) beginRange(ctx context.Context, ordinal int, run, plan, obs string, amount, forecast uint64, dl time.Time, members string) (rangeReceipt, []byte, string, error) {
	rec := c.rangeRecord(ordinal, run, plan, obs, amount, forecast, dl, members)
	rec.Traversal = is.RangeTraversalUsage(ctx)
	claim, _ := json.Marshal(rec)
	name := fmt.Sprintf("folder-range-%s-%06d", run, ordinal)
	if e := claimRange(ctx, c.Root, name, claim); e != nil {
		return rec, nil, "", e
	}
	return rec, claim, name, nil
}

// The inline ordinal is the only stored copy. The live ref commits all fields
// in its canonical preimage; never infer an empty receipt from a missing file.
const maxCaptureReceiptBytes = 8 << 20

// The frozen control grant covers encoding, hashing, storage and readback.
func captureReceiptFits(size int, control uint64) bool {
	return size > 0 && size <= maxCaptureReceiptBytes && uint64(size) <= control/4
}

func readCaptureReceipt(ctx context.Context, root *publication.Root, run string, i int, r is.RangeCapture) ([]byte, error) {
	if !r.InlineEmpty {
		return publication.ReadObject(root, "folder-range-receipt-", r.Ref)
	}
	name := fmt.Sprintf("folder-range-%s-%06d", run, i)
	raw, e := publication.ReadVerifiedBoundFileCheckedContext(ctx, root, name, 2048)
	var rec rangeReceipt
	if e != nil || json.Unmarshal(raw, &rec) != nil || !rec.InlineEmpty || rec.Status != "CAPTURED" || rec.Receipt != r.Ref || rec.Slots != nil || rec.Run != run || rec.Ordinal != i || rec.Members != cat.NativeDigestV3([]byte("null")) {
		return nil, ErrDurableInventory
	}
	canonical, _ := json.Marshal(rec)
	if !bytes.Equal(canonical, raw) {
		return nil, ErrDurableInventory
	}
	rec.Receipt = publication.StoredObject{}
	rec.Status = "EMPTY_RECEIPT"
	b, _ := json.Marshal(rec)
	if len(b) != r.Ref.Bytes || cat.NativeDigestV3(b) != "sha256:"+r.Ref.ID {
		return nil, ErrDurableInventory
	}
	return b, nil
}
func (s DurableStore) sealRangeManifest(ctx context.Context, q *Request, acct *pa.Coverage, ranges []is.RangeCapture, receiptExpiry int64, b *cat.CallerBudgetV3) ([]rangeSlot, uint64, error) {
	var slots []rangeSlot
	var forecastRange uint64
	if len(ranges) > 0 {

		if acct == nil || len(acct.Ranges) != len(ranges) || len(q.Manifest.Leads) != 0 {
			return nil, 0, ErrDurableInventory
		}
		var previous uint64
		var prefix publication.StoredObject
		for i, r := range ranges {
			if !r.Ref.Valid() || r.Ref.Bytes > maxCaptureReceiptBytes || b.Reserve(ctx, fixtureSealWork(ctx, r)) != nil {
				return nil, 0, ErrDurableInventory
			}
			raw, e := readCaptureReceipt(ctx, s.Root, acct.Run, i, r)
			var rec rangeReceipt
			status := "CLAIMED"
			if r.InlineEmpty {
				status = "EMPTY_RECEIPT"
			}
			if e != nil || json.Unmarshal(raw, &rec) != nil || rec.Run != acct.Run || rec.Plan != acct.Plan || rec.Ordinal != i || rec.Members != r.Members || rec.ByteLimit != q.BudgetBytes || rec.PacketLimit != q.CompletionPacketLimit || rec.InlineEmpty != r.InlineEmpty || rec.Status != status || rec.Receipt != (publication.StoredObject{}) || rec.Observation != r.Observation || rec.Before != previous || rec.Used != r.Used || rec.Used <= previous || rec.Previous != prefix || rec.OwnerDeadline <= 0 || rec.Deadline != receiptExpiry {
				return nil, 0, ErrDurableInventory
			}
			var ids []string
			for _, slot := range rec.Slots {
				ids = append(ids, slot.Lead)
			}
			membership, _ := json.Marshal(ids)
			if cat.NativeDigestV3(membership) != r.Members {
				return nil, 0, ErrDurableInventory
			}
			committed := rec
			committed.Slots = nil
			committed.Receipt = r.Ref
			committed.Status = "CAPTURED"
			want, _ := json.Marshal(committed)
			if _, ok := ctx.Value(fixtureSealKey{}).(fixtureSealDebit); ok && !r.InlineEmpty && len(want) > r.Ref.Bytes+128 {
				return nil, 0, ErrDurableInventory
			}
			got, e := publication.ReadVerifiedBoundFileCheckedContext(ctx, s.Root, fmt.Sprintf("folder-range-%s-%06d", acct.Run, i), int64(len(want)))
			if e != nil || !bytes.Equal(want, got) {
				return nil, 0, ErrDurableInventory
			}
			prefix = r.Ref
			forecastRange += rec.Forecast
			previous = r.Used
			for k := 0; k < r.CandidateOriginalCount(); k++ {
				prefix, ref := r.CandidateOriginal(k)
				if ref.Bytes > 1<<20 || b.Reserve(ctx, uint64(ref.Bytes)*8+4096) != nil {
					return nil, 0, ErrDurableInventory
				}
				raw, e := publication.ReadObject(s.Root, "inventory-preparation-source-", ref)
				var v struct {
					Lead  string
					Trace json.RawMessage
				}
				var tr struct{ Target string }
				if e != nil || json.Unmarshal(raw, &v) != nil || json.Unmarshal(v.Trace, &tr) != nil || tr.Target == "" || v.Lead != prefix+tr.Target {
					return nil, 0, ErrDurableInventory
				}
				rec.Slots = append(rec.Slots, rangeSlot{Lead: v.Lead, Source: ref})
				forecastRange += uint64(ref.Bytes)*32 + 32768
			}
			for _, slot := range rec.Slots {
				q.Manifest.Leads = append(q.Manifest.Leads, Lead{ID: slot.Lead, Provenance: fmt.Sprintf("selected by frozen range %d", i)})
				slots = append(slots, slot)
			}
		}
		// Sealed slots carry originals; none authorize a new native attempt.
		q.MaxNativeAttempts = 0
	}
	return slots, forecastRange, nil
}

const sealRecordCost uint64 = 32 * 512

type RangeSealCapacityRefusal struct {
	Scope        string
	RunSpent     uint64
	Metrics      CapacityMetrics
	JournalSpent bool
}

func (e *RangeSealCapacityRefusal) Error() string {
	return "range membership seal byte capacity refused"
}
func sealByteRefusal(spent, need, limit, prior, runLimit uint64, journal bool) error {
	scope := "RUN"
	total := spent
	if runLimit == 0 || runLimit > limit {
		scope = "STEP"
		spent -= prior
		limit -= prior
	}
	return &RangeSealCapacityRefusal{Scope: scope, RunSpent: total, Metrics: CapacityMetrics{Unit: "bytes", Spent: spent, Protected: need, Limit: limit, Available: limit - spent, Deficit: need - (limit - spent)}, JournalSpent: journal}
}

type fixtureSealKey struct{}
type fixtureSealDebit struct {
	State, Binding string
	Work, Spent    uint64
}

func fixtureSealWork(ctx context.Context, r is.RangeCapture) uint64 {
	n := uint64(r.Ref.Bytes)
	if _, fresh := ctx.Value(fixtureSealKey{}).(fixtureSealDebit); fresh && !r.InlineEmpty {
		n += n + 128
	}
	return 32*n + 4096
}
