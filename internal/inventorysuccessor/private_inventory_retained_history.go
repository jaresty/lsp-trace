//go:build darwin || linux

package inventorysuccessor

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"lsp-trace/internal/lsp"
	cat "lsp-trace/internal/provisionalfeaturecatalog"
	"lsp-trace/internal/publication"
	"lsp-trace/sessionruntime"
	"reflect"
	"time"
)

type InventoryRetainedRecordV1 struct {
	Schema, RunID string
	Kind          string                                `json:",omitempty"`
	Inspection    *InventoryRetainedInspectionReceiptV1 `json:",omitempty"`
	Index         uint64
	Previous      publication.StoredObject
	Evidence      InventoryRetainedBatchEvidenceV1
}

// Totals count physical object reads, including repeated references. No dedup
// discount, provider grant, or caller-selected cheaper quote is available.
func InventoryRetainedRecordFootprintV1(recordBytes int, e InventoryRetainedBatchEvidenceV1) (uint64, uint64, bool) {
	total, objects := uint64(recordBytes), uint64(1)
	if recordBytes <= 0 || recordBytes > 8<<20 || len(e.Families) == 0 || len(e.Families) > 4098 {
		return 0, 0, false
	}
	for _, f := range e.Families {
		for _, r := range []publication.StoredObject{f.Original, f.Proof, f.Composite} {
			if r == (publication.StoredObject{}) {
				continue
			}
			if !r.Valid() || r.Bytes > 16<<20 || uint64(r.Bytes) > ^uint64(0)-total {
				return 0, 0, false
			}
			total += uint64(r.Bytes)
			objects++
		}
	}
	return total, objects, true
}

type retainedHistoryMeterV1 struct {
	bytes, objects, parser uint64
	now                    func() time.Time
	readObject             func(context.Context, *publication.Root, string, publication.StoredObject) ([]byte, error)
	capture                map[string][]byte
}

func retainedVerificationContextV1(ctx context.Context, deadline time.Time) (context.Context, context.CancelFunc) {
	return context.WithDeadline(ctx, deadline)
}
func (m *retainedHistoryMeterV1) checkpoint(ctx context.Context) error {
	if ctx == nil || ctx.Err() != nil {
		return ErrPrivateDiscoveryOperationV2
	}
	now := time.Now()
	if m.now != nil {
		now = m.now()
	}
	if end, ok := ctx.Deadline(); ok && !now.Before(end) {
		return context.DeadlineExceeded
	}
	return nil
}
func (m *retainedHistoryMeterV1) parseEffect(ctx context.Context, n uint64, effect func() error) error {
	if e := m.checkpoint(ctx); e != nil {
		return e
	}
	if n > m.parser {
		return ErrPrivateDiscoveryOperationV2
	}
	m.parser -= n
	if e := effect(); e != nil {
		return e
	}
	return m.checkpoint(ctx)
}
func retainedReadContextV1(ctx context.Context, root *publication.Root, prefix string, r publication.StoredObject, max int) ([]byte, error) {
	if ctx == nil || ctx.Err() != nil || !r.Valid() || r.Bytes > max {
		return nil, ErrPrivateDiscoveryOperationV2
	}
	raw, e := publication.ReadVerifiedBoundFileCheckedContext(ctx, root, prefix+r.ID+".json", int64(r.Bytes))
	if e != nil || ctx.Err() != nil || len(raw) != r.Bytes {
		return nil, ErrPrivateDiscoveryOperationV2
	}
	if cat.NativeDigestV3(raw) != "sha256:"+r.ID || ctx.Err() != nil {
		return nil, ErrPrivateDiscoveryOperationV2
	}
	return raw, nil
}

func (m *retainedHistoryMeterV1) read(ctx context.Context, root *publication.Root, prefix string, r publication.StoredObject, max uint64) ([]byte, error) {
	if m.checkpoint(ctx) != nil || !r.Valid() || uint64(r.Bytes) > max || uint64(r.Bytes) > m.bytes || m.objects == 0 || uint64(r.Bytes) > m.parser/8 {
		return nil, ErrPrivateDiscoveryOperationV2
	}
	// Debit BEFORE open/read/hash, including a failed read. No refund/retry.
	m.bytes -= uint64(r.Bytes)
	m.objects--
	m.parser -= 8 * uint64(r.Bytes) // Covers original decode/copy branches, even on failure.
	if m.readObject != nil {
		return m.readObject(ctx, root, prefix, r)
	}
	raw, e := publication.ReadVerifiedBoundFileCheckedContext(ctx, root, prefix+r.ID+".json", int64(r.Bytes))
	if e != nil || m.checkpoint(ctx) != nil || len(raw) != r.Bytes {
		return nil, ErrPrivateDiscoveryOperationV2
	}
	if cat.NativeDigestV3(raw) != "sha256:"+r.ID || m.checkpoint(ctx) != nil {
		return nil, ErrPrivateDiscoveryOperationV2
	}
	if m.capture != nil {
		m.capture[r.ID] = bytes.Clone(raw)
	}
	return raw, nil
}
func retainedFieldsEqualV1(a, b map[string]json.RawMessage) bool {
	return retainedFieldsEqualContextV1(context.Background(), a, b)
}
func retainedFieldsEqualContextV1(ctx context.Context, a, b map[string]json.RawMessage) bool {
	if len(a) != len(b) {
		return false
	}
	for k, x := range a {
		var u, v any
		dx := json.NewDecoder(bytes.NewReader(x))
		dy := json.NewDecoder(bytes.NewReader(b[k]))
		dx.UseNumber()
		dy.UseNumber()
		if ctx.Err() != nil || dx.Decode(&u) != nil || ctx.Err() != nil || dy.Decode(&v) != nil || ctx.Err() != nil || !reflect.DeepEqual(u, v) {
			return false
		}
	}
	return true
}
func retainedSetV1(m map[string]json.RawMessage, k string, v any) { m[k], _ = json.Marshal(v) }
func retainedSetContextV1(ctx context.Context, m map[string]json.RawMessage, k string, v any) {
	if ctx.Err() == nil {
		retainedSetV1(m, k, v)
	}
}
func retainedProgressFromV1(f map[string]json.RawMessage) (retainedProgressV1, error) {
	return retainedProgressContextV1(context.Background(), f)
}
func retainedProgressContextV1(ctx context.Context, f map[string]json.RawMessage) (retainedProgressV1, error) {
	var a retainedProgressV1
	if raw, ok := f["Acquisition"]; ok {
		if retainedDecodeContextV1(ctx, raw, &a, true) != nil {
			return a, ErrPrivateDiscoveryOperationV2
		}
	}
	return a, nil
}

// Pure historical reservation reconstruction. Expired original deadlines are
// compared as historical bindings, never renewed. No provider or file IO here.
func retainedHistoricalClaimV1(ctx context.Context, before, claimed []byte, c retainedConfigV1, member retainedEnumeratedMemberV1, index uint64) error {
	bad := ErrPrivateDiscoveryOperationV2
	p, pf, e := inventoryParentDecodeContextV1(ctx, before)
	if e != nil {
		return bad
	}
	h, hf, e := inventoryParentDecodeContextV1(ctx, claimed)
	if e != nil {
		return bad
	}
	a, e := retainedProgressContextV1(ctx, pf)
	if e != nil {
		return bad
	}
	b, e := retainedProgressContextV1(ctx, hf)
	if e != nil {
		return bad
	}
	seq := 0
	if m := p.MixedAdmission; m != nil {
		if index != 1 || !m.predecessor(ctx, p, pf) || c.AcquisitionLimits == nil || !c.AcquisitionLimits.SelectMixedPair || len(c.AcquisitionLimits.OrdinaryInput) == 0 {
			return bad
		}
		seq = 1
	}
	if c.AcquisitionLimits == nil || h.Schema != InventoryRetainedHeadVersionV1 || p.Schema != h.Schema || p.RunID != h.RunID || p.State != h.State || p.Native != nil || p.Selected != nil || h.Selected != nil || p.Sequence != seq || h.Sequence != seq || p.Deadline != 0 || p.TaskID != "" || p.RunDeadline != 0 || h.RunDeadline != 0 || a.Slot != nil || a.Inspection != nil || a.Inspections > ^uint64(0)-a.Retained || a.Done || a.Operations != 0 || a.Retained != index || a.Batches != index || index >= c.AcquisitionLimits.MaxOperations || h.Native == nil || !h.Native.Valid() || h.Native.Outcome != "CLAIMED" || h.Native.Schema != "lsp-trace.inventory-native-claim.v3" || h.Native.RunID != h.RunID || h.Native.ParentHead != cat.NativeDigestV3(before) || h.Native.Ordinal != int(index) || h.Native.ChildNamespace != InventoryNamespaceV1("native", h.RunID, int(index)) || h.Status != "CLAIMED" || h.Phase != "RetainedAcquisition" || h.Deadline != h.Native.Binding.Deadline.UnixNano() || h.Deadline <= 0 || !hashV2("sha256:"+h.TaskID) || !reflect.DeepEqual(h.Native.Members, []sessionruntime.PrivateDiscoveryMember{member.Value}) {
		return bad
	}
	var en retainedEnumerationV1
	if retainedDecodeContextV1(ctx, pf["Enumeration"], &en, true) != nil || en.Config != p.State || h.Native.Binding.DenominatorDigest != "sha256:"+en.Last || h.Native.Policy != en.Policy+"/"+h.State.ID || h.Native.Binding.Workspace != c.Scope || h.Native.Binding.PlanIdentity != hashLabelV2("inventory-retained-plan.v1/"+h.RunID+"/"+en.Last) {
		return bad
	}
	if index == 0 {
		if _, ok := pf["Acquisition"]; ok {
			return bad
		}
		if p.Phase != "ReadyForAcquisition" || p.Status != "READY" {
			return bad
		}
		a.Denominator = "sha256:" + en.Last
		a.Next.Family = "SYMBOLS"
	} else if p.Phase != "RetainedAcquisition" || p.Status != "PARTIAL" {
		return bad
	}
	q, v, ok := InventoryRetainedBatchQuoteForPolicyV3(c.AcquisitionLimits.MaxQueriesPerOperation, c.LinuxPolicy)
	hq, hv, valid := InventoryRetainedHistoryQuoteForPolicyV3(a.Retained+a.Inspections, a.HistoryBytes, a.HistoryObjects, c.LinuxPolicy)
	if !ok || !valid || hq > ^uint64(0)-q || hq > ^uint64(0)-a.HistoryH {
		return bad
	}
	q += hq
	if p.acquisitionUsed() > c.BudgetBytes || q > p.acquisitionRemaining() || h.Used != p.Used+q || h.Work != h.Used*32 || h.Packets != p.Packets+1 || h.Limit != c.BudgetBytes {
		return bad
	}
	a.HistoryH += hq
	for i, n := range hv {
		if n > ^uint64(0)-v[i] || n > ^uint64(0)-a.HistoryVector[i] {
			return bad
		}
		v[i] += n
		a.HistoryVector[i] += n
		ceiling := c.AcquisitionLimits.Vector[i]
		if m := p.MixedAdmission; m != nil {
			if m.Claim.Allocation[i] > ceiling {
				return bad
			}
			ceiling -= m.Claim.Allocation[i]
		}
		if a.Charged[i] > ceiling || v[i] > ceiling-a.Charged[i] {
			return bad
		}
		a.Charged[i] += v[i]
	}
	a.Next = retainedCursorV1{Segment: member.Segment, Member: member.Member, Family: "SYMBOLS", Ordinal: a.Next.Ordinal}
	a.Slot = &retainedSlotV1{Cursor: a.Next, ParentHead: cat.NativeDigestV3(before), Denominator: a.Denominator, URI: member.Value.URI, Disposition: "CLAIMED"}
	a.Batches++
	a.BatchQueries = c.AcquisitionLimits.MaxQueriesPerOperation
	if !reflect.DeepEqual(a, b) {
		return bad
	}
	for _, k := range []string{"Native", "Acquisition", "Phase", "Status", "TaskID", "Deadline", "Used", "Work", "Packets"} {
		delete(pf, k)
		delete(hf, k)
	}
	if !retainedFieldsEqualContextV1(ctx, pf, hf) {
		return bad
	}
	return nil
}

func retainedTerminalFieldsV1(record InventoryRetainedRecordV1, ref publication.StoredObject, totalMembers int) (map[string]json.RawMessage, error) {
	return retainedTerminalFieldsContextV1(context.Background(), record, ref, totalMembers)
}
func retainedTerminalFieldsContextV1(ctx context.Context, record InventoryRetainedRecordV1, ref publication.StoredObject, totalMembers int) (map[string]json.RawMessage, error) {
	_, f, e := inventoryParentDecodeContextV1(ctx, record.Evidence.ReservationClaim)
	if e != nil {
		return nil, e
	}
	a, e := retainedProgressContextV1(ctx, f)
	if e != nil || a.Slot == nil || a.Retained != record.Index || a.Prefix != record.Previous || a.Batches != record.Index+1 {
		return nil, ErrPrivateDiscoveryOperationV2
	}
	n, o, ok := InventoryRetainedRecordFootprintV1(ref.Bytes, record.Evidence)
	if !ok || n > ^uint64(0)-a.HistoryBytes || o > ^uint64(0)-a.HistoryObjects || uint64(len(record.Evidence.Families)) > ^uint64(0)-a.Next.Ordinal {
		return nil, ErrPrivateDiscoveryOperationV2
	}
	a.HistoryBytes += n
	a.HistoryObjects += o
	a.Prefix = ref
	a.Retained++
	a.Unknown = a.Unknown || record.Evidence.Unknown
	a.Slot = nil
	a.Next.Member++
	a.Next.Symbol = 0
	a.Next.Family = "SYMBOLS"
	a.Next.Ordinal += uint64(len(record.Evidence.Families))
	a.Done = a.Retained == uint64(totalMembers)
	retainedSetContextV1(ctx, f, "Acquisition", a)
	delete(f, "Native")
	retainedSetContextV1(ctx, f, "Status", "PARTIAL")
	retainedSetContextV1(ctx, f, "TaskID", "")
	retainedSetContextV1(ctx, f, "Deadline", int64(0))
	return f, ctx.Err()
}

// Called only after the live reservation CAS has irreversibly charged history.
// Walk backwards with exact count/index/byte termination. Each predecessor is
// checked against the derived terminal head, not merely its StoredObject shape.
func verifyRetainedHistoryV1(ctx context.Context, root *publication.Root, current []byte, c retainedConfigV1, members []retainedEnumeratedMemberV1, captures ...*retainedInspectionCaptureV1) error {
	if originalPolicyV3(c.LinuxPolicy) == InventoryOriginalRetentionPolicyV2 {
		return ErrInventoryUnsupportedRetentionPolicy
	}
	bad := ErrPrivateDiscoveryOperationV2
	h, fields, e := inventoryParentDecodeContextV1(ctx, current)
	if e != nil {
		return bad
	}
	a, e := retainedProgressContextV1(ctx, fields)
	if e != nil || a.Retained > uint64(len(members)) || a.Retained != a.Batches || a.Slot != nil || a.Inspection != nil || a.Inspections > ^uint64(0)-a.Retained || a.Operations != 0 {
		return bad
	}
	if a.Retained == 0 {
		if _, present := fields["Acquisition"]; present {
			return bad
		}
		return nil
	}
	_, quoted, ok := InventoryRetainedHistoryQuoteForPolicyV3(a.Retained+a.Inspections, a.HistoryBytes, a.HistoryObjects, c.LinuxPolicy)
	if !ok {
		return bad
	}
	meter := retainedHistoryMeterV1{bytes: a.HistoryBytes, objects: a.HistoryObjects, parser: quoted[4]}
	if len(captures) == 1 && captures[0] != nil {
		meter.now = captures[0].now
	}
	if meter.parseEffect(ctx, 32*16384, func() error { return nil }) != nil {
		return bad
	}
	policy := ""
	if c.LinuxPolicy != nil {
		policy = c.LinuxPolicy.OriginalRetention
	}
	expectedBatch := retainedBatchSchemaForPolicyV2(policy)
	if expectedBatch == "" {
		return bad
	}
	ref := a.Prefix
	seen := map[string]bool{}
	walkHead := current
	count, inspections := a.Retained, a.Inspections
	for remaining := count + inspections; remaining > 0; remaining-- {
		if count == 1 && inspections == 0 && fields["MixedAdmission"] != nil {
			prior, delta, err := inventoryParentDecodeContextV1(ctx, walkHead)
			if err != nil || prior.MixedAdmission == nil || !c.AcquisitionLimits.SelectMixedPair || len(members) != 2 || members[0].Value.LanguageID == members[1].Value.LanguageID || !prior.MixedAdmission.predecessor(ctx, prior, delta) {
				return bad
			}
			_, fields, err = inventoryParentDecodeContextV1(ctx, prior.MixedAdmission.Before)
			if err != nil {
				return bad
			}
		}
		if meter.checkpoint(ctx) != nil || seen[ref.ID] {
			return bad
		}
		seen[ref.ID] = true
		raw, e := meter.read(ctx, root, "inventory-retained-batch-", ref, 8<<20)
		if e != nil {
			return e
		}
		var record InventoryRetainedRecordV1
		if meter.parseEffect(ctx, 100*16384+4*uint64(len(raw)), func() error { return retainedDecodeContextV1(ctx, raw, &record, true) }) != nil || ((record.Kind == "INSPECTION" && record.Schema != "lsp-trace.inventory-retained-prefix.v1") || (record.Kind != "INSPECTION" && record.Schema != InventoryRetainedPrefixSchemaV2(expectedBatch))) || record.RunID != h.RunID || (remaining == 1) != (record.Previous == (publication.StoredObject{})) {
			return bad
		}
		if record.Kind == "INSPECTION" {
			if record.Inspection == nil || inspections == 0 || record.Index != inspections-1 || !reflect.DeepEqual(record.Evidence, InventoryRetainedBatchEvidenceV1{}) {
				return bad
			}
			prior, pf, e := inventoryParentDecodeContextV1(ctx, record.Inspection.ReservationBefore)
			if e != nil || prior.State != h.State || prior.RunID != h.RunID {
				return bad
			}
			if _, e = retainedInspectionClaimFieldsV1(ctx, record.Inspection.ReservationBefore, record.Inspection.ReservationClaim, c); e != nil {
				return bad
			}
			derived, e := retainedInspectionTerminalFieldsV1(ctx, record, ref)
			if e != nil || !retainedFieldsEqualContextV1(ctx, fields, derived) {
				return bad
			}
			inspections--
			fields = pf
			ref = record.Previous
			continue
		}
		if record.Kind != "" || record.Inspection != nil || count == 0 || record.Index != count-1 {
			return bad
		}
		ev := record.Evidence
		prior, pf, e := inventoryParentDecodeContextV1(ctx, ev.ReservationBefore)
		if e != nil || prior.State != h.State || prior.RunID != h.RunID {
			return bad
		}
		if prior.Schema == InventoryLinuxHeadVersionV1 {
			if ev.LinuxPreparation == nil || linuxHistoricalOperationV1(ctx, ev.LinuxPreparation.Before, ev.LinuxPreparation.Claimed, ev.ReservationBefore, ev.ReservationClaim, c, members[count-1], count-1) != nil {
				return bad
			}
			// Walk to the actual prior terminal, not the already-spent preparation.
			prior, pf, e = inventoryParentDecodeContextV1(ctx, ev.LinuxPreparation.Before)
			if e != nil || prior.State != h.State || prior.RunID != h.RunID {
				return bad
			}
		} else if ev.LinuxPreparation != nil || retainedHistoricalClaimV1(ctx, ev.ReservationBefore, ev.ReservationClaim, c, members[count-1], count-1) != nil {
			return bad
		}
		claim, cf, e := inventoryParentDecodeContextV1(ctx, ev.ReservationClaim)
		if e != nil {
			return bad
		}
		ca, e := retainedProgressContextV1(ctx, cf)
		if e != nil {
			return bad
		}
		if ev.Schema != expectedBatch || ev.RunID != h.RunID || ev.ParentHead != cat.NativeDigestV3(ev.ReservationClaim) || ev.Denominator != a.Denominator || ev.Denominator != ca.Denominator || ev.BatchOrdinal != int(count-1) || len(ev.Families) == 0 || ca.Slot == nil || ev.Families[0].URI != ca.Slot.URI {
			return bad
		}
		if len(captures) == 1 {
			candidate := captures[0]
			if candidate.found && candidate.data.Previous == (publication.StoredObject{}) {
				candidate.data.Previous = ref
			}
			if !candidate.found && (candidate.requested == (publication.StoredObject{}) || candidate.requested == ref) {
				candidate.found = true
				candidate.data.Record = ref
				candidate.data.Evidence = ev
				candidate.data.Artifacts = map[string][]byte{}
				meter.capture = candidate.data.Artifacts
			}
		}
		if validateRetainedFamiliesV1(ctx, root, ev, ca.Next, claim.Native.Binding.Deadline, c.Scope, ca.BatchQueries, &meter, h.State.ID) != nil {
			return bad
		}
		derived, e := retainedTerminalFieldsContextV1(ctx, record, ref, len(members))
		if e != nil || !retainedFieldsEqualContextV1(ctx, fields, derived) {
			return bad
		}
		count--
		meter.capture = nil
		fields = pf
		walkHead = ev.ReservationBefore
		ref = record.Previous
	}
	if ref != (publication.StoredObject{}) || meter.bytes != 0 || meter.objects != 0 {
		return bad
	}
	if _, present := fields["Acquisition"]; present {
		return bad
	}
	// Genesis retains the frozen run/config/enumeration; no skipped prior prefix.
	if string(fields["Phase"]) != "\"ReadyForAcquisition\"" || string(fields["Status"]) != "\"READY\"" {
		return bad
	}
	return nil
}

func validateRetainedFamiliesV1(ctx context.Context, root *publication.Root, ev InventoryRetainedBatchEvidenceV1, cursor retainedCursorV1, deadline time.Time, workspace string, queries uint64, meter *retainedHistoryMeterV1, configID ...string) error {
	if ev.Schema == retainedBatchSchemaOriginalsV2 {
		return ErrInventoryUnsupportedRetentionPolicy
	}
	bad := ErrPrivateDiscoveryOperationV2
	if len(ev.Families) == 0 || len(ev.Families) > 4098 || uint64(len(ev.Families)) > ^uint64(0)-cursor.Ordinal {
		return bad
	}
	first := ev.Families[0]
	if first.Family != "SYMBOLS" || first.Symbol != 0 || first.Position != (lsp.Position{}) {
		return bad
	}
	observedQueries := uint64(0)
	unknown := false
	ids := map[string]bool{}
	seenQueries := map[string]bool{}
	sessionID, sourceDigest := "", ""
	var generation uint64
	var documentVersion int
	var originalDeadline time.Time
	var symbols []lsp.DocumentSymbol
	for i, f := range ev.Families {
		if meter.checkpoint(ctx) != nil {
			return bad
		}
		if f.URI == "" || f.URI != first.URI || f.Ordinal != cursor.Ordinal+uint64(i) || (f.RetentionDisposition != "" && (retainedOriginalSchemaForBatchV3(ev.Schema) == "" || f.RetentionDisposition != OriginalRetainedUnconvertedV2 || !f.ConversionUnavailable || (f.Family != "INCOMING" && f.Family != "OUTGOING"))) {
			return bad
		}
		sentinel := i == len(ev.Families)-1 && i > 0 && f.Family == "SYMBOLS" && f.Disposition == "UNATTEMPTED" && f.Symbol == 1024
		if i > 0 && !sentinel {
			names := [4]string{"D", "R", "INCOMING", "OUTGOING"}
			if f.Family != names[(i-1)%4] || f.Symbol != (i-1)/4 {
				return bad
			}
			if (i-1)%4 != 0 && f.Position != ev.Families[i-(i-1)%4].Position {
				return bad
			}
		}
		observed := f.Disposition == "OBSERVED" || f.Disposition == "OBSERVED_EMPTY"
		if f.OriginalEncoding != "" && (retainedOriginalSchemaForBatchV3(ev.Schema) == "" || f.OriginalEncoding != retainedOriginalSchemaForBatchV3(ev.Schema) || !observed || (f.Family != "INCOMING" && f.Family != "OUTGOING")) {
			return bad
		}
		if retainedOriginalSchemaForBatchV3(ev.Schema) != "" && observed && (f.Family == "INCOMING" || f.Family == "OUTGOING") && (f.OriginalEncoding != retainedOriginalSchemaForBatchV3(ev.Schema) || (f.ConversionUnavailable && f.RetentionDisposition != OriginalRetainedUnconvertedV2) || (ev.Schema == retainedBatchSchemaOriginalsV3 && !f.ConversionUnavailable)) {
			return bad
		}
		if !observed {
			switch f.Disposition {
			case "UNSUPPORTED", "UNAVAILABLE", "UNATTEMPTED", "UNCERTAIN_SPENT":
			default:
				return bad
			}
			if f.Original != (publication.StoredObject{}) || f.Proof != (publication.StoredObject{}) || f.Composite != (publication.StoredObject{}) || f.RequestID != 0 || f.Generation != 0 || f.ConversionUnavailable {
				return bad
			}
			unknown = true
			continue
		}
		if f.Family == "INCOMING" {
			observedQueries += 3
		} else if f.Family != "OUTGOING" {
			observedQueries++
		}
		if observedQueries > queries {
			return bad
		}
		if sentinel || f.RequestID == 0 || f.Generation == 0 || !f.Original.Valid() {
			return bad
		}
		qkey := fmt.Sprintf("%s/%d/%d", f.Family, f.Position.Line, f.Position.Character)
		if seenQueries[qkey] {
			return bad
		}
		seenQueries[qkey] = true
		maxOriginal := uint64(16 << 20)
		if f.OriginalEncoding == retainedOriginalEnvelopeSchemaV3 {
			maxOriginal = retainedOriginalMaxBytesV3
		}
		raw, e := meter.read(ctx, root, "inventory-retained-original-", f.Original, maxOriginal)
		if e != nil {
			return e
		}
		var sid, digest string
		var originalEnd time.Time
		var result []byte
		if f.Family == "INCOMING" || f.Family == "OUTGOING" {
			var v sessionruntime.PrivateDirectionalEvidenceViewV2
			if f.OriginalEncoding == retainedOriginalEnvelopeSchemaV3 {
				if len(configID) != 1 {
					return bad
				}
				binding := retainedOriginalBindingV2{Policy: InventoryOriginalRetentionPolicyV3, RunID: ev.RunID, ParentHead: ev.ParentHead, ConfigID: configID[0], BatchOrdinal: ev.BatchOrdinal}
				_, charge, ok := retainedOriginalSupplementV3(uint64(len(raw)), 1)
				if !ok || meter.parseEffect(ctx, charge[4], func() error {
					var err error
					v, err = decodeRetainedOriginalV3(ctx, raw, binding)
					return err
				}) != nil {
					return bad
				}
			} else if f.OriginalEncoding != "" {
				var envelope retainedOriginalEnvelopeV2
				if len(configID) != 1 || len(raw) > retainedOriginalMaxBytesV2 || retainedDecodeContextV1(ctx, raw, &envelope, true) != nil || envelope.Schema != retainedOriginalEnvelopeSchemaV2 || envelope.Authority != 0 || envelope.Accepted || envelope.Completeness != "UNKNOWN" || envelope.Disposition != OriginalRetainedUnconvertedV2 || !envelope.Binding.valid() || envelope.Binding.RunID != ev.RunID || envelope.Binding.ParentHead != ev.ParentHead || envelope.Binding.BatchOrdinal != ev.BatchOrdinal || envelope.Binding.ConfigID != configID[0] {
					return bad
				}
				var restored bool
				v, restored = envelope.directionalView()
				if !restored {
					return bad
				}
				_, frameCharge, priced := retainedFrameSupplementV2(uint64(len(raw)), 1)
				if !priced || meter.parseEffect(ctx, frameCharge[4], func() error {
					if !retainedOriginalLinkageV2(v) {
						return bad
					}
					return nil
				}) != nil {
					return bad
				}
			} else if retainedDecodeContextV1(ctx, raw, &v, false) != nil {
				return bad
			}
			if len(v.Requests) != 3 || v.Request.URI != f.URI || v.Request.Line == nil || v.Request.Character == nil || *v.Request.Line != f.Position.Line || *v.Request.Character != f.Position.Character || v.Session.Workspace != workspace || v.Session.Generation != f.Generation || v.Supply.Generation != f.Generation || v.Supply.SessionID != v.Session.SessionID || v.Supply.URI != f.URI || v.Request.Deadline.IsZero() || v.Request.Deadline.After(deadline) || v.Request.SessionID != v.Session.SessionID || v.Request.Generation != v.Session.Generation || v.Request.Directions != sessionruntime.PrivateCallsIncoming|sessionruntime.PrivateCallsOutgoing {
				return bad
			}
			if ev.Schema == retainedBatchSchemaOriginalsV3 && v.Supply.DocumentVersion != documentVersion {
				return bad
			}
			originalEnd = v.Request.Deadline
			var prepare struct {
				TextDocument lsp.TextDocumentIdentifier `json:"textDocument"`
				Position     lsp.Position               `json:"position"`
			}
			if retainedDecodeContextV1(ctx, v.Requests[0].Params, &prepare, false) != nil || prepare.TextDocument.URI != f.URI || prepare.Position != f.Position {
				return bad
			}
			methods := [3]string{"textDocument/prepareCallHierarchy", "callHierarchy/incomingCalls", "callHierarchy/outgoingCalls"}
			nativeIDs := map[uint64]bool{}
			for j, r := range v.Requests {
				if r.Ordinal != j || r.Method != methods[j] || r.Generation != f.Generation || r.RequestID == 0 || nativeIDs[r.RequestID] || len(r.RequestFrame) == 0 || len(r.ResponseFrames) == 0 {
					return bad
				}
				nativeIDs[r.RequestID] = true
			}
			j := 1
			if f.Family == "OUTGOING" {
				j = 2
			}
			if v.Requests[j].RequestID != f.RequestID {
				return bad
			}
			result = v.Requests[j].Result
			sid = v.Session.SessionID
			digest = cat.NativeDigestV3(v.Supply.Content)
			if f.ConversionUnavailable {
				if f.Proof != (publication.StoredObject{}) || f.Composite != (publication.StoredObject{}) {
					return bad
				}
				unknown = true
			} else if !f.Proof.Valid() || !f.Composite.Valid() {
				return bad
			}
		} else {
			var v struct {
				Schema, Workspace string
				Deadline          time.Time
				Metadata          sessionruntime.SessionMetadata
				Supply            sessionruntime.DocumentSupply
				Pair              sessionruntime.OwnedMethodPair
			}
			if retainedDecodeContextV1(ctx, raw, &v, true) != nil || v.Schema != "lsp-trace.retained-method-original.v1" || v.Workspace != workspace || v.Deadline.IsZero() || v.Deadline.After(deadline) || v.Pair.Key.ID != f.RequestID || v.Pair.Key.Generation != f.Generation || v.Pair.Generation != f.Generation || v.Pair.SessionID == "" || v.Pair.Source == nil || v.Pair.Source.URI != f.URI || v.Supply.URI != f.URI || v.Supply.SessionID != v.Pair.SessionID || v.Supply.Generation != f.Generation || v.Supply.DocumentVersion != v.Pair.Source.Version || v.Pair.Source.SHA256 != cat.NativeDigestV3(v.Supply.Content) || f.Proof != (publication.StoredObject{}) || f.Composite != (publication.StoredObject{}) || f.ConversionUnavailable {
				return bad
			}
			method := map[string]string{"SYMBOLS": "textDocument/documentSymbol", "D": "textDocument/definition", "R": "textDocument/references"}[f.Family]
			var params struct {
				TextDocument lsp.TextDocumentIdentifier `json:"textDocument"`
				Position     lsp.Position               `json:"position"`
			}
			if v.Pair.Method != method || retainedDecodeContextV1(ctx, v.Pair.Params, &params, false) != nil || params.TextDocument.URI != f.URI || f.Family != "SYMBOLS" && params.Position != f.Position {
				return bad
			}
			originalEnd = v.Deadline
			if f.Family == "SYMBOLS" {
				documentVersion = v.Supply.DocumentVersion
			}
			sid = v.Pair.SessionID
			digest = v.Pair.Source.SHA256
			result = v.Pair.Result
			if f.Family == "SYMBOLS" && retainedDecodeContextV1(ctx, result, &symbols, false) != nil {
				return bad
			}
		}
		if !originalDeadline.IsZero() && !originalEnd.Equal(originalDeadline) {
			return bad
		}
		originalDeadline = originalEnd
		if sid == "" || (sessionID != "" && (sessionID != sid || generation != f.Generation || sourceDigest != digest)) {
			return bad
		}
		sessionID, generation, sourceDigest = sid, f.Generation, digest
		id := fmt.Sprintf("%s/%d/%d", sid, f.Generation, f.RequestID)
		if ids[id] {
			return bad
		}
		ids[id] = true
		empty := retainedEmptyV1
		if ev.Schema == retainedBatchSchemaOriginalsV3 && (f.Family == "INCOMING" || f.Family == "OUTGOING") {
			empty = retainedEmptyResultV3
		}
		if (f.Disposition == "OBSERVED_EMPTY") != empty(result) {
			return bad
		}
		for _, r := range []publication.StoredObject{f.Proof, f.Composite} {
			if r != (publication.StoredObject{}) {
				if _, e = meter.read(ctx, root, "inventory-retained-original-", r, 16<<20); e != nil {
					return e
				}
			}
		}
	}
	if first.Disposition == "UNSUPPORTED" {
		if len(ev.Families) != 1 {
			return bad
		}
	} else {
		if first.Disposition != "OBSERVED" && first.Disposition != "OBSERVED_EMPTY" {
			return bad
		}
		var positions []lsp.Position
		truncated := false
		var visit func([]lsp.DocumentSymbol, int) bool
		visit = func(ss []lsp.DocumentSymbol, depth int) bool {
			if depth > 64 {
				return false
			}
			for _, s := range ss {
				if meter.checkpoint(ctx) != nil {
					return false
				}
				if len(positions) == 1024 {
					truncated = true
					return true
				}
				positions = append(positions, s.SelectionRange.Start)
				if !visit(s.Children, depth+1) {
					return false
				}
				if truncated {
					return true
				}
			}
			return true
		}
		if !visit(symbols, 0) {
			return bad
		}
		expected := 1 + 4*len(positions)
		if truncated {
			expected++
		}
		if len(ev.Families) != expected {
			return bad
		}
		for i, p := range positions {
			for j := 0; j < 4; j++ {
				if ev.Families[1+4*i+j].Position != p {
					return bad
				}
			}
			in, out := ev.Families[1+4*i+2], ev.Families[1+4*i+3]
			if in.Original == (publication.StoredObject{}) && in.Disposition != out.Disposition {
				return bad
			}
			if in.Original != out.Original || in.Proof != out.Proof || in.Composite != out.Composite || in.ConversionUnavailable != out.ConversionUnavailable || in.RetentionDisposition != out.RetentionDisposition || in.OriginalEncoding != out.OriginalEncoding {
				return bad
			}
		}
	}
	if ev.Unknown != unknown {
		return bad
	}
	return nil
}

// ValidateTerminal consumes the second and final phase of the funded result.
// The existing funded Take readback already verified the immutable originals.
// This phase adds no file reads: it uses the verified frozen member count and
// the same pure terminal transition algebra used by historical verification.
func (r InventoryRetainedResultV1) ValidateTerminal(ctx context.Context, root *publication.Root, record InventoryRetainedRecordV1, ref publication.StoredObject, after []byte) error {
	if r.state == nil || !r.state.used.Load() || !r.state.terminalTaken.CompareAndSwap(false, true) {
		return ErrPrivateDiscoveryOperationV2
	}
	s := r.state
	if ctx == nil || ctx.Err() != nil || root != s.root || !time.Now().Before(s.deadline) || !bytes.Equal(record.Evidence.ReservationClaim, s.claimed) || !reflect.DeepEqual(record.Evidence, s.evidence) {
		return ErrPrivateDiscoveryOperationV2
	}
	if err := InventoryRetainedTerminalShapeV1(record, ref, after, s.totalMembers); err != nil {
		return err
	}
	if s.selection != nil {
		s.selection.terminal.Store(hashLabelV2(string(after)))
	}
	return nil
}

// InventoryRetainedTerminalShapeV1 is pure and effect-free. It establishes no
// artifact authenticity, custody or permission. Tests use it to build adversarial
// stored fixtures, never to mint the opaque result required by terminal commit.
func InventoryRetainedTerminalShapeV1(record InventoryRetainedRecordV1, ref publication.StoredObject, after []byte, totalMembers int) error {
	if InventoryRetainedPrefixSchemaV2(record.Evidence.Schema) == "" || record.Schema != InventoryRetainedPrefixSchemaV2(record.Evidence.Schema) || record.RunID != record.Evidence.RunID || record.Evidence.BatchOrdinal < 0 || uint64(record.Evidence.BatchOrdinal) != record.Index || record.Evidence.ParentHead != cat.NativeDigestV3(record.Evidence.ReservationClaim) || !ref.Valid() || ref.Bytes > 8<<20 || totalMembers < 1 {
		return ErrPrivateDiscoveryOperationV2
	}
	want, e := retainedTerminalFieldsV1(record, ref, totalMembers)
	if e != nil {
		return e
	}
	_, got, e := inventoryParentDecodeV1(after)
	if e != nil || !retainedFieldsEqualV1(got, want) {
		return ErrPrivateDiscoveryOperationV2
	}
	return nil
}
