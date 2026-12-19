//go:build darwin || linux

package applicationinventory

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"time"
	"unicode/utf8"

	dw "lsp-trace/internal/describeworker"
	sc "lsp-trace/internal/inventorysuccessor/sourcecontinuation"
	cat "lsp-trace/internal/provisionalfeaturecatalog"
	"lsp-trace/internal/publication"
)

const DescriptionReviewExactCandidateV1 = "exact-candidate-v1"
const descriptionCandidatePrefix = "inventory-description-candidate-"
const descriptionRawPrefix = "inventory-description-raw-"
const descriptionDecisionPrefix = "inventory-description-decision-"

// DescriptionCandidate binds a single author attempt, not merely equal answer
// bytes. Raw is the original semantic JSON value, never a remarshal of it.
type DescriptionCandidate struct {
	Version, ID, AuthorTask string
	Binding                 RecordBinding
	Raw, Description        publication.StoredObject
}
type descriptionReviewHistory struct {
	Candidate, Decision publication.StoredObject
	Result              string
}
type DescriptionReviewDecision struct {
	CandidateID                string
	Binding                    RecordBinding
	SHA256                     string
	Bytes                      int
	Reviewer, Decision, Reason string
}

func (h durableInventoryHead) exactDescriptionReview() bool {
	return h.DescriptionReview == DescriptionReviewExactCandidateV1
}
func (h durableInventoryHead) descriptionReviewShape() bool {
	if h.DescriptionReview == "" {
		return h.Phase != "DescriptionReview" && h.DescriptionTransitions == 0 && h.DescriptionCandidate == nil
	}
	if !h.exactDescriptionReview() || h.RetainedDescribeRevision == nil || h.RetainedDescribeRevision.Version != retainedDescribeInitialVersionV4 || !h.usesRetainedDescribeV4() || h.RecordsVersion != RecordsVersionV1 || h.DescriptionTransitions < 0 {
		return false
	}
	c := h.DescriptionCandidate
	if h.Phase != "DescriptionReview" {
		return c == nil
	}
	return c != nil && c.Version == DescriptionReviewExactCandidateV1 && validDurableID(c.ID) && c.ID == c.AuthorTask && c.Binding.valid() && c.Binding.RunID == h.RunID && c.Raw.Valid() && c.Description.Valid() && h.Role == "reviewer" && h.InputPrefix == descriptionCandidatePrefix
}

func validateDescriptionReviewState(h durableInventoryHead, v durableInventoryState) error {
	if h.DescriptionReview != v.DescriptionReview || !h.descriptionReviewShape() {
		return ErrDurableInventory
	}
	if !h.exactDescriptionReview() {
		if len(v.DescriptionHistory) != 0 || v.DescriptionCandidate != nil || v.DescriptionFeedback != nil {
			return ErrDurableInventory
		}
		return nil
	}
	if len(v.DescriptionHistory) > (int(^uint(0)>>1)-1)/2 {
		return ErrDurableInventory
	}
	transitions := 2 * len(v.DescriptionHistory)
	if v.DescriptionCandidate != nil {
		transitions++
		if h.DescriptionCandidate == nil || *h.DescriptionCandidate != *v.DescriptionCandidate {
			return ErrDurableInventory
		}
		c := v.DescriptionCandidate
		if c.Binding.Index >= len(v.Prepared) || c.Binding != recordBinding(v, c.Binding.Index) || v.Report.Dispositions[c.Binding.Index].Status != "PREPARED" {
			return ErrDurableInventory
		}
	} else if h.DescriptionCandidate != nil {
		return ErrDurableInventory
	}
	if h.DescriptionTransitions != transitions {
		return ErrDurableInventory
	}
	approvals := 0
	for _, item := range v.DescriptionHistory {
		if !item.Candidate.Valid() || !item.Decision.Valid() || item.Result != "APPROVE" && item.Result != "REJECT" {
			return ErrDurableInventory
		}
		if item.Result == "APPROVE" {
			approvals++
		}
	}
	seen := make(map[int]bool, len(v.DescriptionFeedback))
	for _, d := range v.DescriptionFeedback {
		i := d.Binding.Index
		if i < 0 || i >= len(v.Prepared) || seen[i] || d.Binding != recordBinding(v, i) || d.Decision != "REJECT" || v.Report.Dispositions[i].Status != "PREPARED" {
			return ErrDurableInventory
		}
		seen[i] = true
	}
	if approvals != len(v.Completed) {
		return ErrDurableInventory
	}
	return nil
}

// SubmitRecordSemantic is the raw-preserving owner ingress. Legacy owners retain
// their canonical adapter behavior. Direct adapter Submit/SubmitRecord is refused
// for opted-in authors because adapter text cannot prove original value bytes.
func (s DurableStore) SubmitRecordSemantic(ctx context.Context, task string, binding RecordBinding, raw []byte) (DurableTask, error) {
	_, canonical, err := dw.ParseSemanticResponseV2(raw)
	if err != nil {
		return DurableTask{}, err
	}
	return s.submitRecordOrTask(ctx, binding.RunID, task, "interpreter", dw.EncodeAdapterResultV2(string(canonical)), &binding, nil, raw)
}

func decodeDescriptionReview(raw []byte, c DescriptionCandidate, reviewer string) (DescriptionReviewDecision, error) {
	var d DescriptionReviewDecision
	if len(raw) > 65536 || !utf8.Valid(raw) || cat.DecodeNativeV3(raw, &d) != nil || d.CandidateID != c.ID || d.Binding != c.Binding || d.SHA256 != "sha256:"+c.Raw.ID || d.Bytes != c.Raw.Bytes || d.Reviewer != reviewer || d.Decision != "APPROVE" && d.Decision != "REJECT" || strings.TrimSpace(d.Reason) == "" || len(d.Reason) > 4096 {
		return d, ErrDurableInventory
	}
	// Explicit nulls and case-folded aliases are not part of the closed contract.
	var fields map[string]json.RawMessage
	if json.Unmarshal(raw, &fields) != nil || len(fields) != 7 {
		return d, ErrDurableInventory
	}
	for _, name := range []string{"CandidateID", "Binding", "SHA256", "Bytes", "Reviewer", "Decision", "Reason"} {
		if len(fields[name]) == 0 || bytes.Equal(bytes.TrimSpace(fields[name]), []byte("null")) {
			return d, ErrDurableInventory
		}
	}
	var bindingFields map[string]json.RawMessage
	if json.Unmarshal(fields["Binding"], &bindingFields) != nil || len(bindingFields) != 6 {
		return d, ErrDurableInventory
	}
	for _, name := range []string{"Version", "RunID", "Index", "LeadID", "SHA256", "Bytes"} {
		if len(bindingFields[name]) == 0 || bytes.Equal(bytes.TrimSpace(bindingFields[name]), []byte("null")) {
			return d, ErrDurableInventory
		}
	}
	return d, nil
}

func clearDescriptionFeedback(v *durableInventoryState, index int) {
	for i, d := range v.DescriptionFeedback {
		if d.Binding.Index == index {
			v.DescriptionFeedback = append(v.DescriptionFeedback[:i], v.DescriptionFeedback[i+1:]...)
			return
		}
	}
}

func (s DurableStore) prepareDescriptionCandidate(ctx context.Context, h *durableInventoryHead, v *durableInventoryState, binding RecordBinding, description publication.StoredObject, raw []byte) error {
	if h.DescriptionTransitions == int(^uint(0)>>1) || len(raw) == 0 || len(raw) > h.Completion.Limits.MaxSemanticBytes || !json.Valid(raw) {
		return ErrDurableInventory
	}
	ref, err := publication.StoreObject(s.Root, descriptionRawPrefix, raw)
	if err != nil {
		return err
	}
	c := &DescriptionCandidate{Version: DescriptionReviewExactCandidateV1, ID: h.TaskID, AuthorTask: h.TaskID, Binding: binding, Raw: ref, Description: description}
	h.DescriptionCandidate = c
	v.DescriptionCandidate = c
	clearDescriptionFeedback(v, binding.Index)
	h.DescriptionTransitions++
	h.Phase = "DescriptionReview"
	return nil
}

func (s DurableStore) applyDescriptionReview(ctx context.Context, h *durableInventoryHead, v *durableInventoryState, answer []byte, b *sc.CallerBudgetV3) error {
	if !h.exactDescriptionReview() || h.DescriptionCandidate == nil || h.DescriptionTransitions == int(^uint(0)>>1) {
		return ErrDurableInventory
	}
	c := *h.DescriptionCandidate
	for _, ref := range []publication.StoredObject{h.Input, c.Raw, c.Description} {
		if uint64(ref.Bytes) > (^uint64(0)-32768)/8 || b.Reserve(ctx, uint64(ref.Bytes)*8+32768) != nil {
			return ErrDurableInventory
		}
	}
	descriptor, err := s.readRecordObject(ctx, descriptionCandidatePrefix, h.Input)
	var stored DescriptionCandidate
	if err != nil || strictInventory(descriptor, &stored) != nil || stored != c {
		return ErrDurableInventory
	}
	if _, err = s.readRecordObject(ctx, descriptionRawPrefix, c.Raw); err != nil {
		return err
	}
	if _, err = sc.ReopenInventoryDescriptionForRunV1(ctx, s.Root, c.Description, b, h.RunID, c.Binding.LeadID); err != nil {
		return err
	}
	d, err := decodeDescriptionReview(answer, c, v.Reviewer)
	if err != nil {
		return err
	}
	raw, err := json.Marshal(d)
	if err != nil {
		return err
	}
	decision, err := publication.StoreObject(s.Root, descriptionDecisionPrefix, raw)
	if err != nil {
		return err
	}
	v.DescriptionHistory = append(v.DescriptionHistory, descriptionReviewHistory{h.Input, decision, d.Decision})
	h.DescriptionTransitions++
	h.DescriptionCandidate = nil
	v.DescriptionCandidate = nil
	h.Phase = "Describe"
	if d.Decision == "REJECT" {
		clearDescriptionFeedback(v, c.Binding.Index)
		v.DescriptionFeedback = append(v.DescriptionFeedback, d)
		return nil
	}
	insertRecordCompletion(v, c.Binding.Index, c.Description)
	recordInventoryDescription(&v.Report, c.Binding.Index)
	nextPrepared(v)
	if v.Cursor == len(v.Prepared) {
		h.Phase = "GroupDecision"
		v.Base, err = s.base(ctx, v, b)
	}
	return err
}

func (s DurableStore) readDescriptionCandidate(ctx context.Context, h durableInventoryHead, old []byte, task string, offset, limit int) (sc.DurableDescribePageV1, error) {
	var out sc.DurableDescribePageV1
	if !h.exactDescriptionReview() || h.Phase != "DescriptionReview" || h.DescriptionCandidate == nil || task != h.TaskID {
		return out, ErrDurableInventory
	}
	if ctx == nil {
		return out, ErrDurableInventory
	}
	ctx, cancel := context.WithTimeout(ctx, time.Duration(h.Window))
	defer cancel()
	ref := h.DescriptionCandidate.Raw
	quote, count, err := durablePageQuote(ref.Bytes, offset, limit)
	if err != nil {
		return out, err
	}
	if _, _, err = s.reserve(ctx, h, old, quote, false, false); err != nil {
		return out, err
	}
	raw, err := s.readRecordObject(ctx, descriptionRawPrefix, ref)
	if err != nil {
		return out, err
	}
	return sc.DurableDescribePageV1{RunID: h.RunID, TaskID: task, ArtifactID: "candidate", Offset: offset, Total: len(raw), Data: append([]byte(nil), raw[offset:offset+count]...)}, ctx.Err()
}
