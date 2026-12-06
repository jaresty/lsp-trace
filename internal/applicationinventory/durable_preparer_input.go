//go:build darwin || linux

package applicationinventory

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	is "lsp-trace/internal/inventorysuccessor"
	sc "lsp-trace/internal/inventorysuccessor/sourcecontinuation"
	cat "lsp-trace/internal/provisionalfeaturecatalog"
	"lsp-trace/internal/publication"
	"time"
)

func retainedPreparerHeadValid(h durableInventoryHead) bool {
	return retainedPreparerParent(h, nil)
}

// Restore the exact paid acquisition predecessor, never a new lease.
func retainedPreparerParent(h durableInventoryHead, parent *[]byte) bool {
	g := h.RetainedInput
	if g.Mixed && (h.OrdinaryReader != nil || g.CallerBytes != 0 && g.CallerBytes != ordinaryInputPolicy().CallerBytes) {
		return false
	}
	if r := h.OrdinaryReader; r != nil {
		if h.Status != "INPUT_ADMITTED" || !validDurableID(r.ID) || !r.Input.Valid() || r.Input.Bytes > int(ordinaryInputPolicy().EvidenceBytes) || r.Spent > h.Used || r.Pages > h.Packets || h.Work != h.Used*32 {
			return false
		}
		if g.CallerBytes != ordinaryInputPolicy().CallerBytes+ordinaryInputPolicy().ReaderBytes || r.Pages > 1<<20 {
			return false
		}
		base := uint64(r.Input.Bytes)*6 + 16384
		if r.Spent < r.Pages*(base+2) || r.Spent > r.Pages*(base+2*uint64(min(r.Input.Bytes, 32768))) || r.Spent%2 != 0 {
			return false
		}
		if (r.Inspections == 0) != (r.InspectDeadline == 0) || r.InspectDeadline < 0 {
			return false
		}
		if r.Inspections != 0 {
			a := h.Acquisition
			if a == nil || r.Inspections > h.Packets-r.Pages {
				return false
			}
			q, _, ok := is.InventoryRetainedInspectionQuoteV1(a.Retained+a.Inspections, a.HistoryBytes, a.HistoryObjects)
			if !ok || q == 0 || r.Inspections > (h.Used-r.Spent)/q {
				return false
			}
			h.Used -= r.Inspections * q
			h.Packets -= r.Inspections
		}
		h.Used -= r.Spent
		h.Work = h.Used * 32
		h.Packets -= r.Pages
		h.OrdinaryReader = nil
	}
	a := h.Acquisition
	cost, v := is.RetainedPreparerQuote()
	if g.H != cost || g.Allocation != v || h.Schema != retainedAcquisitionHeadVersion || h.Phase != "RetainedPreparation" || a == nil || g.Batch < 0 || g.Batch > 1 || (g.Batch == 1) != (h.MixedAdmission != nil) || g.Batch == 1 && !g.Mixed || a.Done != (!g.Mixed || g.Batch == 1) || a.Retained != uint64(1+g.Batch) || a.Slot != nil || a.Inspection != nil || h.Native != nil || g.RunID != h.RunID || !inventoryAcquisitionDigest(g.NativeParent) || !inventoryAcquisitionDigest(g.Parent) || g.Prefix != a.Prefix || g.Ordinal >= a.Next.Ordinal || g.Denominator != a.Denominator || g.Deadline <= 0 || h.Used < cost || h.acquisitionUsed() > h.Limit || h.Work != 32*h.Used || h.Packets < 1 {
		return false
	}
	if g.CallerBytes != 0 {
		if (g.CallerBytes != ordinaryInputPolicy().CallerBytes && g.CallerBytes != ordinaryInputPolicy().CallerBytes+ordinaryInputPolicy().ReaderBytes) || h.Used < cost+g.CallerBytes || h.Packets < 2 {
			return false
		}
		h.Used -= g.CallerBytes
		h.Packets--
		if g.Output.Valid() {
			if h.Status != "INPUT_ADMITTED" || h.Sequence != 1+g.Batch || !h.Input.Valid() || h.OutputBytes == 0 || h.OutputBytes > uint64(1+g.Batch)*ordinaryInputPolicy().EvidenceBytes {
				return false
			}
			h.Input, h.OutputBytes, h.Sequence, h.Status = publication.StoredObject{}, 0, 0, "INPUT_RETAINED"
			if m := h.MixedAdmission; m != nil {
				h.Input, h.OutputBytes, h.Sequence = m.Admission, m.EvidenceBytes, 1
			}
		}
	}
	if g.Output == (publication.StoredObject{}) {
		if h.Status != "CLAIMED" || h.Deadline != g.Deadline || !validDurableID(h.TaskID) {
			return false
		}
	} else if h.Status != "INPUT_RETAINED" || !g.Output.Valid() || h.TaskID != "" || h.Deadline != 0 {
		return false
	}
	h.Phase = "RetainedAcquisition"
	h.Status = "PARTIAL"
	h.TaskID = ""
	h.Deadline = 0
	h.Used -= cost
	h.Work = h.Used * 32
	h.Packets--
	h.RetainedInput = nil
	b, e := encodeInventoryHead(h)
	if e != nil || cat.NativeDigestV3(b) != g.Parent || !retainedAcquisitionHeadValid(h) {
		return false
	}
	if parent != nil {
		*parent = b
	}
	return true
}

// StageRetainedPreparerInput is an opt-in one-batch owner transition. It does
// not upgrade a stored prefix: the live producer must deliver its unspent pair.
// Legacy input-only configurations never admit. A paid but interrupted claim
// is not an admission, even if immutable objects were already stored.
func (s DurableStore) StageRetainedPreparerInput(ctx context.Context, run, expected string, r is.InventoryRetainedResultV1) (publication.StoredObject, error) {
	return s.stagePreparerInput(ctx, run, expected, r, false)
}
func (s DurableStore) StageMixedPreparerInput(ctx context.Context, run, expected string, r is.InventoryRetainedResultV1) (publication.StoredObject, error) {
	return s.stagePreparerInput(ctx, run, expected, r, true)
}
func (s DurableStore) stagePreparerInput(ctx context.Context, run, expected string, r is.InventoryRetainedResultV1, mixed bool) (publication.StoredObject, error) {
	bad := func() (publication.StoredObject, error) { return publication.StoredObject{}, ErrDurableInventory }
	h, old, e := s.headContext(ctx, run)
	if e != nil || cat.NativeDigestV3(old) != expected {
		return bad()
	}
	claim := r.PreparerClaim
	if mixed {
		claim = r.MixedPreparerClaim
	}
	g, ok := claim(ctx, s.Root, old)
	if !ok {
		return bad()
	}
	c, e := s.ownedConfig(h)
	if e != nil || !retainedAcquisitionConfigValid(c) || (!mixed && !c.AcquisitionLimits.PrepareFirst || mixed && (!c.AcquisitionLimits.SelectMixedPair || c.AcquisitionLimits.OrdinaryInput == nil)) {
		return bad()
	}
	cost, v := is.RetainedPreparerQuote()
	if h.Sequence >= c.MaxAdmissions {
		return bad()
	}
	spent, valid := retainedLinuxSpent(h)
	if !valid {
		return bad()
	}
	q, ok := quoteInventoryOperation("prepare-retained", "H_LOGICAL_BYTES", h.acquisitionUsed(), h.Limit, cost)
	if !ok {
		return bad()
	}
	if e = q.requireFunding(); e != nil {
		return publication.StoredObject{}, e
	}
	for i, n := range v {
		q, ok = quoteInventoryOperation("prepare-retained", fmt.Sprintf("NATIVE_VECTOR_%02d", i), spent[i], c.AcquisitionLimits.Vector[i], n)
		if !ok {
			return bad()
		}
		if e = q.requireFunding(); e != nil {
			return publication.StoredObject{}, e
		}
	}
	ctx, cancel := context.WithDeadline(ctx, time.Unix(0, g.Deadline))
	defer cancel()
	h.Used += cost
	h.Work = 32 * h.Used
	h.Packets++
	h.RetainedInput = &g
	h.Phase = "RetainedPreparation"
	h.Status = "CLAIMED"
	h.Deadline = g.Deadline
	h.TaskID, e = newDurableID()
	if e != nil || !h.completionValid() {
		return bad()
	}
	b, e := encodeInventoryHead(h)
	if e != nil || len(b) > inventoryHeadLimit(h) {
		return bad()
	}
	proof, e := publication.CommitBoundFile(ctx, s.Root, inventoryHeadName(run), old, b)
	if e != nil {
		return publication.StoredObject{}, e
	}
	policy := c.AcquisitionLimits.OrdinaryInput
	var record publication.StoredObject
	var recordBytes []byte
	var evidenceBytes uint64
	var reader *ordinaryReader
	var selected sc.PrivateSelectedResultV2
	out, e := r.StagePreparerInput(ctx, proof, func(ctx context.Context, op is.PrivateSelectedSourceOperationV2, family string) error {
		var role sc.PrivateSelectedRoleV3
		switch family {
		case "D":
			role = sc.PrivateSelectedRoleV3{Kind: "RESOLVES_TO_DEFINITION", Role: "DEFINITION_TARGET"}
		case "R":
			role = sc.PrivateSelectedRoleV3{Kind: "REFERENCES_SYMBOL", Role: "REFERENCED_SYMBOL"}
		default:
			return ErrDurableInventory
		}
		var err error
		selected, err = sc.PrepareSelectedRoleV3(ctx, op, role)
		if err != nil {
			return fmt.Errorf("ordinary %s source role: %w", family, err)
		}
		a, ok := op.CompletedAccountingV1()
		if !ok || !selected.InventoryAccountingMatchesV1(a) {
			return ErrDurableInventory
		}
		if policy == nil {
			return nil
		} // historical retained-only config
		q, ok := quoteInventoryOperation("retain-ordinary-input", "H_LOGICAL_BYTES", h.acquisitionUsed(), h.Limit, policy.CallerBytes+policy.ReaderBytes)
		if !ok {
			return ErrDurableInventory
		}
		if err := q.requireFunding(); err != nil {
			return err
		}
		g.CallerBytes = policy.CallerBytes + policy.ReaderBytes
		h.Used += g.CallerBytes
		h.Work = h.Used * 32
		h.Packets++
		b, err = s.change(ctx, b, h)
		if err != nil {
			return fmt.Errorf("ordinary caller debit: %w", err)
		}
		deadline := time.Unix(0, g.Deadline)
		if max := time.Now().Add(30 * time.Second); max.Before(deadline) {
			deadline = max
		}
		budget, err := cat.NewCallerBudgetV3(deadline, policy.CallerBytes)
		if err != nil {
			return err
		}
		_, unit, req, ok := selected.Selected()
		if !ok {
			return ErrDurableInventory
		}
		lead := fmt.Sprintf("%s-%06d", run, h.Sequence)
		binding := sc.CallerDescribeBindingV3{AttemptID: lead, Interpreter: policy.Host, Deadline: deadline, Limits: policy.ResponseLimits, Budget: budget}
		binding.Pins.PromptSHA256 = "sha256:" + req.Envelope.InputSHA256
		ref, payload, err := sc.RetainOrdinaryInput(ctx, s.Root, run, lead, selected, binding, policy.EvidenceBytes)
		if err != nil {
			return fmt.Errorf("ordinary evidence retention: %w", err)
		}
		evidenceBytes = uint64(ref.Bytes)
		if !ref.Valid() || evidenceBytes > policy.EvidenceBytes {
			return ErrDurableInventory
		}
		if evidenceBytes > c.MaxAdmittedEvidenceBytes || h.OutputBytes > c.MaxAdmittedEvidenceBytes-evidenceBytes {
			return ErrDurableInventory
		}
		evidenceBytes += h.OutputBytes
		node := ownedAdmissionRecord{Schema: "lsp-trace.ordinary-input-admission.v1", RunID: run, LeadID: lead, Index: h.Sequence, Previous: h.Input, Evidence: ref, Binding: InventoryAdmissionBinding{Index: h.Sequence, Provenance: g.Parent, SourceUnitID: unit.ID, RequestID: req.RecordID}, Payload: payload, AdmittedEvidenceBytes: evidenceBytes}
		// Charge the bounded encoding separately, before constructing it. The
		// second reservation covers storing and verifying those exact bytes.
		if err := budget.Reserve(ctx, 16384); err != nil {
			return err
		}
		raw, err := json.Marshal(node)
		if err != nil || len(raw) > 16384 {
			return ErrDurableInventory
		}
		if err := budget.Reserve(ctx, 16*uint64(len(raw))+32768); err != nil {
			return fmt.Errorf("ordinary admission record reservation: %w", err)
		}
		record, err = publication.StoreObject(s.Root, "inventory-admission-", raw)
		if err != nil {
			return err
		}
		got, err := publication.ReadObject(s.Root, "inventory-admission-", record)
		if err != nil || !bytes.Equal(got, raw) {
			return ErrDurableInventory
		}
		if mixed {
			recordBytes = raw
		}
		if policy.ReaderBytes == 0 {
			return nil
		}
		readerBudget, err := cat.NewCallerBudgetV3(deadline, policy.ReaderBytes)
		if err != nil {
			return err
		}
		if err = readerBudget.Reserve(ctx, 16*uint64(ref.Bytes)+32768); err != nil {
			return err
		}
		stored, err := publication.ReadObject(s.Root, "inventory-evidence-", ref)
		if err != nil {
			return err
		}
		projected, err := sc.OrdinaryDescribeInput(stored, run, lead, node.Binding.SourceUnitID, node.Binding.RequestID)
		if err != nil {
			return fmt.Errorf("ordinary projection: %w", err)
		}
		input, err := publication.StoreObject(s.Root, "inventory-input-", projected)
		if err != nil {
			return err
		}
		check, err := publication.ReadObject(s.Root, "inventory-input-", input)
		if err != nil || !bytes.Equal(check, projected) {
			return ErrDurableInventory
		}
		id, err := newDurableID()
		if err != nil {
			return err
		}
		// Require capacity for an uninterrupted traversal with the advertised page size.
		var forward, pages uint64
		for at := 0; at < input.Bytes; {
			cost, n, err := durablePageQuote(input.Bytes, at, 32768)
			if err != nil {
				return err
			}
			forward += cost
			pages++
			at += n
		}
		if forward > h.acquisitionRemaining() || pages > 1<<20-h.Packets {
			return ErrDurableInventory
		}
		reader = &ordinaryReader{ID: id, Input: input}
		return nil
	})
	if e != nil {
		return publication.StoredObject{}, e
	}
	if !selected.Available() {
		return bad()
	}
	g.Output = out
	h.Status = "INPUT_RETAINED"
	if policy != nil {
		if !record.Valid() {
			return bad()
		}
		h.OrdinaryReader = reader
		h.Input, h.OutputBytes, h.Sequence, h.Status = record, evidenceBytes, h.Sequence+1, "INPUT_ADMITTED"
	}
	h.Deadline = 0
	h.TaskID = ""
	if mixed && g.Batch == 0 {
		h.MixedAdmission = &is.MixedAdmissionCursor{Before: old, Charged: b, Record: recordBytes, Claim: g, Admission: record, EvidenceBytes: evidenceBytes}
		h.RetainedInput = nil
		h.Phase, h.Status = "RetainedAcquisition", "PARTIAL"
	}
	if _, e = s.change(ctx, b, h); e != nil {
		return publication.StoredObject{}, e
	}
	return out, nil
}
