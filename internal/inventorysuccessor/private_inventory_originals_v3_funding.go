package inventorysuccessor

// V3 keeps the entire V1 acquisition/storage allocation. These additional
// logical input passes pay the new representation explicitly; smaller JSON
// never discounts historical work. This is not a physical heap/time bound.
// For B admitted encoded bytes per referenced original and O references:
//   - frame read: bounded header/frame reconstruction, Reader body/RawMessage
//     copies, header strings and scans, consumed-frame hash: 12 B;
//   - strict checks: JSON v2 syntax/duplicate/EOF validation, disposable field
//     keys/raw-value copies, and unchanged presence/ID checks: 12 B;
//   - derived linkage: prepare/item decodes, reflection, frame/result hashes,
//     captured observation checks, query-source consistency: 12 B;
//   - copy/encoding: runtime frame copies, encoded-size walk, marshal/base64,
//     child and parent copies and exact readbacks: 12 B.
//
// The V3-only JSON v2 migration replaces the separate Fields/RejectDuplicates
// walks with one Unmarshal into disposable raw values. ReadValue validates each
// value before its copy; Unmarshal checks EOF. No retained/cache authority is
// introduced. Keep the conservative strict-check allowance rather than rebate
// eliminated scans; original framing/linkage/copy terms remain fully charged.
//
// Classification separately reserves 16 B for jsontext token decoding:
// bounded buffer growth/moves, literal decoding/copies, whitespace
// lookahead and closing-token/EOF processing. Add two 4096-byte scratch terms
// per original for the writer's two decoders; history's one decoder per
// reference is also covered. The two writer results occupy disjoint frame
// bytes totaling <= B. No earlier pass/scratch is borrowed. X=64B+819200O,
// H=148B+1638400O. These are conservative logical allowances, not measured
// throughput, physical heap containment, or a claim that decoding is copy-free.
// Add two 4096-byte reader buffers/entries per frame, at most 3*(1+32)
// frames per original. Outer strict decode is separately prepaid by history's
// existing 8B read debit. The fixed term also dominates tiny-frame entries.
// X is parser currency; H=2X+2R+W with R=8B and W=4B covers the added
// read/hash and write/readback passes. Every repeated reference pays again.
// All 14 coordinates are checked, including the 32H work coordinate. Provider
// and time coordinates remain zero; no new acquisition or deadline is granted.
const (
	originalV3ClassificationPasses  uint64 = 16
	originalV3ClassificationScratch uint64 = 2 * 4096
	originalV3ReaderPasses          uint64 = 12
	originalV3StrictPasses          uint64 = 12
	originalV3LinkagePasses         uint64 = 12
	originalV3CopyEncodingPasses    uint64 = 12
	originalV3FrameScratch          uint64 = 2 * 4096
	originalV3FramesPerOriginal     uint64 = 3 * (1 + 32)
	originalV3ReadPasses            uint64 = 8
	originalV3WritePasses           uint64 = 4
)

func retainedOriginalSupplementV3(b, o uint64) (uint64, [14]uint64, bool) {
	var v [14]uint64
	max := ^uint64(0)
	passes := originalV3ReaderPasses + originalV3StrictPasses + originalV3LinkagePasses + originalV3CopyEncodingPasses + originalV3ClassificationPasses
	fixed := originalV3FrameScratch*originalV3FramesPerOriginal + originalV3ClassificationScratch
	if o > max/fixed || b > (max-o*fixed)/passes {
		return 0, v, false
	}
	x := passes*b + fixed*o
	// R=8B, W=4B, so 2R+W=20B. Check before any multiplication.
	rw := 2*originalV3ReadPasses + originalV3WritePasses
	if b > max/rw || x > (max-rw*b)/2 {
		return 0, v, false
	}
	h := 2*x + rw*b
	if h > max/32 || o > max/originalV3FramesPerOriginal {
		return 0, v, false
	}
	v[0], v[1], v[2], v[4], v[7], v[9] = h, originalV3ReadPasses*b, originalV3WritePasses*b, x, 32*h, originalV3FramesPerOriginal*o
	return h, v, true
}

func originalPolicyV3(p *InventoryLinuxConfigV1) string {
	if p == nil {
		return ""
	}
	return p.OriginalRetention
}
func addOriginalQuoteV3(h uint64, v [14]uint64, ok bool, b, o uint64) (uint64, [14]uint64, bool) {
	x, d, valid := retainedOriginalSupplementV3(b, o)
	if !ok || !valid || x > ^uint64(0)-h {
		return 0, [14]uint64{}, false
	}
	for i, n := range d {
		if n > ^uint64(0)-v[i] {
			return 0, [14]uint64{}, false
		}
		v[i] += n
	}
	return h + x, v, true
}
func InventoryRetainedBatchQuoteForPolicyV3(q uint64, p *InventoryLinuxConfigV1) (uint64, [14]uint64, bool) {
	switch originalPolicyV3(p) {
	case "":
		return InventoryRetainedBatchQuoteV1(q)
	case InventoryOriginalRetentionPolicyV2:
		return 0, [14]uint64{}, false // quarantined candidate policy
	case InventoryOriginalRetentionPolicyV3:
		h, v, ok := InventoryRetainedBatchQuoteV1(q)
		if !ok {
			return 0, [14]uint64{}, false
		}
		return addOriginalQuoteV3(h, v, true, q*retainedOriginalMaxBytesV3, q)
	}
	return 0, [14]uint64{}, false
}
func InventoryRetainedHistoryQuoteForPolicyV3(r, b, o uint64, p *InventoryLinuxConfigV1) (uint64, [14]uint64, bool) {
	switch originalPolicyV3(p) {
	case "":
		return InventoryRetainedHistoryQuoteV1(r, b, o)
	case InventoryOriginalRetentionPolicyV2:
		return 0, [14]uint64{}, false // quarantined candidate policy
	case InventoryOriginalRetentionPolicyV3:
		h, v, ok := InventoryRetainedHistoryQuoteV1(r, b, o)
		if !ok || r == 0 {
			return h, v, ok
		}
		return addOriginalQuoteV3(h, v, true, b, o)
	}
	return 0, [14]uint64{}, false
}
func InventoryRetainedInspectionQuoteForPolicyV3(r, b, o uint64, p *InventoryLinuxConfigV1) (uint64, [14]uint64, bool) {
	switch originalPolicyV3(p) {
	case "":
		return InventoryRetainedInspectionQuoteV1(r, b, o)
	case InventoryOriginalRetentionPolicyV2:
		return 0, [14]uint64{}, false // quarantined candidate policy
	case InventoryOriginalRetentionPolicyV3:
		h, v, ok := InventoryRetainedInspectionQuoteV1(r, b, o)
		return addOriginalQuoteV3(h, v, ok, b, o)
	}
	return 0, [14]uint64{}, false
}
func retentionProfileForPolicyV3(policy string) InventoryRetentionProfileV1 {
	if policy == InventoryOriginalRetentionPolicyV2 {
		return InventoryRetentionProfileV1{} // unsupported, never a cheaper fallback
	}
	p := NewInventoryRetentionProfileV1()
	if policy == InventoryOriginalRetentionPolicyV3 {
		h, v, ok := retainedOriginalSupplementV3(retainedOriginalMaxBytesV3, 1)
		if !ok {
			panic("fixed V3 representation quote overflow")
		}
		p.ControlBytes += h
		for i, n := range v {
			p.Child[i] += n
			p.Allocation[i] += n
		}
	}
	return p
}
