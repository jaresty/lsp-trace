//go:build darwin || linux

package applicationinventory

import (
	"context"
	sc "lsp-trace/internal/inventorysuccessor/sourcecontinuation"
	"lsp-trace/internal/publication"
)

// This cursor is read-only. The enclosing head remains owned and retains its
// original admission pointer. It is never eligible for Submit or Result.
type ordinaryReader struct {
	ID              string
	Input           publication.StoredObject
	Spent, Pages    uint64
	Inspections     uint64 `json:",omitempty"`
	InspectDeadline int64  `json:",omitempty"`
}

func (s DurableStore) ordinaryTask(ctx context.Context, h durableInventoryHead, id string) (DurableTask, error) {
	r := h.OrdinaryReader
	if ctx == nil || ctx.Err() != nil || h.Schema != retainedAcquisitionHeadVersion || h.Phase != "RetainedPreparation" || h.Status != "INPUT_ADMITTED" || h.Sequence != 1 || (id != "" && id != r.ID) {
		return DurableTask{}, ErrDurableInventory
	}
	c, e := s.ownedConfig(h)
	if e != nil || !retainedAcquisitionConfigValid(c) || c.AcquisitionLimits.OrdinaryInput == nil || *c.AcquisitionLimits.OrdinaryInput != ordinaryInputPolicy() || h.RetainedInput == nil || h.RetainedInput.CallerBytes != ordinaryInputPolicy().CallerBytes+ordinaryInputPolicy().ReaderBytes {
		return DurableTask{}, ErrDurableInventory
	}
	t := DurableTask{Schema: "lsp-trace.durable-inventory-task.v1", RunID: h.RunID, TaskID: r.ID, Phase: "Describe", Status: "INPUT_AVAILABLE", Sequence: h.Sequence, Used: h.Used, Work: h.Work, Packets: h.Packets, InputSHA256: "sha256:" + r.Input.ID, Artifacts: []sc.DurableDescribeArtifactV1{{ID: "input", Bytes: r.Input.Bytes}}, Completeness: "UNKNOWN"}
	ops := taskContract(t).Operations
	delete(ops, "submit")
	delete(ops, "result")
	t.Contract = TaskContract{Version: "lsp-trace.census-task-contract.v1", Operations: ops, RunByteLimit: h.Limit, Rules: "Read-only prepared Describe input. Concatenate decoded Data pages until Total. Original source is Unit.Body; original protocol prompt is Request.envelope.prompt. No interpreter lease, submission, review or publication."}
	return t, nil
}
func (s DurableStore) readOrdinaryPage(ctx context.Context, h durableInventoryHead, old []byte, id, artifact string, offset, limit int) (sc.DurableDescribePageV1, error) {
	bad := func() (sc.DurableDescribePageV1, error) { return sc.DurableDescribePageV1{}, ErrDurableInventory }
	r := h.OrdinaryReader
	if id != r.ID || artifact != "input" {
		return bad()
	}
	if _, err := s.ordinaryTask(ctx, h, id); err != nil {
		return bad()
	}
	cost, n, err := durablePageQuote(r.Input.Bytes, offset, limit)
	if err != nil || cost > h.acquisitionRemaining() || h.Packets >= 1<<20 {
		return bad()
	}
	h.Used += cost
	h.Work = h.Used * 32
	h.Packets++
	r.Spent += cost
	r.Pages++
	if _, err = s.change(ctx, old, h); err != nil {
		return sc.DurableDescribePageV1{}, err
	}
	data, err := publication.ReadObject(s.Root, "inventory-input-", r.Input)
	if err != nil || ctx.Err() != nil {
		return bad()
	}
	return sc.DurableDescribePageV1{RunID: h.RunID, TaskID: id, ArtifactID: artifact, Offset: offset, Total: len(data), Data: append([]byte(nil), data[offset:offset+n]...)}, nil
}
