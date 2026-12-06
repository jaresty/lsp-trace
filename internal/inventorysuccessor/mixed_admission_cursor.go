//go:build darwin || linux

package inventorysuccessor

import (
	"context"
	"encoding/json"
	"lsp-trace/internal/publication"
)

// MixedAdmissionCursor is a receipt for a completed stage, not a staging grant.
// Before is the exact first retained terminal bound by the live preparation CAS.
type MixedAdmissionCursor struct {
	Before        []byte
	Charged       []byte
	Record        []byte
	Claim         RetainedPreparerClaim
	Admission     publication.StoredObject
	EvidenceBytes uint64
}

func (m MixedAdmissionCursor) Charges() (uint64, [14]uint64, bool) {
	g := m.Claim
	if !g.Mixed || !g.Output.Valid() || !m.Admission.Valid() || m.EvidenceBytes == 0 || g.H == 0 || g.CallerBytes == 0 || g.CallerBytes > ^uint64(0)-g.H || g.H+g.CallerBytes > 1<<40 || g.Allocation == ([14]uint64{}) || len(m.Before) == 0 || len(m.Before) > 16384 || hashLabelV2(string(m.Before)) != g.Parent {
		return 0, [14]uint64{}, false
	}
	// The charged head was the actual predecessor of the admission CAS. Use
	// its persisted claim and absolute counters, not a fresh preparation quote.
	p, pf, err := inventoryParentDecodeV1(m.Before)
	if err != nil {
		return 0, [14]uint64{}, false
	}
	d, df, err := inventoryParentDecodeV1(m.Charged)
	if err != nil || !hashV2("sha256:"+d.TaskID) || d.Deadline != g.Deadline || d.Phase != "RetainedPreparation" || d.Status != "CLAIMED" || p.Packets > 1<<20-2 || d.Packets != p.Packets+2 || d.Used < p.Used || d.acquisitionUsed() > p.Limit || d.Work != 32*d.Used || d.Used-p.Used != g.H+g.CallerBytes {
		return 0, [14]uint64{}, false
	}
	var actual RetainedPreparerClaim
	want := g
	want.Output = publication.StoredObject{}
	if json.Unmarshal(df["RetainedInput"], &actual) != nil || actual != want {
		return 0, [14]uint64{}, false
	}
	for _, k := range []string{"Phase", "Status", "Used", "Work", "Packets", "Deadline", "TaskID", "RetainedInput"} {
		delete(df, k)
		delete(pf, k)
	}
	if !retainedFieldsEqualV1(df, pf) {
		return 0, [14]uint64{}, false
	}
	var record struct {
		Schema, RunID, LeadID string
		Index                 int
		Previous, Evidence    publication.StoredObject
		AdmittedEvidenceBytes uint64
		Binding               struct {
			Index                               int
			Provenance, SourceUnitID, RequestID string
		}
	}
	if len(m.Record) > 16384 || len(m.Record) != m.Admission.Bytes || hashLabelV2(string(m.Record)) != "sha256:"+m.Admission.ID || json.Unmarshal(m.Record, &record) != nil || record.Schema != "lsp-trace.ordinary-input-admission.v1" || record.Index != 0 || record.Binding.Index != 0 || record.Binding.Provenance != g.Parent || record.Binding.SourceUnitID == "" || record.Binding.RequestID == "" || record.Previous != (publication.StoredObject{}) || !record.Evidence.Valid() || record.AdmittedEvidenceBytes != m.EvidenceBytes || uint64(record.Evidence.Bytes) != m.EvidenceBytes || record.RunID != g.RunID || record.LeadID != g.RunID+"-000000" {
		return 0, [14]uint64{}, false
	}
	return d.Used - p.Used, actual.Allocation, true
}

// Check the complete post-admission predecessor, not just its phase and count.
// All unlisted terminal fields (including the frozen next cursor) are immutable.
func (m MixedAdmissionCursor) predecessor(ctx context.Context, h inventoryParentViewV1, f map[string]json.RawMessage) bool {
	paid, _, ok := m.Charges()
	if !ok {
		return false
	}
	p, pf, err := inventoryParentDecodeContextV1(ctx, m.Before)
	if err != nil {
		return false
	}
	a, err := retainedProgressContextV1(ctx, pf)
	if err != nil {
		return false
	}
	g := m.Claim
	if _, present := pf["MixedAdmission"]; present || p.Schema != InventoryRetainedHeadVersionV1 || p.Phase != "RetainedAcquisition" || p.Status != "PARTIAL" || p.Sequence != 0 || p.RunID != g.RunID || p.Input != (publication.StoredObject{}) || p.OutputBytes != 0 || p.acquisitionUsed() > p.Limit || paid > p.acquisitionRemaining() || p.Packets > 1<<20-2 || a.Batches != 1 || a.Retained != 1 || a.Done || a.Slot != nil || a.Inspection != nil || a.Prefix != g.Prefix || a.Denominator != g.Denominator || g.Ordinal >= a.Next.Ordinal || h.Input != m.Admission || h.OutputBytes != m.EvidenceBytes {
		return false
	}
	for k, v := range map[string]any{"MixedAdmission": m, "Used": p.Used + paid, "Work": (p.Used + paid) * 32, "Packets": p.Packets + 2, "Input": m.Admission, "Sequence": 1, "OutputBytes": m.EvidenceBytes} {
		retainedSetContextV1(ctx, pf, k, v)
	}
	return retainedFieldsEqualContextV1(ctx, pf, f)
}
