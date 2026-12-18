//go:build darwin || linux

package applicationinventory

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"time"

	"lsp-trace/internal/describerequest"
	dw "lsp-trace/internal/describeworker"
	sc "lsp-trace/internal/inventorysuccessor/sourcecontinuation"
	cat "lsp-trace/internal/provisionalfeaturecatalog"
	"lsp-trace/internal/publication"
)

const retainedDescribeRevisionVersionV4 = "lsp-trace.retained-describe-revision.v4"
const retainedDescribePredecessorPrefixV4 = "inventory-describe-predecessor-v4-"
const retainedDescribeInitialVersionV4 = "lsp-trace.retained-describe-initial.v4"

// Initial issuance is not reconciliation: no predecessor or operation receipt.
func initialRetainedDescribeV4() *retainedDescribeRevisionV4 {
	return &retainedDescribeRevisionV4{Version: retainedDescribeInitialVersionV4, Contract: describerequest.RetainedDescribeContractV4, Stage: "INITIAL"}
}

func (h durableInventoryHead) usesRetainedDescribeV4() bool {
	r := h.RetainedDescribeRevision
	return r != nil && h.retainedDescribeRevisionShapeV4() && (r.Stage == "INITIAL" || r.Stage == "FINAL")
}

type retainedDescribeRevisionV4 struct {
	Version, Contract, Stage       string
	Predecessor                    publication.StoredObject
	PredecessorTask, SuccessorTask string
	OperationReceiptDeadline       int64
}

func (h durableInventoryHead) retainedDescribeRevisionShapeV4() bool {
	r := h.RetainedDescribeRevision
	if r == nil {
		return true
	}
	if r.Version == retainedDescribeInitialVersionV4 {
		return r.Contract == describerequest.RetainedDescribeContractV4 && r.Stage == "INITIAL" &&
			r.Predecessor == (publication.StoredObject{}) && r.PredecessorTask == "" &&
			r.SuccessorTask == "" && r.OperationReceiptDeadline == 0 &&
			h.RecordsVersion == RecordsVersionV1 && h.Schema == discoveryInventoryHeadVersion
	}
	if r.Version != retainedDescribeRevisionVersionV4 || r.Contract != describerequest.RetainedDescribeContractV4 || !r.Predecessor.Valid() || !validDurableID(r.PredecessorTask) || !validDurableID(r.SuccessorTask) || r.PredecessorTask == r.SuccessorTask || r.OperationReceiptDeadline <= 0 || h.RecordsVersion != RecordsVersionV1 || h.Schema != discoveryInventoryHeadVersion {
		return false
	}
	switch r.Stage {
	case "CLAIMED":
		return h.Status == "CLAIMED" && h.Phase == "Describe" && h.Sequence == 1 && h.CompletionCursor == 0 && h.ClaimedRecord == nil && h.TaskID == r.PredecessorTask
	case "FINAL":
		return h.TaskID != r.PredecessorTask && (h.TaskID != r.SuccessorTask || h.PreviousTaskID == r.PredecessorTask && h.Sequence == 1)
	}
	return false
}

func (s DurableStore) acceptedRetainedDescribeV4(h durableInventoryHead) error {
	if !h.retainedDescribeRevisionShapeV4() {
		return ErrDurableInventory
	}
	r := h.RetainedDescribeRevision
	if r.Version == retainedDescribeInitialVersionV4 {
		return verifyInventoryAcceptance(s.Root, h.Acceptance, inventoryAcceptance(h), h)
	}
	raw, err := publication.ReadObject(s.Root, retainedDescribePredecessorPrefixV4, r.Predecessor)
	if err != nil {
		return err
	}
	var p durableInventoryHead
	if decodeInventoryHead(raw, &p) != nil || p.RetainedDescribeRevision != nil || p.RunID != h.RunID || p.TaskID != r.PredecessorTask || p.Status != "READY" || p.Phase != "Describe" || p.Sequence != 1 || p.CompletionCursor != 0 || p.ClaimedRecord != nil || !p.completionValid() || s.accepted(p) != nil {
		return ErrDurableInventory
	}
	if h.Used < p.Used || h.Work < p.Work || h.Packets <= p.Packets || h.DeliverySpent < p.DeliverySpent || !h.validLimits() {
		return ErrDurableInventory
	}
	if r.Stage == "CLAIMED" {
		// Unlike ordinary acceptance, a dedicated claim cannot change delivery
		// offsets/spending, completion cursors, or any other predecessor field.
		expected := p
		expected.RetainedDescribeRevision = r
		expected.Status = "CLAIMED"
		expected.Used, expected.Work, expected.Packets = h.Used, h.Work, h.Packets
		want, e1 := encodeInventoryHead(expected)
		got, e2 := encodeInventoryHead(h)
		if e1 != nil || e2 != nil || !bytes.Equal(want, got) {
			return ErrDurableInventory
		}
		return nil
	}
	if h.TaskID == r.SuccessorTask {
		if h.Deadline != p.Deadline || h.RunDeadline != p.RunDeadline || h.AcceptanceDeadline != p.AcceptanceDeadline || h.SemanticNS != p.SemanticNS || h.Issued != p.Issued || h.Window != p.Window || h.TaskIssuedNS != p.TaskIssuedNS {
			return ErrDurableInventory
		}
		return publication.VerifyTimedCompletion(s.Root, h.Acceptance, inventoryAcceptance(h), time.Unix(0, r.OperationReceiptDeadline))
	}
	return verifyInventoryAcceptance(s.Root, h.Acceptance, inventoryAcceptance(h), h)
}

func retainedDescribeEvidenceMatchesV4(h durableInventoryHead, schema string) bool {
	if h.usesRetainedDescribeV4() {
		return schema == sc.RetainedWorkspaceEvidenceVersionV4
	}
	return schema == sc.RetainedWorkspaceEvidenceVersionV3
}
func retainedDescribeRawMatchesV4(h durableInventoryHead, raw []byte) bool {
	var v struct{ Schema string }
	return json.Unmarshal(raw, &v) == nil && retainedDescribeEvidenceMatchesV4(h, v.Schema)
}
func applyRetainedDescribeContractV4(c *TaskContract) {
	c.RetainedDescribeContract = describerequest.RetainedDescribeContractV4
	c.Rules = strings.Replace(c.Rules, "Read the entire input before judging.", "Read the complete selected root and claim-critical context; disclose coverage and unread limitations.", 1)
	c.Rules += " " + describerequest.RetainedReferenceInstructionsV4
}

// ReconcileRetainedWorkspaceDescribeV4 is internal and unmounted. It replaces the
// reading contract once, not a semantic task completion or a renewed lease.
func (s DurableStore) ReconcileRetainedWorkspaceDescribeV4(ctx context.Context, run, expectedTask string) (DurableTask, error) {
	return s.reconcileRetainedWorkspaceDescribeV4(ctx, run, expectedTask, nil, newDurableID)
}

// Hooks and identity source are package-private deterministic failure controls.
func (s DurableStore) reconcileRetainedWorkspaceDescribeV4(ctx context.Context, run, expectedTask string, checkpoint func(string), identity func() (string, error)) (DurableTask, error) {
	bad := func(err error) (DurableTask, error) { return DurableTask{}, err }
	end, err := retainedWorkspacePreparationDeadline(ctx, time.Now())
	if err != nil {
		return bad(err)
	}
	h, old, err := s.headContext(ctx, run)
	if err != nil {
		return bad(err)
	}
	if h.TaskID != expectedTask || h.RetainedDescribeRevision != nil || h.Schema != discoveryInventoryHeadVersion || h.RecordsVersion != RecordsVersionV1 || h.Status != "READY" || h.Phase != "Describe" || h.Sequence != 1 || h.CompletionCursor != 0 || h.ClaimedRecord != nil || !h.observationalSemantic() || s.accepted(h) != nil {
		return bad(ErrDurableInventory)
	}
	for _, ns := range []int64{h.Deadline, h.RunDeadline} {
		if ns > 0 && time.Unix(0, ns).Before(end) {
			end = time.Unix(0, ns)
		}
	}
	// An operation watchdog does not change any persisted semantic timing field.
	if cap := time.Now().Add(30 * time.Second); cap.Before(end) {
		end = cap
	}
	ctx, cancel := context.WithDeadline(ctx, end)
	defer cancel()
	if ctx.Err() != nil {
		return bad(ctx.Err())
	}
	next, err := identity()
	if err != nil {
		return bad(err)
	}
	if !validDurableID(next) || next == h.TaskID || next == h.PreviousTaskID {
		return bad(ErrDurableInventory)
	}
	// Record each bounded reservation before its work, including failed work. This
	// uses the existing recorded data-step primitive; no global policy is changed.
	if h.Used >= ^uint64(0)/32 || uint64(len(old)) > (^uint64(0)-32768)/8 {
		return bad(ErrDurableInventory)
	}
	recordCost := 8*uint64(len(old)) + 32768 // checked head is bounded by its stored representation
	b, err := cat.NewRecordedCompletionStep(end, ^uint64(0)/32-h.Used, h.Used, recordCost, func(c context.Context, prior, total uint64) error {
		if prior != h.Used || total < prior || total > ^uint64(0)/32 || h.Packets == ^uint64(0) {
			return ErrDurableInventory
		}
		n := h
		n.Used = total
		n.Work = 32 * total
		n.Packets++
		raw, e := s.change(c, old, n)
		if e == nil {
			h = n
			old = raw
		}
		return e
	})
	if err != nil {
		return bad(err)
	}
	v, err := s.state(ctx, h, b)
	if err != nil {
		return bad(err)
	}
	if v.Cursor != 0 || len(v.Prepared) == 0 || len(v.Completed) != 0 || len(v.Descriptions) != 0 || v.Report.SuccessfulDescriptions != 0 || !v.Policy.ReviewMode.Valid() || v.Policy.Reviewer != v.Reviewer || v.Reviewer == "" || !v.Policy.ReviewMode.AllowsSameActor() && v.Reviewer == v.Interpreter || v.Interpreter != h.Actor || len(v.PreparedAdmissions) != 0 || len(h.Completion.Inputs) != len(v.Prepared) {
		return bad(ErrDurableInventory)
	}
	var pins dw.HostPinsV2
	var backing sc.RetainedWorkspaceRootManifestV3
	for i, ref := range v.Prepared {
		if !ref.Valid() || v.Report.Dispositions[i].Status != "PREPARED" || b.Reserve(ctx, 8*uint64(ref.Bytes)+32768) != nil {
			return bad(ErrDurableInventory)
		}
		raw, e := s.readRecordObject(ctx, "inventory-evidence-", ref)
		if e != nil {
			return bad(e)
		}
		manifest, e := sc.ParseRetainedWorkspaceReferenceEvidenceV3(raw, run, v.Report.Census[i].ID)
		if e != nil {
			return bad(e)
		}
		if manifest.RootIndex != i {
			return bad(ErrDurableInventory)
		}
		if i == 0 {
			backing = manifest
		} else if manifest.Seal != backing.Seal || manifest.GlobalPartition != backing.GlobalPartition || manifest.SharedContext != backing.SharedContext || manifest.SharedIndex != backing.SharedIndex {
			return bad(ErrDurableInventory)
		}
		var config struct {
			Interpreter string
			Host        dw.ResponseHostV2
			Limits      dw.SuppliedResponseLimits
		}
		if json.Unmarshal(raw, &config) != nil || config.Interpreter != v.Interpreter || config.Limits != h.Completion.Limits {
			return bad(ErrDurableInventory)
		}
		config.Host.Pins.PromptSHA256 = ""
		if i == 0 {
			pins = config.Host.Pins
		} else if pins != config.Host.Pins {
			return bad(ErrDurableInventory)
		}
	}
	if b.Reserve(ctx, 8*uint64(len(old))+32768) != nil {
		return bad(ErrDurableInventory)
	}
	pred, err := publication.StoreObject(s.Root, retainedDescribePredecessorPrefixV4, old)
	if err != nil {
		return bad(err)
	}
	if checkpoint != nil {
		checkpoint("before-claim")
	}
	r := &retainedDescribeRevisionV4{Version: retainedDescribeRevisionVersionV4, Contract: describerequest.RetainedDescribeContractV4, Stage: "CLAIMED", Predecessor: pred, PredecessorTask: h.TaskID, SuccessorTask: next, OperationReceiptDeadline: end.UnixNano()}
	claimed := h
	claimed.RetainedDescribeRevision = r
	claimed.Status = "CLAIMED"
	if claimed.Packets == ^uint64(0) {
		return bad(ErrDurableInventory)
	}
	claimed.Packets++
	raw, err := s.change(ctx, old, claimed)
	if err != nil {
		return bad(err)
	}
	h, old = claimed, raw
	if checkpoint != nil {
		checkpoint("claimed")
	}
	// All subsequent reservations CAS against this dedicated claim. No restart,
	// restoration, rebase, or ordinary completion-cursor reservation is possible.
	completion := h.Completion
	completion.Inputs = append([]int(nil), h.Completion.Inputs...)
	completion.Payloads = append([]uint64(nil), h.Completion.Payloads...)
	for i, ref := range v.Prepared {
		upgraded, payload, e := sc.ReconcileRetainedWorkspaceEvidenceV4(ctx, s.Root, ref, run, v.Report.Census[i].ID, v.Interpreter, h.Completion.Limits, b)
		if e != nil {
			return bad(e)
		}
		v.Prepared[i] = upgraded
		completion.Inputs[i] = upgraded.Bytes
		completion.Payloads[i] = payload
	}
	// The head's completion arrays must not change while reservations still bind
	// the predecessor claim. Work above uses private copies (installed below).
	state, err := s.saveState(ctx, v, b)
	if err != nil {
		return bad(err)
	}
	final := h
	final.Completion = completion
	revision := *r
	revision.Stage = "FINAL"
	final.RetainedDescribeRevision = &revision
	final.Status = "READY"
	final.PreviousTaskID = h.TaskID
	final.TaskID = next
	final.State = state
	final.Input = v.Prepared[v.Cursor]
	if err = s.buildDelivery(ctx, &final, b); err != nil {
		return bad(err)
	}
	final.Used = h.Used
	final.Work = h.Work
	final.Packets = h.Packets
	final.Acceptance = "inventory-accepted-" + run + "-" + next
	if checkpoint != nil {
		checkpoint("successor-CAS")
	}
	if _, err = s.change(ctx, old, final); err != nil {
		return bad(err)
	}
	if checkpoint != nil {
		checkpoint("receipt")
	}
	if err = publication.PublishTimedCompletion(ctx, s.Root, final.Acceptance, inventoryAcceptance(final), end); err != nil {
		return bad(err)
	}
	return s.Task(ctx, run, next)
}
