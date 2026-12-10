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
	"os"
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
	InlineEmpty            bool `json:",omitempty"`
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

func (c *FolderRangeCapture) Transfer(ctx context.Context, ordinal int, run, plan, obs string, owner sessionruntime.PrivateDiscoveryOwnedMethods) (is.RangeCapture, error) {
	return c.transfer(ctx, nil, ordinal, run, plan, obs, owner)
}
func (c *FolderRangeCapture) transfer(ctx context.Context, caller context.Context, ordinal int, run, plan, obs string, owner sessionruntime.PrivateDiscoveryOwnedMethods) (is.RangeCapture, error) {
	if ordinal == 0 {
		fmt.Fprintf(os.Stderr, "DENSE0 range.Transfer enter\n")
	}
	var zero is.RangeCapture
	if ctx == nil || c.Root == nil || !validDurableID(run) || plan == "" || obs == "" || ordinal != c.next || ordinal > 0 && (run != c.run || plan != c.plan) || caller == nil && (ctx.Err() != nil || !time.Now().Before(c.Deadline)) {
		if ordinal == 0 {
			fmt.Fprintf(os.Stderr, "DENSE0 range.Transfer return@4 return zero, ErrDurableInventory\n")
		}
		return zero, ErrDurableInventory
	}
	dl, ok := ctx.Deadline()
	if !ok {
		if ordinal == 0 {
			fmt.Fprintf(os.Stderr, "DENSE0 range.Transfer return@8 return zero, ErrDurableInventory\n")
		}
		return zero, ErrDurableInventory
	}
	ctx, cancel := context.WithDeadline(ctx, c.Deadline)
	defer cancel()
	var ids []string
	var n uint64
	if owner.HasFolderMixed() {
		ids, n, ok = owner.FolderSelections()
		if !ok || n > 8<<20 || len(ids) > 100 {
			if ordinal == 0 {
				fmt.Fprintf(os.Stderr, "DENSE0 range.Transfer return@17 return zero, ErrDurableInventory\n")
			}
			return zero, ErrDurableInventory
		}
	}
	if caller != nil && (len(ids) != 0 || n != 0) {
		caller = nil
		if ctx.Err() != nil || !time.Now().Before(c.Deadline) {
			if ordinal == 0 {
				fmt.Fprintf(os.Stderr, "DENSE0 range.Transfer return@23 return zero, ErrDurableInventory\n")
			}
			return zero, ErrDurableInventory
		}
	}
	// OpenMixedFolderBatch reserves 16n; each take reserves 4n. Allow a
	// bounded further 4n per target for encoding and retaining the staged
	// object. The stager enforces both of its actual reservations inside this
	// claim; an oversized object cannot escape the paid slice.
	control := uint64(32768 + 8192*len(ids))
	amount := control + n*(16+8*uint64(len(ids)))
	if err := c.checkTransferBytes(ordinal, amount); err != nil {
		return zero, err
	}
	if c.PacketLimit != 0 && uint64(ordinal) >= c.PacketLimit {
		if ordinal == 0 {
			fmt.Fprintf(os.Stderr, "DENSE0 range.Transfer return@46 return zero, capacityRefusal(CapacityPackets, \"packets\", uint64(ordinal), 1, c.PacketLimit)\n")
		}
		return zero, capacityRefusal(CapacityPackets, "packets", uint64(ordinal), 1, c.PacketLimit)
	}
	var leads []string
	for _, id := range ids {
		leads = append(leads, is.PartitionLeadID(ordinal, id))
	}
	identity, _ := json.Marshal(leads)
	if len(ids) == 0 {
		// No source take or semantic operation is authorized by this transition.
		// Validate the quote, then persist its debit and terminal receipt together.
		if c.used > ^uint64(0)/32-amount || (caller == nil && !time.Now().Before(dl)) || time.Until(dl) > 180*time.Second {
			if ordinal == 0 {
				fmt.Fprintf(os.Stderr, "DENSE0 range.Transfer return@57 return zero, ErrDurableInventory\n")
			}
			return zero, ErrDurableInventory
		}
		rec := c.rangeRecord(ordinal, run, plan, obs, amount, n*16, dl, cat.NativeDigestV3(identity))
		rec.InlineEmpty = true
		rec.Status = "EMPTY_RECEIPT"
		preimage, _ := json.Marshal(rec)
		ref := publication.StoredObject{ID: cat.NativeDigestV3(preimage)[7:], Bytes: len(preimage)}
		rec.Status = "CAPTURED"
		rec.Receipt = ref
		raw, _ := json.Marshal(rec)
		if !ref.Valid() || len(raw) > 2048 {
			if ordinal == 0 {
				fmt.Fprintf(os.Stderr, "DENSE0 range.Transfer return@68 return zero, ErrDurableInventory\n")
			}
			return zero, ErrDurableInventory
		}
		if caller != nil {
			ctx = caller
			if ctx.Err() != nil {
				if ordinal == 0 {
					fmt.Fprintf(os.Stderr, "DENSE0 range.Transfer return@73 return zero, ctx.Err()\n")
				}
				return zero, ctx.Err()
			}
		}
		if ordinal == 0 {
			fmt.Fprintf(os.Stderr, "DENSE0 range.Transfer inline claim commit start raw_bytes=%d\n", len(raw))
		}
		if err := claimRange(ctx, c.Root, fmt.Sprintf("folder-range-%s-%06d", run, ordinal), raw); err != nil {
			if ordinal == 0 {
				fmt.Fprintf(os.Stderr, "DENSE0 range.Transfer return@77 return zero, err\n")
			}
			return zero, err
		}
		if ctx.Err() != nil {
			if ordinal == 0 {
				fmt.Fprintf(os.Stderr, "DENSE0 range.Transfer return@80 return zero, errors.Join(ErrRangeCaptureSpent, ctx.Err())\n")
			}
			return zero, errors.Join(ErrRangeCaptureSpent, ctx.Err())
		}
		c.previous = ref
		c.run, c.plan, c.used, c.next = run, plan, rec.Used, ordinal+1
		if ordinal == 0 {
			fmt.Fprintf(os.Stderr, "DENSE0 range.Transfer return@84 return is.RangeCapture{InlineEmpty: true, Ref: ref, Used: c.used, Observation: obs}, nil\n")
		}
		return is.RangeCapture{InlineEmpty: true, Ref: ref, Used: c.used, Observation: obs}, nil
	}
	rec, claim, name, e := c.beginRange(ctx, ordinal, run, plan, obs, amount, n*(16+5*uint64(len(ids))), dl, cat.NativeDigestV3(identity))
	if e != nil {
		if ordinal == 0 {
			fmt.Fprintf(os.Stderr, "DENSE0 range.Transfer return@88 return zero, e\n")
		}
		return zero, e
	}
	b, e := cat.NewReservedCompletionStep(dl, amount, c.used, 0)
	if e != nil || b.Reserve(ctx, control) != nil {
		if ordinal == 0 {
			fmt.Fprintf(os.Stderr, "DENSE0 range.Transfer return@92 return zero, ErrRangeCaptureSpent\n")
		}
		return zero, ErrRangeCaptureSpent
	}
	if len(ids) > 0 {
		batch, e := sc.OpenMixedFolderBatch(ctx, owner, b)
		if e != nil {
			if ordinal == 0 {
				fmt.Fprintf(os.Stderr, "DENSE0 range.Transfer return@97 return zero, errors.Join(ErrRangeCaptureSpent, e)\n")
			}
			return zero, errors.Join(ErrRangeCaptureSpent, e)
		}
		for _, target := range ids {
			v := rangeSlot{Lead: is.PartitionLeadID(ordinal, target), Unavailable: batch.Unavailable(target)}
			if v.Unavailable == "" {
				v.Source, e = sc.StageMixedFolderInput(ctx, c.Root, run, v.Lead, target, batch, b)
				if e != nil {
					if ordinal == 0 {
						fmt.Fprintf(os.Stderr, "DENSE0 range.Transfer return@104 return zero, errors.Join(ErrRangeCaptureSpent, e)\n")
					}
					return zero, errors.Join(ErrRangeCaptureSpent, e)
				}
			}
			rec.Slots = append(rec.Slots, v)
		}
	}
	raw, e := json.Marshal(rec)
	if e != nil || len(raw) > 16384 {
		if ordinal == 0 {
			fmt.Fprintf(os.Stderr, "DENSE0 range.Transfer return@112 return zero, ErrRangeCaptureSpent\n")
		}
		return zero, ErrRangeCaptureSpent
	}
	ref, e := publication.StoreObject(c.Root, "folder-range-receipt-", raw)
	if e != nil {
		if ordinal == 0 {
			fmt.Fprintf(os.Stderr, "DENSE0 range.Transfer return@116 return zero, errors.Join(ErrRangeCaptureSpent, e)\n")
		}
		return zero, errors.Join(ErrRangeCaptureSpent, e)
	}
	got, e := publication.ReadObject(c.Root, "folder-range-receipt-", ref)
	if e != nil || !bytes.Equal(got, raw) || ctx.Err() != nil {
		if ordinal == 0 {
			fmt.Fprintf(os.Stderr, "DENSE0 range.Transfer return@120 return zero, ErrRangeCaptureSpent\n")
		}
		return zero, ErrRangeCaptureSpent
	}
	// Publish the receipt pointer into the unique ordinal claim only after
	// verifying its immutable source manifest. A lost process cannot replay it.
	rec.Slots = nil
	rec.Receipt = ref
	rec.Status = "CAPTURED"
	sealed, _ := json.Marshal(rec)
	if _, e = publication.CommitBoundFile(ctx, c.Root, name, claim, sealed); e != nil {
		if ordinal == 0 {
			fmt.Fprintf(os.Stderr, "DENSE0 range.Transfer return@129 return zero, errors.Join(ErrRangeCaptureSpent, e)\n")
		}
		return zero, errors.Join(ErrRangeCaptureSpent, e)
	}
	c.previous = ref
	c.run, c.plan, c.used, c.next = run, plan, rec.Used, ordinal+1
	if ordinal == 0 {
		fmt.Fprintf(os.Stderr, "DENSE0 range.Transfer return@133 return is.RangeCapture{Ref: ref, Used: c.used, Observation: obs}, nil\n")
	}
	return is.RangeCapture{Ref: ref, Used: c.used, Observation: obs}, nil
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
	claim, _ := json.Marshal(rec)
	name := fmt.Sprintf("folder-range-%s-%06d", run, ordinal)
	if e := claimRange(ctx, c.Root, name, claim); e != nil {
		return rec, nil, "", e
	}
	return rec, claim, name, nil
}

// The inline ordinal is the only stored copy. The live ref commits all fields
// in its canonical preimage; never infer an empty receipt from a missing file.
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
			if !r.Ref.Valid() || r.Ref.Bytes > 16384 || b.Reserve(ctx, fixtureSealWork(ctx, r)) != nil {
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
			for _, slot := range rec.Slots {
				q.Manifest.Leads = append(q.Manifest.Leads, Lead{ID: slot.Lead, Provenance: fmt.Sprintf("selected by frozen range %d", i)})
				slots = append(slots, slot)
			}
		}
		q.MaxNativeAttempts = len(slots)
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
