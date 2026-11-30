package inventorysuccessor

import (
	"context"
	"encoding/json"
	cat "lsp-trace/internal/provisionalfeaturecatalog"
	"lsp-trace/internal/scopejob"
)

// Pure retained-data parsing and quote arithmetic are platform-independent.
// These helpers grant no process, filesystem, or inspection authority; effectful
// history and inspection remain behind their existing platform/runtime gates.
func retainedDecodeContextV1(ctx context.Context, raw []byte, v any, strict bool) error {
	if ctx == nil || ctx.Err() != nil {
		return ErrPrivateDiscoveryOperationV2
	}
	var e error
	if strict {
		e = cat.DecodeNativeV3(raw, v)
	} else {
		e = json.Unmarshal(raw, v)
	}
	if e != nil {
		return e
	}
	return ctx.Err()
}

const InventoryInspectionReceiptBytesV1 = 65536

// Fixed control ledger, independent of chain length: <=128 16KiB head passes
// (owner/reservation/consumer/terminal), <=8 64KiB config passes, <=8 passes over
// the two already-bounded frozen segments, and <=8 receipt passes. A receipt has
// two <=16KiB heads encoded as base64 plus fixed fields, bounded by 64KiB.
// Read/hash covers <=16 heads, 4 configs, 8 segment/receipt passes; writes cover
// both CASes and immutable publication/readback with four-copy allowances.
// The shared history quote separately pays EVERY linked record/original read.
func InventoryRetainedInspectionQuoteV1(records, b, o uint64) (uint64, [14]uint64, bool) {
	return InventoryRetainedInspectionQuoteV2(records, b, o, false)
}

func InventoryRetainedInspectionQuoteV2(records, b, o uint64, originals bool) (uint64, [14]uint64, bool) {
	h, v, ok := InventoryRetainedHistoryQuoteV2(records, b, o, originals)
	if !ok || records == 0 {
		return 0, v, false
	}
	const head = uint64(16384)
	const config = uint64(65536)
	const receipt = uint64(InventoryInspectionReceiptBytesV1)
	p := 128*head + 8*config + 16*uint64(scopejob.SegmentBytes) + 8*receipt
	r := 16*head + 4*config + 16*uint64(scopejob.SegmentBytes) + 8*receipt
	w := 4*head + 4*receipt
	fixed := 2*p + 2*r + w + 64*65536
	if b > (^uint64(0)-receipt)/4 {
		return 0, v, false
	}
	output := 4*b + receipt
	if fixed > ^uint64(0)-h || output > (^uint64(0)-h-fixed)/3 {
		return 0, v, false
	}
	// Output JSON/base64 expansion is <=4B+receipt. Charge its marshal/copy
	// input separately as parser currency, not merely as an output allowance.
	h += fixed + 3*output
	if h > ^uint64(0)/32 {
		return 0, v, false
	}
	if output > ^uint64(0)-p {
		return 0, v, false
	}
	extra := [14]uint64{0, r, w, 64, p + output, 0, 0, 0, 0, 64, 0, 0, 0, output}
	for i, n := range extra {
		if n > ^uint64(0)-v[i] {
			return 0, v, false
		}
		v[i] += n
	}
	v[0] = h
	v[7] = 32 * h
	return h, v, true
}
