//go:build darwin || linux

package applicationinventory

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	dw "lsp-trace/internal/describeworker"
	sc "lsp-trace/internal/inventorysuccessor/sourcecontinuation"
	cat "lsp-trace/internal/provisionalfeaturecatalog"
	"lsp-trace/internal/publication"
	"time"
)

// Ordinary caller judgments are explicitly not worker execution or publication.
// Both admissions stay on the same head throughout; none of the worker-pinned
// connected, singleton read-only, or review/publication gates are relaxed.
const mixedSealCost uint64 = 16 << 20  // two bounded admission/evidence reads, validation, projection, store and readback
const mixedSubmitCost uint64 = 1 << 20 // bounded 4KiB supplied adapter and receipt
const mixedTaskWindow = 30 * time.Second

type mixedDescribeItem struct {
	Admission, Evidence, Input publication.StoredObject
	Lead, Request, Unit        string
}
type mixedDescribeCursor struct {
	Local            *publication.StoredObject `json:",omitempty"`
	LocalClaim       bool                      `json:",omitempty"`
	LocalReads       uint64                    `json:",omitempty"`
	ReviewClaim      bool                      `json:",omitempty"`
	Review           *publication.StoredObject `json:",omitempty"`
	GroupClaim       bool                      `json:",omitempty"`
	Proposal         *publication.StoredObject `json:",omitempty"`
	ProposalReads    uint64                    `json:",omitempty"`
	Parent           string
	Items            [2]mixedDescribeItem
	Judgments        [2]publication.StoredObject
	Cursor           int
	Pages, BytesRead [4]uint64 // input0,input1,judgment0,judgment1
	Forward          [2]int
	VerifiedFrontier bool `json:",omitempty"` // absent on legacy heads: their current frontier records reservations only
}

func (m *mixedDescribeCursor) ref(i int) publication.StoredObject {
	if i < 2 {
		return m.Items[i].Input
	}
	return m.Judgments[i-2]
}
func (m *mixedDescribeCursor) id(i int) string {
	ref := "review-required"
	if i < 2 {
		ref = m.Items[i].Input.ID
	}
	return cat.NativeDigestV3([]byte(fmt.Sprintf("ordinary-caller-describe.v1/%s/%d/%s", m.Parent, i, ref)))[7:]
}
func mixedDebit(h *durableInventoryHead, n uint64) bool {
	if h.acquisitionUsed() > h.Limit || n > h.acquisitionRemaining() || h.Packets >= 1<<20 {
		return false
	}
	h.Used += n
	h.Work = 32 * h.Used
	h.Packets++
	return true
}
func mixedDescribeValid(h durableInventoryHead) bool {
	m := h.MixedDescribe
	if m == nil || h.Schema != retainedAcquisitionHeadVersion || h.MixedAdmission == nil || h.RetainedInput == nil || h.RetainedInput.Batch != 1 || h.Sequence != 2 || !inventoryAcquisitionDigest(m.Parent) || m.Cursor < 0 || m.Cursor > 2 || h.acquisitionUsed() > h.Limit || h.Work != 32*h.Used {
		return false
	}
	spent, packets := mixedSealCost, uint64(1)
	submits := m.Cursor
	if h.Phase == "Sealing" {
		if h.Status != "CLAIMED" || h.TaskID != "" || h.Deadline <= 0 || *m != (mixedDescribeCursor{Parent: m.Parent}) {
			return false
		}
	} else {
		for i, x := range m.Items {
			a := h.MixedAdmission.Admission
			if i == 1 {
				a = h.Input
			}
			if x.Admission != a || !x.Evidence.Valid() || x.Evidence.Bytes > 128<<10 || !x.Input.Valid() || x.Input.Bytes > 128<<10 || x.Lead != fmt.Sprintf("%s-%06d", h.RunID, i) || x.Request == "" || x.Unit == "" || m.Forward[i] < 0 || m.Forward[i] > x.Input.Bytes || uint64(m.Forward[i]) > m.BytesRead[i] {
				return false
			}
			if i < m.Cursor {
				if !m.Judgments[i].Valid() || m.Judgments[i].Bytes > 16384 || m.Forward[i] != x.Input.Bytes {
					return false
				}
			} else if m.Judgments[i] != (publication.StoredObject{}) {
				return false
			}
			if i > m.Cursor && (m.Pages[i] != 0 || m.Forward[i] != 0) {
				return false
			}
		}
		if m.Items[0].Unit == m.Items[1].Unit || m.Items[0].Request == m.Items[1].Request || h.TaskID != m.id(m.Cursor) {
			return false
		}
		if m.LocalClaim {
			if !m.ReviewClaim || m.LocalReads > 1<<20 || (m.Local == nil) != (m.Review == nil) || (m.Local != nil && (!m.Local.Valid() || m.Local.Bytes > 128<<10)) {
				return false
			}
			spent += mixedSealCost * (1 + m.LocalReads)
			packets += m.LocalReads
		} else if m.Local != nil || m.LocalReads != 0 {
			return false
		}
		if (m.ReviewClaim || m.Review != nil) && m.Cursor != 2 {
			return false
		}
		if m.GroupClaim {
			if m.Cursor != 2 || !m.VerifiedFrontier || m.ProposalReads > 1<<20 {
				return false
			}
			spent += mixedSealCost + m.ProposalReads*mixedSubmitCost
			packets += 1 + m.ProposalReads
			if m.Proposal != nil && (!m.Proposal.Valid() || m.Proposal.Bytes > 128<<10) {
				return false
			}
		} else if m.Proposal != nil || m.ProposalReads != 0 {
			return false
		}
		if m.Cursor == 2 {
			validStatus := h.Status == "JUDGMENTS_RETAINED" || (m.Proposal != nil && h.Status == "PROPOSAL_RETAINED")
			if m.ReviewClaim {
				if m.Proposal == nil {
					return false
				}
				spent += mixedSealCost
				packets++
				validStatus = m.Review == nil && h.Status == "UNCERTAIN_SPENT" || m.Review != nil && m.Review.Valid() && m.Review.Bytes <= 128<<10 && h.Status == "REVIEW_RETAINED"
			} else if m.Review != nil {
				return false
			}
			phase := "AwaitingReview"
			if m.Review != nil {
				phase = "Reviewed"
			}
			if h.Phase != phase || !validStatus || h.Deadline != 0 {
				return false
			}
		} else if h.Phase != "Describe" || h.Deadline <= 0 || (h.Status != "PENDING" && h.Status != "CLAIMED") {
			return false
		} else if h.Status == "CLAIMED" {
			submits++
		}
	}
	spent += uint64(submits) * mixedSubmitCost
	packets += uint64(submits)
	for i, p := range m.Pages {
		n := m.BytesRead[i]
		r := m.ref(i)
		if p > 1<<20 || (p > 0 && !r.Valid()) || n < p || n > p*uint64(min(32768, r.Bytes)) {
			return false
		}
		spent += p*(6*uint64(r.Bytes)+16384) + 2*n
		packets += p
	}
	if spent > h.Used || packets > h.Packets {
		return false
	}
	h.Used -= spent
	h.Work = h.Used * 32
	h.Packets -= packets
	h.MixedDescribe = nil
	h.Phase, h.Status, h.TaskID, h.Deadline = "RetainedPreparation", "INPUT_ADMITTED", "", 0
	raw, err := encodeInventoryHead(h)
	return err == nil && cat.NativeDigestV3(raw) == m.Parent && retainedPreparerHeadValid(h)
}
func (s DurableStore) sealMixed(ctx context.Context, h durableInventoryHead, old []byte, expected string) (DurableTask, error) {
	bad := func() (DurableTask, error) { return DurableTask{}, ErrDurableInventory }
	if ctx == nil || ctx.Err() != nil || h.MixedDescribe != nil || h.Sequence != 2 || h.Status != "INPUT_ADMITTED" || h.MixedAdmission == nil || h.RetainedInput == nil || h.RetainedInput.Batch != 1 || cat.NativeDigestV3(old) != expected {
		return bad()
	}
	c, err := s.ownedConfig(h)
	if err != nil || c.MaxAdmissions != 2 || !mixedDebit(&h, mixedSealCost) {
		return bad()
	}
	m := &mixedDescribeCursor{Parent: expected}
	h.MixedDescribe = m
	h.Phase, h.Status = "Sealing", "CLAIMED"
	h.Deadline = time.Now().Add(c.OperationWindow).UnixNano()
	ctx, cancel := context.WithDeadline(ctx, time.Unix(0, h.Deadline))
	defer cancel()
	claimed, err := s.change(ctx, old, h)
	if err != nil {
		return DurableTask{}, err
	}
	last := h.Input
	remaining := h.OutputBytes
	for i := 1; i >= 0; i-- {
		if !last.Valid() || last.Bytes > 16384 {
			return bad()
		}
		raw, e := publication.ReadObject(s.Root, "inventory-admission-", last)
		var a ownedAdmissionRecord
		lead := fmt.Sprintf("%s-%06d", h.RunID, i)
		g := h.RetainedInput
		if i == 0 {
			g = &h.MixedAdmission.Claim
			if last != h.MixedAdmission.Admission {
				return bad()
			}
		}
		if e != nil || strictInventory(raw, &a) != nil || a.Schema != "lsp-trace.ordinary-input-admission.v1" || a.RunID != h.RunID || a.LeadID != lead || a.Index != i || a.Binding.Index != i || a.Binding.Provenance != g.Parent || !a.Evidence.Valid() || a.Evidence.Bytes > 128<<10 || a.AdmittedEvidenceBytes != remaining || uint64(a.Evidence.Bytes) > remaining {
			return bad()
		}
		remaining -= uint64(a.Evidence.Bytes)
		raw, e = publication.ReadObject(s.Root, "inventory-evidence-", a.Evidence)
		if e != nil {
			return bad()
		}
		projected, e := sc.OrdinaryDescribeInput(raw, h.RunID, lead, a.Binding.SourceUnitID, a.Binding.RequestID)
		if e != nil || len(projected) > 128<<10 {
			return bad()
		}
		input, e := publication.StoreObject(s.Root, "inventory-input-", projected)
		if e != nil {
			return bad()
		}
		check, e := publication.ReadObject(s.Root, "inventory-input-", input)
		if e != nil || !bytes.Equal(check, projected) {
			return bad()
		}
		m.Items[i] = mixedDescribeItem{last, a.Evidence, input, lead, a.Binding.RequestID, a.Binding.SourceUnitID}
		last = a.Previous
	}
	if remaining != 0 || last != (publication.StoredObject{}) {
		return bad()
	}
	h.TaskID = m.id(0)
	h.Deadline = time.Now().Add(mixedTaskWindow).UnixNano()
	h.Phase, h.Status = "Describe", "PENDING"
	if _, err = s.change(ctx, claimed, h); err != nil {
		return DurableTask{}, err
	}
	return s.mixedTask(ctx, h, h.TaskID)
}
func (s DurableStore) mixedTask(ctx context.Context, h durableInventoryHead, id string) (DurableTask, error) {
	m := h.MixedDescribe
	if ctx == nil || ctx.Err() != nil || h.Phase == "Sealing" || id != "" && id != h.TaskID {
		return DurableTask{}, ErrDurableInventory
	}
	t := DurableTask{Schema: "lsp-trace.durable-inventory-task.v1", RunID: h.RunID, TaskID: h.TaskID, Phase: h.Phase, Status: h.Status, Sequence: m.Cursor + 1, Used: h.Used, Work: h.Work, Packets: h.Packets, Actor: "CALLER_SUPPLIED", Role: "interpreter", Completeness: "UNKNOWN", DeadlineUnixNano: h.Deadline}
	if m.Cursor < 2 {
		if h.Status == "CLAIMED" {
			t.Status = "UNCERTAIN_SPENT"
		} else if time.Now().UnixNano() >= h.Deadline {
			t.Status = "EXPIRED"
		}
		r := m.Items[m.Cursor].Input
		t.InputSHA256 = "sha256:" + r.ID
		t.Artifacts = append(t.Artifacts, sc.DurableDescribeArtifactV1{ID: "input", Bytes: r.Bytes})
	}
	t.Contract = taskContract(t)
	delete(t.Contract.Operations, "result")
	if t.Status != "PENDING" {
		delete(t.Contract.Operations, "read")
		delete(t.Contract.Operations, "submit")
	}
	for i := 0; i < m.Cursor; i++ {
		name := fmt.Sprintf("judgment-%d", i)
		t.Artifacts = append(t.Artifacts, sc.DurableDescribeArtifactV1{ID: name, Bytes: m.Judgments[i].Bytes})
		t.Contract.Operations[name] = []string{"lsp-trace", "census", "durable", "read", h.RunID, h.TaskID, name, "0", "32768"}
	}
	t.Contract.RunByteLimit = h.Limit
	t.Contract.RunPacketLimit = 1 << 20
	t.Contract.Version = "lsp-trace.mixed-describe-contract.v2"
	t.Contract.Rules = "Verified contiguous input pages are required; verification does not prove client delivery. Invalid route or oversized frame: no claim. Correctly addressed bounded frame: claim spent before adapter validation, malformed answer leaves UNCERTAIN_SPENT. No review or publication authority."
	if t.Status != "PENDING" {
		t.Contract.Encoding = ""
		t.Contract.Example = ""
		t.Contract.ResponseSchema = "No submission."
		if m.Cursor == 2 && m.VerifiedFrontier {
			c, err := s.ownedConfig(h)
			if err != nil {
				return DurableTask{}, err
			}
			if c.AcquisitionLimits != nil && c.AcquisitionLimits.CallerGrouping {
				if !m.GroupClaim {
					t.Contract.Operations["propose"] = []string{"lsp-trace", "census", "durable", "propose", h.RunID, h.TaskID}
					t.Contract.ResponseSchema = "Initial NativeDecisionV3, affected=[], members from reopened judgment Item.Evidence.ID; actor CALLER_SUPPLIED. Proposal only. The exact advertised proposer claims its allowance before reading stdin; a wrong body predecessor or invalid body leaves the claim spent without a proposal."
					b, _ := json.Marshal(cat.NativeDecisionV3{Predecessor: m.groupRevision(), Actor: t.Actor, Reason: "membership unresolved", Affected: []string{}, Groups: []cat.NativeGroupV3{}})
					t.Contract.Example = string(b)
				} else if m.Proposal != nil {
					t.Status = "PROPOSAL_RETAINED"
					if c.AcquisitionLimits.CallerReview {
						rev := "sha256:" + m.Proposal.ID
						t.Role = "reviewer"
						t.Actor = "CALLER_SUPPLIED_REVIEW"
						t.Contract.Rules = "Caller-supplied review step only; no authenticated identity, acceptance or publication. Exact addressed review claims its allowance before reading the bounded response."
						if c.AcquisitionLimits.LocalInventory {
							t.Contract.Rules = "Caller-supplied review, not authenticated identity or acceptance. Finishing review saves the private local provisional inventory. Exact addressed review claims its allowance before reading stdin."
						}
						if m.LocalClaim != (m.ReviewClaim && c.AcquisitionLimits.LocalInventory) {
							return DurableTask{}, ErrDurableInventory
						}
						if !m.ReviewClaim {
							t.Contract.Operations["review"] = []string{"lsp-trace", "census", "durable", "review", h.RunID, h.TaskID, rev}
							t.Contract.ResponseSchema = "Full replacement NativeDecisionV3; predecessor is argv revision, actor CALLER_SUPPLIED_REVIEW. affected lists exactly changed or removed proposal groups; members use same eligible Evidence.ID values. Up to 65536 bytes."
						} else {
							t.Status = h.Status
							if m.Review != nil {
								if m.Local != nil {
									t.Contract.Operations["local-result"] = []string{"lsp-trace", "census", "durable", "local-result", h.RunID, h.TaskID, "sha256:" + m.Review.ID}
								}
								t.Contract.Operations["review-decision"] = []string{"lsp-trace", "census", "durable", "review-decision", h.RunID, h.TaskID, rev}
							}
						}
					}
					t.Contract.Operations["proposal"] = []string{"lsp-trace", "census", "durable", "proposal", h.RunID, h.TaskID}
				} else {
					t.Status = "UNCERTAIN_SPENT"
				}
			}
		}
		t.Contract.MaxSubmissionBytes = 0
		if t.Contract.Operations["review"] != nil || t.Contract.Operations["propose"] != nil {
			t.Contract.MaxSubmissionBytes = 65536
			t.Contract.Encoding = "One bounded UTF-8 NativeDecisionV3 JSON object."
		}
		t.Contract.MaxSemanticBytes = 0
		return t, nil
	}
	t.Contract.RouteHeader = fmt.Sprintf("mixed-describe.v2 %s %s %s %s", h.RunID, h.TaskID, m.Items[m.Cursor].Lead, t.InputSHA256)
	t.Contract.ResponseSchema = "Exact issued RouteHeader line followed by canonical supplied adapter v2 with COMPLETE unresolved non-consumer-relative semantic v2. Example shows all required fields in canonical order."
	t.Contract.Encoding = "UTF-8 RouteHeader + LF + compact canonical adapter JSON + LF. Entire frame <=4096 bytes; decoded adapter text <=2048 bytes."
	t.Contract.Example = t.Contract.RouteHeader + "\n" + string(dw.EncodeAdapterResultV2(describeSemanticExample))
	t.Contract.MaxSubmissionBytes = 4096
	t.Contract.MaxSemanticBytes = 2048
	return t, nil
}
func (s DurableStore) readMixed(ctx context.Context, h durableInventoryHead, old []byte, id, artifact string, at, limit int) (sc.DurableDescribePageV1, error) {
	bad := func() (sc.DurableDescribePageV1, error) { return sc.DurableDescribePageV1{}, ErrDurableInventory }
	m := h.MixedDescribe
	t, e := s.mixedTask(ctx, h, id)
	if e != nil || id != h.TaskID {
		return bad()
	}
	i := m.Cursor
	prefix := "inventory-input-"
	if artifact == "input" {
		if !m.VerifiedFrontier && i < 2 {
			m.Forward[i] = 0
			m.VerifiedFrontier = true
		} // require fresh verification, never reprice old reads
		if t.Status != "PENDING" || at > m.Forward[i] {
			return bad()
		}
	} else {
		i = -1
		for j := 0; j < m.Cursor; j++ {
			if artifact == fmt.Sprintf("judgment-%d", j) {
				i = j + 2
			}
		}
		if i < 0 {
			return bad()
		}
		prefix = "inventory-caller-judgment-"
	}
	r := m.ref(i)
	cost, n, e := durablePageQuote(r.Bytes, at, limit)
	if e != nil || !mixedDebit(&h, cost) {
		return bad()
	}
	m.Pages[i]++
	m.BytesRead[i] += uint64(n)
	if i < 2 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithDeadline(ctx, time.Unix(0, h.Deadline))
		defer cancel()
	}
	reserved, e := s.change(ctx, old, h)
	if e != nil {
		return bad()
	}
	read := func() ([]byte, error) {
		raw, err := publication.ReadObject(s.Root, prefix, r)
		if err != nil {
			return nil, err
		}
		return bytes.Clone(raw[at : at+n]), nil
	}
	live := func() bool { return ctx.Err() == nil && (i >= 2 || time.Now().UnixNano() < h.Deadline) }
	data, e := finishReservedMixedRead(read, live, func() error {
		if i < 2 && at+n > m.Forward[i] {
			m.Forward[i] = at + n
			_, err := s.change(ctx, reserved, h)
			return err
		}
		return nil
	})
	if e != nil {
		return bad()
	}
	return sc.DurableDescribePageV1{RunID: h.RunID, TaskID: id, ArtifactID: artifact, Offset: at, Total: r.Bytes, Data: data}, nil
}

// The reservation already exists. Verification can record progress, never a
// second debit or client delivery. A late return cannot expose page bytes.
func finishReservedMixedRead(read func() ([]byte, error), live func() bool, verified func() error) ([]byte, error) {
	data, e := read()
	if e != nil || !live() {
		return nil, ErrDurableInventory
	}
	if e = verified(); e != nil || !live() {
		return nil, ErrDurableInventory
	}
	return data, nil
}
func (s DurableStore) submitMixed(ctx context.Context, h durableInventoryHead, old []byte, id, role string, answer []byte) (DurableTask, error) {
	bad := func() (DurableTask, error) { return DurableTask{}, ErrDurableInventory }
	m := h.MixedDescribe
	t, e := s.mixedTask(ctx, h, id)
	if e != nil || id != h.TaskID || t.Status != "PENDING" || role != t.Role || !m.VerifiedFrontier || m.Forward[m.Cursor] != m.Items[m.Cursor].Input.Bytes || len(answer) > t.Contract.MaxSubmissionBytes || !bytes.HasPrefix(answer, []byte(t.Contract.RouteHeader+"\n")) || !mixedDebit(&h, mixedSubmitCost) {
		return bad()
	}
	ctx, cancel := context.WithDeadline(ctx, time.Unix(0, h.Deadline))
	defer cancel()
	h.Status = "CLAIMED"
	claim, e := s.change(ctx, old, h)
	if e != nil {
		return bad()
	}
	candidate, e := dw.ParseSuppliedTerminalResponse(answer[len(t.Contract.RouteHeader)+1:], ordinaryInputPolicy().ResponseLimits)
	if e != nil {
		return bad()
	}
	v := candidate.Semantic()
	if v.Verdict != "COMPLETE" || v.ConsumerNeed.Status != "UNRESOLVED" || v.ConsumerNeed.Value != "" || v.ProvidedBehavior.ConsumerRelative {
		return bad()
	}
	x := m.Items[m.Cursor]
	raw, e := json.Marshal(struct {
		Schema, RunID, TaskID, Origin, Execution string
		Item                                     mixedDescribeItem
		Judgment                                 json.RawMessage
		AdapterSHA256, VerifiedRouteHeader       string
		Authority                                int
		Accepted                                 bool
	}{"lsp-trace.ordinary-caller-judgment.v2", h.RunID, id, dw.SuppliedTerminalResponseOnly, dw.NoProcessOrHostExecutionVerified, x, candidate.CanonicalSemantic(), candidate.RawAdapterDigest(), t.Contract.RouteHeader, 0, false})
	if e != nil || len(raw) > 16384 {
		return bad()
	}
	ref, e := publication.StoreObject(s.Root, "inventory-caller-judgment-", raw)
	if e != nil {
		return bad()
	}
	check, e := publication.ReadObject(s.Root, "inventory-caller-judgment-", ref)
	if e != nil || !bytes.Equal(check, raw) {
		return bad()
	}
	m.Judgments[m.Cursor] = ref
	m.Cursor++
	h.TaskID = m.id(m.Cursor)
	if m.Cursor == 2 {
		h.Phase, h.Status, h.Deadline = "AwaitingReview", "JUDGMENTS_RETAINED", 0
	} else {
		h.Status = "PENDING"
		h.Deadline = time.Now().Add(mixedTaskWindow).UnixNano()
	}
	if _, e = s.change(ctx, claim, h); e != nil {
		return bad()
	}
	return s.mixedTask(ctx, h, h.TaskID)
}
