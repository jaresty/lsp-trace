//go:build darwin || linux

package inventorysuccessor

import (
	"context"
	"encoding/json"
	"lsp-trace/internal/managedprocess"
	cat "lsp-trace/internal/provisionalfeaturecatalog"
	"lsp-trace/internal/publication"
	"reflect"
)

// These projections are verification inputs only. They never mint a legacy
// permit, rewrite stored bytes, or skip the separately checked Linux transitions.
func linuxLegacyViewV1(raw []byte) (inventoryParentViewV1, map[string]json.RawMessage, error) {
	h, f, e := inventoryParentDecodeV1(raw)
	if e != nil || h.Schema != InventoryLinuxHeadVersionV1 {
		return h, f, ErrPrivateDiscoveryOperationV2
	}
	extra, packets, _, ok := InventoryLinuxTotalsV1(h.Linux)
	if !ok || extra > h.Used || packets > h.Packets || h.Work != 32*h.Used {
		return h, f, ErrPrivateDiscoveryOperationV2
	}
	h.Used -= extra
	h.Work = 32 * h.Used
	h.Packets -= packets
	h.Schema = InventoryRetainedHeadVersionV1
	if h.Linux != nil && h.Linux.Preparation.Stage != "NATIVE" {
		h.Status = "READY"
		if len(f["Acquisition"]) != 0 {
			h.Status = "PARTIAL"
		}
		h.Deadline = 0
		h.TaskID = ""
	}
	if h.Native != nil {
		n := *h.Native
		if n.Schema != InventoryLinuxClaimVersionV1 || !n.Valid() {
			return h, f, ErrPrivateDiscoveryOperationV2
		}
		n.Schema = "lsp-trace.inventory-native-claim.v3"
		n.Binding.OrdinaryLinuxPolicy = managedprocess.OrdinaryLinuxQuoteV1{}
		n.Profile = NewInventoryNativeProfileV1()
		n.Allocated = n.Profile.Allocation
		h.Native = &n
		retainedSetV1(f, "Native", n)
	}
	h.Linux = nil
	delete(f, "Linux")
	for k, v := range map[string]any{"Schema": h.Schema, "Used": h.Used, "Work": h.Work, "Packets": h.Packets, "Status": h.Status, "Deadline": h.Deadline, "TaskID": h.TaskID} {
		retainedSetV1(f, k, v)
	}
	return h, f, nil
}
func linuxVerificationEnvelopeV1(fields map[string]json.RawMessage) ([]byte, error) {
	content, e := json.Marshal(fields)
	if e != nil {
		return nil, e
	}
	return json.Marshal(inventoryParentEnvelopeV1{Digest: cat.NativeDigestV3(content), Content: content})
}
func linuxLegacyConfigV1(c retainedConfigV1) retainedConfigV1 {
	c.Schema = InventoryRetainedConfigVersionV1
	// V3's separately verified immutable policy remains an input to the
	// accounting algebra only. This projection is never stored or issued.
	if c.LinuxPolicy == nil || c.LinuxPolicy.OriginalRetention != InventoryOriginalRetentionPolicyV3 {
		c.LinuxPolicy = nil
	}
	return c
}
func linuxAggregateFitsV1(h inventoryParentViewV1, a retainedProgressV1, c retainedConfigV1) bool {
	if !inventoryRetainedConfigMatchesHeadV1(h.Schema, c) || !originalRetentionStateMatchesV3(h.Linux, c.LinuxPolicy) || c.AcquisitionLimits == nil || h.acquisitionUsed() > h.Limit || h.Limit != c.BudgetBytes {
		return false
	}
	_, _, extra, ok := InventoryLinuxTotalsV1(h.Linux)
	if !ok {
		return false
	}
	for i, n := range extra {
		if n > c.AcquisitionLimits.Vector[i] || a.Charged[i] > c.AcquisitionLimits.Vector[i]-n {
			return false
		}
	}
	return true
}
func linuxAbsoluteV1(raw []byte, c retainedConfigV1) bool {
	h, f, e := inventoryParentDecodeV1(raw)
	if e != nil {
		return false
	}
	a, e := retainedProgressFromV1(f)
	if e != nil || !linuxAggregateFitsV1(h, a, c) {
		return false
	}
	if h.Native != nil || h.Deadline != 0 || h.TaskID != "" || h.Sequence != 0 || h.Selected != nil || h.RunDeadline != 0 {
		return false
	}
	if h.Linux == nil {
		if a.Batches != 0 {
			return false
		}
	} else if h.Linux.Preparations != a.Batches || h.Linux.Preparation.Stage != "NATIVE" {
		return false
	}
	p, _, e := linuxLegacyViewV1(raw)
	if e != nil {
		return false
	}
	var en retainedEnumerationV1
	return cat.DecodeNativeV3(f["Enumeration"], &en) == nil && retainedAbsolutePredecessorV1(p, a, en, linuxLegacyConfigV1(c), h.State.Bytes)
}

// Pure preparation transition verification is shared by live proof consumption
// and historical replay. Historical deadlines are bindings, never renewed leases.
func linuxPreparationClaimV1(before, claimed []byte, c retainedConfigV1) bool {
	p, pf, e := inventoryParentDecodeV1(before)
	if e != nil || !linuxAbsoluteV1(before, c) {
		return false
	}
	h, hf, e := inventoryParentDecodeV1(claimed)
	if e != nil || h.Schema != p.Schema || h.Linux == nil || h.Linux.Preparation == nil || h.Native != nil {
		return false
	}
	a, e := retainedProgressFromV1(pf)
	if e != nil || a.Done || a.Batches >= c.AcquisitionLimits.MaxOperations {
		return false
	}
	r := h.Linux.Preparation
	if !linuxPreparationShapeV1(*r, c, h.State.ID) || r.ParentHead != cat.NativeDigestV3(before) || r.Stage != "CLAIMED" || r.Source != (publication.StoredObject{}) || r.MemberDigest != "" || r.RuntimeFingerprint != "" || r.Quote != (managedprocess.OrdinaryLinuxQuoteV1{}) || h.Status != "CLAIMED" || h.TaskID != r.Nonce || h.Deadline != r.Deadline || r.H > p.acquisitionRemaining() || h.Used != p.Used+r.H || h.Work != 32*h.Used || h.Packets != p.Packets+1 {
		return false
	}
	want := InventoryLinuxStateV1{}
	if p.Linux != nil {
		want = *p.Linux
	}
	if want.PreparationH > ^uint64(0)-r.H {
		return false
	}
	if c.LinuxPolicy.OriginalRetention == InventoryOriginalRetentionPolicyV3 {
		want.OriginalRetention = InventoryOriginalRetentionPolicyV3
	}
	want.Preparations++
	want.PreparationH += r.H
	want.Preparation = r
	return reflect.DeepEqual(want, *h.Linux) && linuxAggregateFitsV1(h, a, c) && retainedFieldsEqualV1(linuxStableFieldsV1(pf, false), linuxStableFieldsV1(hf, false))
}
func linuxPreparedV1(claimed, prepared []byte, c retainedConfigV1) bool {
	p, pf, e := inventoryParentDecodeV1(claimed)
	if e != nil || p.Linux == nil {
		return false
	}
	h, hf, e := inventoryParentDecodeV1(prepared)
	if e != nil || h.Linux == nil || h.Linux.Preparation == nil {
		return false
	}
	r := h.Linux.Preparation
	q, ok := managedprocess.QuoteOrdinaryLinuxV1(r.Quote.Request)
	if !ok || q != r.Quote || q.Request.Version != c.LinuxPolicy.Version || q.Request.Backend != c.LinuxPolicy.Backend || q.Request.Target != c.LinuxPolicy.Target || q.Request.ExportAttempts != c.LinuxPolicy.ExportAttempts || r.Stage != "PREPARED" || r.Source.ID != cat.NativeDigestV3(claimed)[7:] || r.Source.Bytes != len(claimed) || !hashV2(r.MemberDigest) || !hashV2(r.RuntimeFingerprint) || h.Packets != p.Packets+1 {
		return false
	}
	want := *p.Linux
	receipt := *r
	receipt.Stage = "CLAIMED"
	receipt.Source = publication.StoredObject{}
	receipt.MemberDigest = ""
	receipt.RuntimeFingerprint = ""
	receipt.Quote = managedprocess.OrdinaryLinuxQuoteV1{}
	if !reflect.DeepEqual(receipt, *p.Linux.Preparation) {
		return false
	}
	want.Preparation = r
	delete(pf, "Linux")
	delete(hf, "Linux")
	delete(pf, "Packets")
	delete(hf, "Packets")
	return reflect.DeepEqual(want, *h.Linux) && retainedFieldsEqualV1(pf, hf)
}
func linuxHistoricalOperationV1(ctx context.Context, before, claimed, prepared, native []byte, c retainedConfigV1, member retainedEnumeratedMemberV1, index uint64) error {
	bad := ErrPrivateDiscoveryOperationV2
	if !linuxPreparationClaimV1(before, claimed, c) || !linuxPreparedV1(claimed, prepared, c) {
		return bad
	}
	p, _, e := inventoryParentDecodeV1(prepared)
	if e != nil {
		return bad
	}
	h, hf, e := inventoryParentDecodeV1(native)
	if e != nil || h.Linux == nil || h.Linux.Preparation == nil || h.Native == nil || !h.Native.Valid() {
		return bad
	}
	r := p.Linux.Preparation
	q := r.Quote
	v, ok := InventoryLinuxBackendVectorV1(q)
	if !ok || h.Native.Binding.OrdinaryLinuxPolicy != q || h.Native.Profile.Linux != q || h.Native.Binding.MemberDigest != r.MemberDigest || h.Native.Binding.RuntimeFingerprint != r.RuntimeFingerprint || h.Native.ParentHead != cat.NativeDigestV3(prepared) || h.Native.Binding.Deadline.UnixNano() != r.Deadline || h.Deadline != r.Deadline || h.TaskID != r.Nonce {
		return bad
	}
	want := *p.Linux
	nr := *r
	nr.Stage = "NATIVE"
	want.Preparation = &nr
	if q.H > ^uint64(0)-want.NativeH {
		return bad
	}
	want.NativeH += q.H
	for i, n := range v {
		if n > ^uint64(0)-want.NativeVector[i] {
			return bad
		}
		want.NativeVector[i] += n
	}
	a, e := retainedProgressFromV1(hf)
	if e != nil || !reflect.DeepEqual(want, *h.Linux) || !linuxAggregateFitsV1(h, a, c) || a.Slot == nil || a.Slot.ParentHead != cat.NativeDigestV3(prepared) {
		return bad
	}
	// All removed Linux fields have now been checked. Reuse the legacy algebra
	// for the unchanged batch/history/cursor transition, with shadow hashes only.
	_, bf, e := linuxLegacyViewV1(before)
	if e != nil {
		return bad
	}
	_, nf, e := linuxLegacyViewV1(native)
	if e != nil {
		return bad
	}
	braw, e := linuxVerificationEnvelopeV1(bf)
	if e != nil {
		return bad
	}
	n := *h.Native
	n.Schema = "lsp-trace.inventory-native-claim.v3"
	n.Binding.OrdinaryLinuxPolicy = managedprocess.OrdinaryLinuxQuoteV1{}
	n.Profile = NewInventoryNativeProfileV1()
	n.Allocated = n.Profile.Allocation
	n.ParentHead = cat.NativeDigestV3(braw)
	a.Slot.ParentHead = n.ParentHead
	retainedSetV1(nf, "Native", n)
	retainedSetV1(nf, "Acquisition", a)
	nraw, e := linuxVerificationEnvelopeV1(nf)
	if e != nil {
		return bad
	}
	return retainedHistoricalClaimV1(ctx, braw, nraw, linuxLegacyConfigV1(c), member, index)
}
