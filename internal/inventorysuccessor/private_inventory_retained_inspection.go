//go:build darwin || linux

package inventorysuccessor

import (
	"bytes"
	"context"
	"encoding/json"
	cat "lsp-trace/internal/provisionalfeaturecatalog"
	"lsp-trace/internal/publication"
	"lsp-trace/internal/scopejob"
	"reflect"
	"sync/atomic"
	"time"
)

// Processing authority is not original acquisition authority. This claim exists
// only between the existing owner's reservation CAS and its receipt CAS.
type InventoryRetainedInspectionClaimV1 struct {
	ParentHead, Nonce string
	Prefix, Requested publication.StoredObject
	Deadline          int64
}
type InventoryRetainedInspectionReceiptV1 struct{ ReservationBefore, ReservationClaim []byte }
type InventoryRetainedInspectionDataV1 struct {
	RunID, Head, Qualification string
	Prefix, Record, Previous   publication.StoredObject
	Evidence                   InventoryRetainedBatchEvidenceV1
	Artifacts                  map[string][]byte
}
type retainedInspectionCaptureV1 struct {
	now       func() time.Time // optional existing meter clock; production leaves nil
	requested publication.StoredObject
	found     bool
	data      InventoryRetainedInspectionDataV1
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

func retainedInspectionClaimFieldsV1(ctx context.Context, before, claimed []byte, c retainedConfigV1) (retainedProgressV1, error) {
	bad := ErrPrivateDiscoveryOperationV2
	p, pf, e := inventoryParentDecodeContextV1(ctx, before)
	if e != nil {
		return retainedProgressV1{}, bad
	}
	h, hf, e := inventoryParentDecodeContextV1(ctx, claimed)
	if e != nil {
		return retainedProgressV1{}, bad
	}
	a, e := retainedProgressContextV1(ctx, pf)
	if e != nil {
		return a, bad
	}
	b, e := retainedProgressContextV1(ctx, hf)
	if e != nil {
		return a, bad
	}
	if c.AcquisitionLimits == nil || !inventoryRetainedConfigMatchesHeadV1(p.Schema, c) || p.Schema != h.Schema || p.RunID != h.RunID || p.State != h.State || p.Native != nil || h.Native != nil || p.Selected != nil || h.Selected != nil || p.Sequence != 0 || h.Sequence != 0 || p.Phase != "RetainedAcquisition" || h.Phase != p.Phase || p.Status != "PARTIAL" || h.Status != "INSPECTING" || p.Deadline != 0 || p.TaskID != "" || p.RunDeadline != 0 || h.RunDeadline != 0 || a.Slot != nil || a.Inspection != nil || a.Retained == 0 || a.Inspections > ^uint64(0)-a.Retained || b.Inspection == nil {
		return a, bad
	}
	// Establish absolute prior spending before relative funding can authorize
	// any variable prefix traversal. Historical receipts use this same rule.
	var en retainedEnumerationV1
	if retainedDecodeContextV1(ctx, pf["Enumeration"], &en, true) != nil || !retainedAbsolutePredecessorV1(p, a, en, c, p.State.Bytes) {
		return a, bad
	}
	claim := b.Inspection
	if claim.ParentHead != cat.NativeDigestV3(before) || claim.Prefix != a.Prefix || claim.Deadline <= 0 || claim.Deadline != h.Deadline || claim.Nonce != h.TaskID || !hashV2("sha256:"+claim.Nonce) || claim.Requested != (publication.StoredObject{}) && !claim.Requested.Valid() {
		return a, bad
	}
	q, v, ok := InventoryRetainedInspectionQuoteForPolicyV3(a.Retained+a.Inspections, a.HistoryBytes, a.HistoryObjects, c.LinuxPolicy)
	if !ok || p.Limit != c.BudgetBytes || h.Limit != p.Limit || p.Used > h.Limit || q > h.Limit-p.Used || h.Used != p.Used+q || h.Work != h.Used*32 || h.Packets != p.Packets+1 || q > ^uint64(0)-a.HistoryH {
		return a, bad
	}
	a.HistoryH += q
	_, _, linuxSpent, valid := InventoryLinuxTotalsV1(p.Linux)
	if !valid {
		return a, bad
	}
	for i, n := range v {
		if linuxSpent[i] > c.AcquisitionLimits.Vector[i] || a.Charged[i] > c.AcquisitionLimits.Vector[i]-linuxSpent[i] || n > c.AcquisitionLimits.Vector[i]-linuxSpent[i]-a.Charged[i] || n > ^uint64(0)-a.HistoryVector[i] {
			return a, bad
		}
		a.Charged[i] += n
		a.HistoryVector[i] += n
	}
	a.Inspection = claim
	if !reflect.DeepEqual(a, b) {
		return a, bad
	}
	for _, k := range []string{"Acquisition", "Status", "Deadline", "TaskID", "Used", "Work", "Packets"} {
		delete(pf, k)
		delete(hf, k)
	}
	if !retainedFieldsEqualContextV1(ctx, pf, hf) {
		return a, bad
	}
	return a, nil
}
func retainedInspectionTerminalFieldsV1(ctx context.Context, record InventoryRetainedRecordV1, ref publication.StoredObject) (map[string]json.RawMessage, error) {
	if record.Kind != "INSPECTION" || record.Inspection == nil || !ref.Valid() || ref.Bytes > InventoryInspectionReceiptBytesV1 {
		return nil, ErrPrivateDiscoveryOperationV2
	}
	_, f, e := inventoryParentDecodeContextV1(ctx, record.Inspection.ReservationClaim)
	if e != nil {
		return nil, e
	}
	a, e := retainedProgressContextV1(ctx, f)
	if e != nil || a.Inspection == nil || a.Prefix != record.Previous || a.Inspections != record.Index || a.Inspections == ^uint64(0) || uint64(ref.Bytes) > ^uint64(0)-a.HistoryBytes || a.HistoryObjects == ^uint64(0) {
		return nil, ErrPrivateDiscoveryOperationV2
	}
	a.Inspections++
	a.Inspection = nil
	a.HistoryBytes += uint64(ref.Bytes)
	a.HistoryObjects++
	a.Prefix = ref
	retainedSetContextV1(ctx, f, "Acquisition", a)
	retainedSetContextV1(ctx, f, "Status", "PARTIAL")
	retainedSetContextV1(ctx, f, "TaskID", "")
	retainedSetContextV1(ctx, f, "Deadline", int64(0))
	return f, ctx.Err()
}

type InventoryRetainedInspectionResultV1 struct{ state *retainedInspectionResultV1 }
type retainedInspectionResultV1 struct {
	root            *publication.Root
	before, claimed []byte
	deadline        time.Time
	data            InventoryRetainedInspectionDataV1
	taken, terminal atomic.Bool
}

func VerifyRetainedInspectionFromCommitV1(ctx context.Context, proof publication.BoundFileCommit) (InventoryRetainedInspectionResultV1, error) {
	bad := func() (InventoryRetainedInspectionResultV1, error) {
		return InventoryRetainedInspectionResultV1{}, ErrPrivateDiscoveryOperationV2
	}
	root, selector, before, after, e := proof.Take(ctx)
	if e != nil {
		return bad()
	}
	h, hf, e := inventoryParentDecodeContextV1(ctx, after)
	if e != nil || !h.State.Valid() || h.State.Bytes > 65536 || h.Limit > 1<<40 || selector != "inventory-run-"+h.RunID+".json" {
		return bad()
	}
	a, e := retainedProgressContextV1(ctx, hf)
	if e != nil || a.Inspection == nil {
		return bad()
	}
	end := time.Unix(0, a.Inspection.Deadline)
	if !time.Now().Before(end) || time.Until(end) > 15*time.Second {
		return bad()
	}
	ctx, cancel := retainedVerificationContextV1(ctx, end)
	defer cancel()
	raw, e := publication.ReadVerifiedBoundFileCheckedContext(ctx, root, "inventory-owned-config-"+h.State.ID+".json", int64(h.State.Bytes))
	var c retainedConfigV1
	if e != nil || len(raw) != h.State.Bytes || cat.NativeDigestV3(raw) != "sha256:"+h.State.ID || retainedDecodeContextV1(ctx, raw, &c, false) != nil || !inventoryRetainedConfigMatchesHeadV1(h.Schema, c) {
		return bad()
	}
	if _, e = retainedInspectionClaimFieldsV1(ctx, before, after, c); e != nil {
		return bad()
	}
	current, e := publication.ReadVerifiedBoundFileCheckedContext(ctx, root, selector, int64(len(after)))
	if e != nil || !bytes.Equal(current, after) {
		return bad()
	}
	members, e := retainedEnumerationMembersV1(ctx, root, h.RunID, before)
	if e != nil {
		return bad()
	}
	capture := &retainedInspectionCaptureV1{requested: a.Inspection.Requested}
	if verifyRetainedHistoryV1(ctx, root, before, c, members, capture) != nil || !capture.found {
		return bad()
	}
	current, e = publication.ReadVerifiedBoundFileCheckedContext(ctx, root, selector, int64(len(after)))
	if e != nil || !bytes.Equal(current, after) || ctx.Err() != nil {
		return bad()
	}
	capture.data.RunID = h.RunID
	capture.data.Prefix = a.Prefix
	capture.data.Qualification = "RETAINED_CHAIN_AND_ARTIFACT_BINDINGS_VERIFIED; historical bytes, not renewed originals or semantic admission"
	return InventoryRetainedInspectionResultV1{&retainedInspectionResultV1{root: root, before: bytes.Clone(before), claimed: bytes.Clone(after), deadline: end, data: capture.data}}, nil
}
func (r InventoryRetainedInspectionResultV1) Take(ctx context.Context, root *publication.Root, claimed []byte) (InventoryRetainedInspectionDataV1, InventoryRetainedInspectionReceiptV1, error) {
	if r.state == nil || !r.state.taken.CompareAndSwap(false, true) || ctx.Err() != nil || root != r.state.root || !time.Now().Before(r.state.deadline) || !bytes.Equal(claimed, r.state.claimed) {
		return InventoryRetainedInspectionDataV1{}, InventoryRetainedInspectionReceiptV1{}, ErrPrivateDiscoveryOperationV2
	}
	return r.state.data, InventoryRetainedInspectionReceiptV1{bytes.Clone(r.state.before), bytes.Clone(r.state.claimed)}, nil
}
func (r InventoryRetainedInspectionResultV1) ValidateTerminal(ctx context.Context, root *publication.Root, record InventoryRetainedRecordV1, ref publication.StoredObject, after []byte) error {
	if r.state == nil || !r.state.taken.Load() || !r.state.terminal.CompareAndSwap(false, true) || ctx.Err() != nil || root != r.state.root || !time.Now().Before(r.state.deadline) || record.Inspection == nil || !bytes.Equal(record.Inspection.ReservationBefore, r.state.before) || !bytes.Equal(record.Inspection.ReservationClaim, r.state.claimed) {
		return ErrPrivateDiscoveryOperationV2
	}
	want, e := retainedInspectionTerminalFieldsV1(ctx, record, ref)
	if e != nil {
		return e
	}
	_, got, e := inventoryParentDecodeContextV1(ctx, after)
	if e != nil || !retainedFieldsEqualContextV1(ctx, want, got) {
		return ErrPrivateDiscoveryOperationV2
	}
	return nil
}
