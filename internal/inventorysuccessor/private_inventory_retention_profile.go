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
	if queries < 1 || queries > 128 {
		return 0, [14]uint64{}, false
	}
	n, r := NewInventoryNativeProfileV1(), NewInventoryRetentionProfileV1()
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
