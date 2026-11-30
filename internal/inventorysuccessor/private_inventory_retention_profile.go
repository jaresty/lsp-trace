package inventorysuccessor

import "time"

const InventoryRetainedHeadVersionV1 = "lsp-trace.durable-inventory-retained-head.v1"
const InventoryRetainedConfigVersionV1 = "lsp-trace.inventory-retained-config.v1"

// InventoryRetentionProfileV1 quotes one original conversion, independently of
// selected M/P/S. Provider coordinates are zero: conversion performs no RPC.
// Bootstrap retains the conservative five-verifier discovery allowance rather
// than discounting it merely because some conversions use fewer readbacks.
type InventoryRetentionProfileV1 struct {
	Child, Bootstrap, Allocation [14]uint64
	ControlBytes                 uint64
}

// InventoryRetainedBatchQuoteV1 reserves native acquisition and an undiscounted
// conversion+bootstrap for every possible query, including documentSymbol. This
// is a finite per-operation bound, not a job-total query bound. Unused capacity
// remains spent; an interrupted operation cannot be replayed or refunded.
func InventoryRetainedBatchQuoteV1(queries uint64) (uint64, [14]uint64, bool) {
	return InventoryRetainedBatchQuoteV2(queries, false)
}

// V2 adds a separately named prepaid frame-validation supplement. It does not
// recost V1, renew a lease, or infer authority from a quote.
func InventoryRetainedBatchQuoteV2(queries uint64, originals bool) (uint64, [14]uint64, bool) {
	if queries < 1 || queries > 128 {
		return 0, [14]uint64{}, false
	}
	n, r := NewInventoryNativeProfileV1(), NewInventoryRetentionProfileV2(originals)
	h := n.ControlBytes
	if r.ControlBytes > (^uint64(0)-h)/queries {
		return 0, [14]uint64{}, false
	}
	h += queries * r.ControlBytes
	a := n.Allocation
	for i, v := range r.Allocation {
		if v > (^uint64(0)-a[i])/queries {
			return 0, [14]uint64{}, false
		}
		a[i] += queries * v
	}
	return h, a, true
}

// InventoryRetainedHistoryQuoteV1 is additional, never borrowed from acquisition.
// bytes/objects bound one exact prefix traversal including referenced originals,
// proofs and composites (repeated references count again). Parser ledger:
// 8B is debited before object reads for original decode/copy branches; a record
// additionally prepays 4*recordBytes (strict token/decode/RawMessage copies) and
// 100*16KiB for nested heads. Per record: five parent decodes <=50 head passes;
// four progress strict decodes <=16; enumeration <=4; member marshals <=6
// (JSON escaping even on error paths); comparisons <=4; terminal marshals <=4;
// reflection/copies <=16. Sum=100. Parent decode: envelope strict+copy <=4, fields strict+copy <=4,
// typed decode+copy <=2. Each head is capped at 16KiB BEFORE its nested decoder.
// Initial/final bounded control comparisons reserve another 32 head passes.
// No recursive history decode: reservation heads contain references, not records.
// Thus P=12B+100*16KiB*R+32*16KiB dominates both success and early-error paths.
// The existing history meter prepays each bundle before entry; no refunds.
// H adds 2P for parse/copy bookkeeping to the previous byte/object allowance.
// These are logical entry/input units, not hard Go heap or CPU-time bounds.
// Current-head read/hash reserves 64KiB; final readback uses the existing grant.
// Work retains the existing 32x logical rule. No provider currency is granted.
// Claimed counts are ceilings, not trusted facts: traversal checks before every
// read and must consume the exact totals. Zero prefix means zero extra charge.
func InventoryRetainedHistoryQuoteV1(records, bytes, objects uint64) (uint64, [14]uint64, bool) {
	var v [14]uint64
	if records == 0 {
		return 0, v, bytes == 0 && objects == 0
	}
	if bytes == 0 || objects < records || objects > ^uint64(0)-records {
		return 0, v, false
	}
	units := objects + records
	if units > ^uint64(0)/65536 || bytes > (^uint64(0)-units*65536)/128 {
		return 0, v, false
	}
	h := 128*bytes + 65536*units
	if records > (^uint64(0)-32*16384)/(100*16384) {
		return 0, v, false
	}
	parse := records*(100*16384) + 32*16384
	if bytes > (^uint64(0)-parse)/12 {
		return 0, v, false
	}
	parse += 12 * bytes
	if parse > (^uint64(0)-h)/2 {
		return 0, v, false
	}
	h += 2 * parse
	if h > ^uint64(0)/32 || bytes > (^uint64(0)-65536)/8 || units > ^uint64(0)/8 {
		return 0, v, false
	}
	v[0] = h
	v[1] = 8*bytes + 65536
	v[3] = 8 * units
	v[4] = parse
	v[7] = 32 * h
	v[8] = uint64(15 * time.Second)
	v[9] = 8 * units
	return h, v, true
}

// For F bounded input bytes and O referenced originals, X=32F+8192*99O
// pays frame/header reconstruction, bounded decoder/copies, strict duplicate
// and field scans, and exact comparisons, plus fixed per-frame scratch/entry.
// H=2X+2F; vector additions: Logical=H, ReadHash=F, Parser=X,
// Work=32H, Calls=99O. All other coordinates, including time/provider, are zero.
// History conservatively substitutes all referenced bytes/objects for F/O;
// repeated references are charged again. Checked before any frame effect.
func retainedFrameSupplementV2(f, o uint64) (uint64, [14]uint64, bool) {
	var v [14]uint64
	const fixed = 8192 * 99
	max := ^uint64(0)
	if o > max/fixed || f > (max-o*fixed)/32 {
		return 0, v, false
	}
	x := 32*f + fixed*o
	if f > max/2 || x > (max-2*f)/2 {
		return 0, v, false
	}
	h := 2*x + 2*f
	if h > max/32 || o > max/99 {
		return 0, v, false
	}
	v[0], v[1], v[4], v[7], v[9] = h, f, x, 32*h, 99*o
	return h, v, true
}

func InventoryRetainedHistoryQuoteV2(records, b, o uint64, originals bool) (uint64, [14]uint64, bool) {
	h, v, ok := InventoryRetainedHistoryQuoteV1(records, b, o)
	if !ok || !originals || records == 0 {
		return h, v, ok
	}
	extra, delta, valid := retainedFrameSupplementV2(b, o)
	if !valid || extra > ^uint64(0)-h {
		return 0, [14]uint64{}, false
	}
	for i, n := range delta {
		if n > ^uint64(0)-v[i] {
			return 0, [14]uint64{}, false
		}
		v[i] += n
	}
	return h + extra, v, true
}

func NewInventoryRetentionProfileV2(originals bool) InventoryRetentionProfileV1 {
	p := NewInventoryRetentionProfileV1()
	if !originals {
		return p
	}
	h, delta, ok := retainedFrameSupplementV2(3*131072, 1)
	if !ok {
		panic("fixed frame supplement overflow")
	}
	p.ControlBytes += h
	for i, n := range delta {
		p.Child[i] += n
		p.Allocation[i] += n
	}
	return p
}

func NewInventoryRetentionProfileV1() InventoryRetentionProfileV1 {
	now := time.Unix(1, 0)
	child, err := privateRetainedMixedQuoteV1(now, now.Add(15*time.Second))
	if err != nil {
		panic(err)
	}
	bootstrap := countersFromV2(NewInventoryNativeProfileV1().Bootstrap)
	allocation, err := addCountersV2(child, bootstrap)
	if err != nil {
		panic(err)
	}
	return InventoryRetentionProfileV1{Child: child.vector(), Bootstrap: bootstrap.vector(), Allocation: allocation.vector(), ControlBytes: InventoryNativeControlBytesV1}
}
