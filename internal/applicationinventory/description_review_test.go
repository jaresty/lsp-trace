//go:build darwin || linux

package applicationinventory

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	dw "lsp-trace/internal/describeworker"
	sc "lsp-trace/internal/inventorysuccessor/sourcecontinuation"
	cat "lsp-trace/internal/provisionalfeaturecatalog"
	"lsp-trace/internal/publication"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)

// Scripted judgments over controlled fixtures qualify mechanics, not semantics.
func TestDescriptionReviewApprovalBarrier(t *testing.T) {
	var config RetainedWorkspacePreparationConfig
	if !reflect.ValueOf(&config).Elem().FieldByName("DescriptionReview").IsValid() {
		t.Fatal("P3 exact-candidate opt-in is unavailable")
	}
	seal, group, config := referenceV3SmallInputs(t)
	reflect.ValueOf(&config).Elem().FieldByName("DescriptionReview").SetString("exact-candidate-v1")
	ctx := v4Context(t)
	s := ownedTestStore(t)
	start, err := s.StartRetainedWorkspaceReferenceCandidateV4(ctx, seal, group, config)
	if err != nil {
		t.Fatal(err)
	}
	work, err := s.Work(ctx, start.Task.RunID)
	if err != nil {
		t.Fatal(err)
	}
	api, ok := any(s).(interface {
		SubmitRecordSemantic(context.Context, string, RecordBinding, []byte) (DurableTask, error)
	})
	if !ok {
		t.Fatal("P2 raw semantic ingress is unavailable")
	}
	raw := []byte("{\n" + describeSemanticExample[1:])
	task, err := api.SubmitRecordSemantic(ctx, start.Task.TaskID, work.Records[1].Binding, raw)
	if err != nil {
		t.Fatal(err)
	}
	if task.Phase != "DescriptionReview" || task.Role != "reviewer" {
		t.Fatal("P3 author advanced without review")
	}
	pending, err := s.Work(ctx, task.RunID)
	if err != nil {
		t.Fatal(err)
	}
	if pending.Records[1].Status != "AWAITING_REVIEW" || pending.Records[1].Description != nil {
		t.Fatal("P3 candidate completed early")
	}
	for _, r := range pending.Records {
		if _, ok := r.Operations["record_answer"]; ok {
			t.Fatal("P3 authoring advertised during review")
		}
	}
	h, _, err := s.head(task.RunID)
	if err != nil {
		t.Fatal(err)
	}
	state, err := s.recordSnapshot(ctx, h)
	if err != nil {
		t.Fatal(err)
	}
	if len(state.Completed) != 0 || state.Base.Valid() {
		t.Fatal("P3 base or completion exists before approval")
	}
	// Generic author submission must not bypass the semantic candidate ingress.
	if _, err = s.Submit(ctx, task.RunID, start.Task.TaskID, "interpreter", recordAnswer()); err == nil {
		t.Fatal("P5 stale author accepted")
	}
	packet := make([]byte, 0)
	for off := 0; off < h.Input.Bytes; {
		page, err := s.Read(ctx, task.RunID, task.TaskID, "input", off, 32768)
		if err != nil {
			t.Fatal(err)
		}
		packet = append(packet, page.Data...)
		off += len(page.Data)
	}
	var candidate struct {
		ID      string
		Binding RecordBinding
		Raw     struct {
			ID    string
			Bytes int
		}
	}
	if err = json.Unmarshal(packet, &candidate); err != nil || candidate.ID == "" {
		t.Fatal("P2 review descriptor", err)
	}
	decision, _ := json.Marshal(map[string]any{"CandidateID": candidate.ID, "Binding": candidate.Binding, "SHA256": "sha256:" + candidate.Raw.ID, "Bytes": candidate.Raw.Bytes, "Reviewer": task.Actor, "Decision": "APPROVE", "Reason": "scripted fixture approval"})
	next, err := s.Submit(ctx, task.RunID, task.TaskID, "reviewer", decision)
	if err != nil {
		t.Fatal(err)
	}
	if next.Phase != "Describe" || next.TaskID == task.TaskID {
		t.Fatal("P3 approval successor")
	}
	done, err := s.Work(ctx, task.RunID)
	if err != nil || done.Records[1].Status != "COMPLETED" || done.Records[0].Status != "PENDING" {
		t.Fatal("P3 approval did not complete exactly one record", err)
	}
	if _, err = s.Submit(ctx, task.RunID, task.TaskID, "reviewer", decision); err == nil {
		t.Fatal("P5 duplicate approval accepted")
	}
	t.Log("P3 approval barrier and single completion PASS")
}

// Seed only the review-transition precondition with the existing synthetic
// record fixture. This does not qualify fresh V4 authoring/source transport.
func descriptionReviewTransitionFixture(t *testing.T, semantic ...[]byte) (DurableStore, DurableTask, []byte) {
	t.Helper()
	return descriptionReviewBodyFixture(t, "", semantic...)
}
func descriptionReviewBodyFixture(t *testing.T, body string, semantic ...[]byte) (DurableStore, DurableTask, []byte) {
	t.Helper()
	s, task := recordBodyFixture(t, 1, body)
	ctx := v4Context(t)
	h, old, err := s.head(task.RunID)
	if err != nil {
		t.Fatal(err)
	}
	v, err := s.recordSnapshot(ctx, h)
	if err != nil {
		t.Fatal(err)
	}
	b, err := cat.NewObservationalCallerBudgetV3(time.Now().Add(30*time.Second), h.Used)
	if err != nil {
		t.Fatal(err)
	}
	answer := recordAnswer()
	if len(semantic) == 1 {
		answer = dw.EncodeAdapterResultV2(string(semantic[0]))
		h.Completion.PortableDiscovery = true
	}
	d, err := sc.CompleteInventoryEvidence(ctx, s.Root, h.Input, h.RunID, v.Report.Census[0].ID, v.Interpreter, time.Now().Add(30*time.Second), b, answer)
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := d.Bytes(ctx)
	if err != nil {
		t.Fatal(err)
	}
	description, err := publication.StoreObject(s.Root, "inventory-description-", encoded)
	if err != nil {
		t.Fatal(err)
	}
	h.DescriptionReview = DescriptionReviewExactCandidateV1
	v.DescriptionReview = h.DescriptionReview
	h.RetainedDescribeRevision = initialRetainedDescribeV4()
	var adapter struct{ Text string }
	if err = json.Unmarshal(answer, &adapter); err != nil {
		t.Fatal(err)
	}
	raw := []byte("{\n" + adapter.Text[1:])
	if len(semantic) == 1 {
		raw = append([]byte(nil), semantic[0]...)
	}
	if err = s.prepareDescriptionCandidate(ctx, &h, &v, recordBinding(v, 0), description, raw); err != nil {
		t.Fatal(err)
	}
	h.Completion.StagedDescribe = false
	h.CompletionCursor = 1
	if err = s.issueNext(&h, v); err != nil {
		t.Fatal(err)
	}
	if err = s.buildDelivery(ctx, &h, b); err != nil {
		t.Fatal(err)
	}
	h.State, err = s.saveState(ctx, v, b)
	if err != nil {
		t.Fatal(err)
	}
	h.Acceptance = "inventory-accepted-" + h.RunID + "-" + h.TaskID
	if _, err = s.change(ctx, old, h); err != nil {
		t.Fatal(err)
	}
	if err = publication.PublishTimedCompletion(ctx, s.Root, h.Acceptance, inventoryAcceptance(h), time.Unix(0, h.AcceptanceDeadline)); err != nil {
		t.Fatal(err)
	}
	task, err = s.Task(ctx, h.RunID, h.TaskID)
	if err != nil {
		t.Fatal(err)
	}
	return s, task, raw
}
func reviewDecisionFor(t DurableTask, verdict string) DescriptionReviewDecision {
	c := t.DescriptionCandidate
	return DescriptionReviewDecision{CandidateID: c.ID, Binding: c.Binding, SHA256: "sha256:" + c.Raw.ID, Bytes: c.Raw.Bytes, Reviewer: t.Actor, Decision: verdict, Reason: "scripted fixture judgment; not semantic qualification"}
}
func TestDescriptionReviewTransition(t *testing.T) {
	for _, verdict := range []string{"APPROVE", "REJECT"} {
		t.Run(verdict, func(t *testing.T) {
			s, task, raw := descriptionReviewTransitionFixture(t)
			ctx := v4Context(t)
			page, err := s.Read(ctx, task.RunID, task.TaskID, "candidate", 0, 32768)
			if err != nil || !bytes.Equal(page.Data, raw) || cat.NativeDigestV3(page.Data) != "sha256:"+task.DescriptionCandidate.Raw.ID {
				t.Fatal("P2 exact bytes/digest", err)
			}
			h, _, err := s.head(task.RunID)
			if err != nil {
				t.Fatal(err)
			}
			v, err := s.recordSnapshot(ctx, h)
			if err != nil || len(v.Completed) != 0 || v.Base.Valid() {
				t.Fatal("P3 pending barrier", err)
			}
			for _, policy := range []string{"", "unknown"} {
				bad := h
				bad.DescriptionReview = policy
				if s.accepted(bad) == nil {
					t.Fatal("P1 stripped/substituted policy accepted")
				}
			}
			decision := reviewDecisionFor(task, verdict)
			encoded, _ := json.Marshal(decision)
			next, err := s.Submit(ctx, task.RunID, task.TaskID, "reviewer", encoded)
			if err != nil {
				t.Fatal(err)
			}
			h, _, err = s.head(task.RunID)
			if err != nil {
				t.Fatal(err)
			}
			v, err = s.recordSnapshot(ctx, h)
			if err != nil {
				t.Fatal(err)
			}
			if len(v.DescriptionHistory) != 1 || v.DescriptionCandidate != nil || next.TaskID == task.TaskID {
				t.Fatal("P4 decision history/fresh task")
			}
			if verdict == "APPROVE" {
				if next.Phase != "GroupDecision" || len(v.Completed) != 1 || !v.Base.Valid() {
					t.Fatal("P3 approval completion")
				}
			} else {
				if next.Phase != "Describe" || len(v.Completed) != 0 || v.Base.Valid() || v.DescriptionFeedback == nil {
					t.Fatal("P4 rejection revision")
				}
				if _, err = s.SubmitRecord(ctx, next.TaskID, decision.Binding, recordAnswer()); err == nil {
					t.Fatal("P3 adapter bypass")
				}
				if _, err = s.Submit(ctx, next.RunID, next.TaskID, "interpreter", recordAnswer()); err == nil {
					t.Fatal("P3 generic bypass")
				}
				status, err := s.Task(ctx, next.RunID, next.TaskID)
				if err != nil || status.Status != "PENDING" {
					t.Fatal("P3 bypass refusal spent author", err)
				}
				revisedH, revisedV := h, v
				if err = s.prepareDescriptionCandidate(ctx, &revisedH, &revisedV, decision.Binding, task.DescriptionCandidate.Description, raw); err != nil {
					t.Fatal(err)
				}
				if revisedH.DescriptionCandidate.ID == task.DescriptionCandidate.ID || revisedH.DescriptionCandidate.Raw != task.DescriptionCandidate.Raw {
					t.Fatal("P4 identical bytes reused candidate identity")
				}
				if _, err = decodeDescriptionReview(encoded, *revisedH.DescriptionCandidate, task.Actor); err == nil {
					t.Fatal("P4 old decision accepted for revision")
				}
			}
			if _, err = s.Submit(ctx, task.RunID, task.TaskID, "reviewer", encoded); err == nil {
				t.Fatal("P5 stale decision")
			}
			root, err := publication.OpenRoot(s.Directory)
			if err != nil {
				t.Fatal(err)
			}
			defer root.Close()
			reopened, err := (DurableStore{Root: root, Directory: s.Directory}).Task(ctx, task.RunID, next.TaskID)
			if err != nil || reopened.TaskID != next.TaskID || reopened.Authority != 0 || reopened.Accepted || reopened.Completeness != "UNKNOWN" {
				t.Fatal("P6 reopen/authority", err)
			}
		})
	}
}
func TestDescriptionReviewRepairClaimContract(t *testing.T) {
	s, task, _ := descriptionReviewTransitionFixture(t)
	if strings.Contains(task.Contract.Rules, "Complete malformed or oversized responses consume the claim") || !strings.Contains(task.Contract.Rules, "preclaim") || !strings.Contains(task.Contract.Rules, "observe current_task") {
		t.Error("P4 review instructions misstate preclaim refusal")
	}
	before, err := s.Task(context.Background(), task.RunID, task.TaskID)
	if err != nil {
		t.Fatal(err)
	}
	for _, raw := range [][]byte{[]byte("null"), bytes.Repeat([]byte(" "), 65537)} {
		if _, err = s.Submit(context.Background(), task.RunID, task.TaskID, "reviewer", raw); err == nil {
			t.Fatal("P4 malformed/oversized review accepted")
		}
		after, err := s.Task(context.Background(), task.RunID, task.TaskID)
		if err != nil || after.Status != "PENDING" || after.Packets != before.Packets || after.Used != before.Used || after.TaskID != before.TaskID {
			t.Fatal("P4 preclaim refusal progressed", err)
		}
	}
	legacy := taskContract(DurableTask{Phase: "Describe"})
	if !strings.Contains(legacy.Rules, "Complete malformed or oversized responses consume the claim") {
		t.Fatal("P4 legacy claim wording changed")
	}
}

func TestDescriptionReviewRepairRawLimit(t *testing.T) {
	for _, extra := range []int{0, 1} {
		t.Run(fmt.Sprint(extra), func(t *testing.T) {
			seal, group, config := referenceV3SmallInputs(t)
			config.DescriptionReview = DescriptionReviewExactCandidateV1
			s := ownedTestStore(t)
			ctx := v4Context(t)
			start, err := s.StartRetainedWorkspaceReferenceCandidateV4(ctx, seal, group, config)
			if err != nil {
				t.Fatal(err)
			}
			work, err := s.Work(ctx, start.Task.RunID)
			if err != nil {
				t.Fatal(err)
			}
			limit := start.Task.Contract.MaxSemanticBytes
			raw := []byte("{" + strings.Repeat(" ", limit-len(describeSemanticExample)+extra) + describeSemanticExample[1:])
			next, err := s.SubmitRecordSemantic(ctx, start.Task.TaskID, work.Records[1].Binding, raw)
			if extra == 0 {
				if err != nil || next.Phase != "DescriptionReview" || next.DescriptionCandidate.Raw.Bytes != limit {
					t.Fatal("P1 exact raw cap refused", err)
				}
			} else {
				if err == nil {
					t.Fatal("P1 raw cap relaxed by canonicalization")
				}
				after, err := s.Task(ctx, start.Task.RunID, start.Task.TaskID)
				if err != nil || after.Status != "UNCERTAIN_SPENT" {
					t.Fatal("P1 oversized author claim behavior changed", err)
				}
			}
		})
	}
}

func TestDescriptionReviewRepairRejectedRead(t *testing.T) {
	s, review, raw := descriptionReviewTransitionFixture(t)
	ctx := v4Context(t)
	decision, _ := json.Marshal(reviewDecisionFor(review, "REJECT"))
	author, err := s.Submit(ctx, review.RunID, review.TaskID, "reviewer", decision)
	if err != nil {
		t.Fatal(err)
	}
	binding := review.DescriptionCandidate.Binding
	before, err := s.Task(ctx, author.RunID, author.TaskID)
	if err != nil {
		t.Fatal(err)
	}
	page, err := s.RecordRead(ctx, author.TaskID, binding, "rejected-candidate", 0, 5)
	if err != nil || !bytes.Equal(page.Data, raw[:5]) || page.Next != 5 || page.Total != len(raw) {
		t.Fatal("P3 bounded rejected read", err)
	}
	after, err := s.Task(ctx, author.RunID, author.TaskID)
	if err != nil || after.Packets <= before.Packets || after.Used <= before.Used || after.DeadlineUnixNano != before.DeadlineUnixNano || after.TaskID != before.TaskID {
		t.Fatal("P3 read accounting/lease", err)
	}
	h, _, err := s.head(author.RunID)
	if err != nil {
		t.Fatal(err)
	}
	v, err := s.recordSnapshot(ctx, h)
	if err != nil {
		t.Fatal(err)
	}
	original := v.DescriptionFeedback[0]
	v.DescriptionFeedback[0].CandidateID = strings.Repeat("f", 64)
	if _, _, err = s.checkedRejectedCandidate(ctx, h, v, binding, nil); err == nil {
		t.Fatal("P3 unchecked feedback identity")
	}
	v.DescriptionFeedback[0] = original
	v.DescriptionHistory[len(v.DescriptionHistory)-1].Result = "APPROVE"
	if _, _, err = s.checkedRejectedCandidate(ctx, h, v, binding, nil); err == nil {
		t.Fatal("P3 obsolete rejection accepted")
	}
	// A competing accounted read changes the exact predecessor. No silent CAS rebase.
	called := false
	_, err = s.recordReadReference(ctx, author.TaskID, binding, "rejected-candidate", 0, 5, func(string) {
		called = true
		if _, e := s.RecordRead(ctx, author.TaskID, binding, "rejected-candidate", 0, 5); e != nil {
			t.Fatal(e)
		}
	})
	if !called || err == nil {
		t.Fatal("P3 rejected read silently rebased")
	}
}

func TestDescriptionReviewRepairLegacyUTF8(t *testing.T) {
	s, task := recordFixture(t, 1)
	ctx := v4Context(t)
	work, err := s.Work(ctx, task.RunID)
	if err != nil {
		t.Fatal(err)
	}
	wire, _ := json.Marshal(work)
	if bytes.Contains(wire, []byte("RejectedCandidate")) || bytes.Contains(wire, []byte("RevisionFeedback")) {
		t.Fatal("P5 legacy optional fields emitted")
	}
	if _, err = s.RecordRead(ctx, task.TaskID, work.Records[0].Binding, "rejected-candidate", 0, 1); err == nil {
		t.Fatal("P5 legacy rejected-candidate read accepted")
	}
	after, err := s.Task(ctx, task.RunID, task.TaskID)
	if err != nil || after.Packets != task.Packets || after.Used != task.Used {
		t.Fatal("P5 legacy invalid read changed accounting", err)
	}
	var adapter struct{ Text string }
	if json.Unmarshal(recordAnswer(), &adapter) != nil {
		t.Fatal("fixture adapter")
	}
	raw := bytes.Replace([]byte(adapter.Text), []byte(`"target_role":"`), append([]byte(`"target_role":"`), 0xff), 1)
	next, err := s.SubmitRecordSemantic(ctx, task.TaskID, work.Records[0].Binding, raw)
	if err != nil || next.Phase != "GroupDecision" {
		t.Fatal("P2 legacy parser behavior changed", err)
	}
}

func TestDescriptionReviewRepairOriginalUTF8(t *testing.T) {
	seal, group, config := referenceV3SmallInputs(t)
	config.DescriptionReview = DescriptionReviewExactCandidateV1
	s := ownedTestStore(t)
	ctx := v4Context(t)
	start, err := s.StartRetainedWorkspaceReferenceCandidateV4(ctx, seal, group, config)
	if err != nil {
		t.Fatal(err)
	}
	work, err := s.Work(ctx, start.Task.RunID)
	if err != nil {
		t.Fatal(err)
	}
	// Encoding correctness only: a malformed UTF-8 scalar must not be replaced.
	raw := bytes.Replace([]byte(describeSemanticExample), []byte("performs"), []byte{0xff}, 1)
	if _, err = s.SubmitRecordSemantic(ctx, start.Task.TaskID, work.Records[1].Binding, raw); err == nil {
		t.Fatal("P2 original invalid UTF-8 normalized and accepted")
	}
	after, err := s.Task(ctx, start.Task.RunID, start.Task.TaskID)
	if err != nil || after.Status != "PENDING" || after.Packets != start.Task.Packets {
		t.Fatal("P2 UTF-8 refusal changed claim", err)
	}
}

func TestDescriptionReviewDecisionGuards(t *testing.T) {
	s, task, _ := descriptionReviewTransitionFixture(t)
	ctx := v4Context(t)
	good := reviewDecisionFor(task, "APPROVE")
	for _, field := range []string{"candidate", "digest", "length", "binding", "reviewer", "verdict", "reason"} {
		t.Run(field, func(t *testing.T) {
			d := good
			switch field {
			case "candidate":
				d.CandidateID = strings.Repeat("f", 64)
			case "digest":
				d.SHA256 = "sha256:" + strings.Repeat("f", 64)
			case "length":
				d.Bytes++
			case "binding":
				d.Binding.Index++
			case "reviewer":
				d.Reviewer = "other"
			case "verdict":
				d.Decision = "EDIT"
			case "reason":
				d.Reason = " "
			}
			raw, _ := json.Marshal(d)
			if _, err := s.Submit(ctx, task.RunID, task.TaskID, "reviewer", raw); err == nil {
				t.Fatal("P3 mismatched decision accepted")
			}
		})
	}
	raw, _ := json.Marshal(good)
	for _, bad := range [][]byte{[]byte("null"), append([]byte(`{"Extra":1,`), raw[1:]...), append([]byte(`{"Reason":"duplicate",`), raw[1:]...), bytes.Replace(raw, []byte(`"Reason":"scripted fixture judgment; not semantic qualification"`), []byte(`"Reason":null`), 1)} {
		if _, err := decodeDescriptionReview(bad, *task.DescriptionCandidate, task.Actor); err == nil {
			t.Fatal("P3 open/null/duplicate decoder")
		}
	}
	if _, err := s.Submit(ctx, task.RunID, task.TaskID, "interpreter", raw); err == nil {
		t.Fatal("P3 wrong role")
	}
	h, _, err := s.head(task.RunID)
	if err != nil || h.Status != "READY" {
		t.Fatal("P5 mismatch consumed claim", err)
	}
	h.DescriptionTransitions = int(^uint(0) >> 1)
	if h.semanticCompletionShape() {
		t.Fatal("P5 transition overflow")
	}
}
func TestDescriptionReviewWholeRunReviewer(t *testing.T) {
	s, task, _ := descriptionReviewTransitionFixture(t)
	ctx := v4Context(t)
	raw, _ := json.Marshal(reviewDecisionFor(task, "APPROVE"))
	group, err := s.Submit(ctx, task.RunID, task.TaskID, "reviewer", raw)
	if err != nil || group.Phase != "GroupDecision" {
		t.Fatal("P3 final approval group barrier", err)
	}
	h, _, err := s.head(group.RunID)
	if err != nil {
		t.Fatal(err)
	}
	raw, err = s.readRecordObject(ctx, h.InputPrefix, h.Input)
	if err != nil {
		t.Fatal(err)
	}
	var catalog cat.NativeCatalogWireV3
	if json.Unmarshal(raw, &catalog) != nil {
		t.Fatal("catalog")
	}
	answer, _ := json.Marshal(cat.NativeDecisionV3{Predecessor: catalog.Revision, Actor: group.Actor, Reason: "scripted grouping; no publication", Affected: []string{}, Groups: []cat.NativeGroupV3{}})
	reviewer, err := s.Submit(ctx, group.RunID, group.TaskID, "interpreter", answer)
	if err != nil || reviewer.Phase != "Reviewer" || reviewer.Role != "reviewer" || reviewer.TaskID == task.TaskID {
		t.Fatal("P6 separate whole-run Reviewer", err)
	}
}

func TestDescriptionReviewCancellation(t *testing.T) {
	for _, boundary := range []string{"claimed", "successor-CAS"} {
		t.Run(boundary, func(t *testing.T) {
			s, task, _ := descriptionReviewTransitionFixture(t)
			raw, _ := json.Marshal(reviewDecisionFor(task, "APPROVE"))
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			reached := false
			_, err := s.submitRecordOrTask(ctx, task.RunID, task.TaskID, "reviewer", raw, nil, func(at string) {
				if at == boundary {
					reached = true
					cancel()
				}
			})
			if !reached || !errors.Is(err, context.Canceled) {
				t.Fatal("P5 cancellation boundary", reached, err)
			}
			status, err := s.Task(context.Background(), task.RunID, task.TaskID)
			if err != nil || status.Status != "UNCERTAIN_SPENT" {
				t.Fatal("P5 uncertainty lost", err)
			}
			if _, err = s.Submit(context.Background(), task.RunID, task.TaskID, "reviewer", raw); err == nil {
				t.Fatal("P5 spent replay")
			}
		})
	}
}

// TestDescriptionReviewInterleavedHistory exercises fresh native V4 authoring.
// These identifier-only fixture judgments qualify mechanics, not semantic truth.
func TestDescriptionReviewInterleavedHistory(t *testing.T) {
	seal, group, config := referenceV3SmallInputs(t)
	config.DescriptionReview = DescriptionReviewExactCandidateV1
	s := ownedTestStore(t)
	ctx := v4Context(t)
	start, err := s.StartRetainedWorkspaceReferenceCandidateV4(ctx, seal, group, config)
	if err != nil {
		t.Fatal(err)
	}
	run := start.Task.RunID
	task := start.Task
	work, err := s.Work(ctx, run)
	if err != nil || len(work.Records) < 2 {
		t.Fatalf("fixture needs two actual records: %v", err)
	}
	a, b := work.Records[1].Binding, work.Records[0].Binding
	raw := []byte("{\n" + describeSemanticExample[1:])
	changed := []byte("{\n \t" + describeSemanticExample[1:])
	type savedObject struct {
		prefix string
		ref    publication.StoredObject
		raw    []byte
	}
	var objects []savedObject
	var history []descriptionReviewHistory
	latest := map[int]DescriptionCandidate{}
	feedback := map[int]DescriptionReviewDecision{}
	completed := map[int]DescriptionCandidate{}
	packets := map[int][]byte{}
	for _, binding := range []RecordBinding{a, b} {
		p, e := s.RecordPacket(ctx, binding)
		if e != nil {
			t.Fatal(e)
		}
		packets[binding.Index] = append([]byte(nil), p.Evidence...)
	}
	snapshot := func() durableInventoryState {
		t.Helper()
		h, _, e := s.head(run)
		if e != nil {
			t.Fatal(e)
		}
		v, e := s.recordSnapshot(ctx, h)
		if e != nil {
			t.Fatal(e)
		}
		return v
	}
	saveObject := func(prefix string, ref publication.StoredObject) {
		t.Helper()
		data, e := s.readRecordObject(ctx, prefix, ref)
		if e != nil {
			t.Fatal(e)
		}
		objects = append(objects, savedObject{prefix, ref, append([]byte(nil), data...)})
	}
	check := func(label string) {
		t.Helper()
		v := snapshot()
		if !reflect.DeepEqual(v.DescriptionHistory, history) {
			t.Fatalf("P1 history changed at %s", label)
		}
		for _, obj := range objects {
			data, e := s.readRecordObject(ctx, obj.prefix, obj.ref)
			if e != nil || !bytes.Equal(data, obj.raw) {
				t.Fatalf("P1 immutable object changed at %s: %v", label, e)
			}
		}
		if len(v.Completed) != len(completed) {
			t.Fatalf("P1 premature/extra completion at %s", label)
		}
		if len(completed) < len(work.Records) && v.Base.Valid() {
			t.Fatalf("P1 premature base at %s", label)
		}
		w, e := s.Work(ctx, run)
		if e != nil {
			t.Fatalf("P1 Work %s: %v", label, e)
		}
		if w.Task.TaskID != task.TaskID || w.Task.Authority != 0 || w.Task.Accepted || w.Task.Completeness != "UNKNOWN" {
			t.Fatalf("P4 task/authority at %s", label)
		}
		for _, r := range w.Records {
			if c, ok := completed[r.Index]; ok {
				if r.Status != "COMPLETED" || r.Description == nil || *r.Description != c.Description {
					t.Fatalf("P1 selected completion at %s", label)
				}
			} else if r.Description != nil || r.Status != "PENDING" {
				t.Fatalf("P1 pending record at %s: %d %s", label, r.Index, r.Status)
			}
			c, ok := latest[r.Index]
			if ok {
				if r.RejectedCandidate == nil || *r.RejectedCandidate != c || r.RevisionFeedback == nil || *r.RevisionFeedback != feedback[r.Index] {
					t.Fatalf("P1 latest own feedback at %s record %d", label, r.Index)
				}
			} else if r.RejectedCandidate != nil || r.RevisionFeedback != nil {
				t.Fatalf("P1 unexpected feedback at %s record %d", label, r.Index)
			}
		}
		if task.Phase == "Describe" {
			for _, binding := range []RecordBinding{a, b} {
				if _, done := completed[binding.Index]; done {
					continue
				}
				p, e := s.RecordPacket(ctx, binding)
				if e != nil || p.Binding != binding || !bytes.Equal(p.Evidence, packets[binding.Index]) {
					t.Fatalf("P1 stable RecordPacket at %s: %v", label, e)
				}
			}
		}
		t.Logf("P1 checkpoint %s: history=%d completed=%d immutable_objects=%d", label, len(history), len(completed), len(objects))
	}
	author := func(binding RecordBinding, answer []byte) DurableTask {
		t.Helper()
		previous := task
		next, e := s.SubmitRecordSemantic(ctx, task.TaskID, binding, answer)
		if e != nil {
			t.Fatal(e)
		}
		if next.Phase != "DescriptionReview" || next.DescriptionCandidate == nil || next.TaskID == previous.TaskID {
			t.Fatal("P1 author review barrier")
		}
		c := *next.DescriptionCandidate
		if c.AuthorTask != previous.TaskID || c.ID != c.AuthorTask || c.Binding != binding {
			t.Fatal("P1 author identity")
		}
		h, _, e := s.head(run)
		if e != nil {
			t.Fatal(e)
		}
		saveObject(descriptionCandidatePrefix, h.Input)
		saveObject(descriptionRawPrefix, c.Raw)
		page, e := s.Read(ctx, run, next.TaskID, "candidate", 0, 32768)
		if e != nil || !bytes.Equal(page.Data, answer) {
			t.Fatalf("P1 raw exactness: %v", e)
		}
		v := snapshot()
		if len(v.Completed) != len(completed) || v.Base.Valid() || !reflect.DeepEqual(v.DescriptionHistory, history) {
			t.Fatal("P1 author completed early or changed history")
		}
		task = next
		return next
	}
	decide := func(review DurableTask, verdict, reason string) []byte {
		t.Helper()
		d := reviewDecisionFor(review, verdict)
		d.Reason = reason
		encoded, e := json.Marshal(d)
		if e != nil {
			t.Fatal(e)
		}
		next, e := s.Submit(ctx, run, task.TaskID, "reviewer", encoded)
		if e != nil {
			t.Fatal(e)
		}
		v := snapshot()
		if len(v.DescriptionHistory) != len(history)+1 || !reflect.DeepEqual(v.DescriptionHistory[:len(history)], history) && len(history) != 0 {
			t.Fatal("P1 history prefix changed")
		}
		item := v.DescriptionHistory[len(history)]
		if item.Result != verdict {
			t.Fatal("P1 history verdict")
		}
		saveObject(descriptionDecisionPrefix, item.Decision)
		history = append(history, item)
		c := *review.DescriptionCandidate
		if verdict == "REJECT" {
			latest[c.Binding.Index] = c
			feedback[c.Binding.Index] = d
		} else {
			completed[c.Binding.Index] = c
			delete(latest, c.Binding.Index)
			delete(feedback, c.Binding.Index)
		}
		task = next
		check(reason)
		return encoded
	}
	// A serialized snapshot is a deep copy, not an alias of mutable slices/pointers.
	refuse := func(label string, operation func() error) {
		t.Helper()
		before, e := s.Task(ctx, run, "")
		if e != nil {
			t.Fatal(e)
		}
		stateBefore, _ := json.Marshal(snapshot())
		if operation() == nil {
			t.Fatalf("P1 %s accepted", label)
		}
		after, e := s.Task(ctx, run, "")
		stateAfter, _ := json.Marshal(snapshot())
		if e != nil || !reflect.DeepEqual(before, after) || !bytes.Equal(stateBefore, stateAfter) {
			t.Fatalf("P1 %s changed task/history/completion/candidate: %v", label, e)
		}
		t.Logf("P1 refusal %s preserved task/history/completion/candidate", label)
	}
	first := author(a, raw)
	firstDecision := decide(first, "REJECT", "A1 needs revision")
	second := author(b, raw)
	decide(second, "REJECT", "B1 distinct feedback")
	third := author(a, raw)
	if third.DescriptionCandidate.ID == first.DescriptionCandidate.ID || third.DescriptionCandidate.AuthorTask == first.DescriptionCandidate.AuthorTask || third.DescriptionCandidate.Raw != first.DescriptionCandidate.Raw {
		t.Fatal("P1 identical-byte fresh identity")
	}
	refuse("old candidate with current task", func() error { _, e := s.Submit(ctx, run, task.TaskID, "reviewer", firstDecision); return e })
	thirdDecision := decide(third, "REJECT", "A2 replaces only A1")
	refuse("duplicate rejection", func() error { _, e := s.Submit(ctx, run, third.TaskID, "reviewer", thirdDecision); return e })
	refuse("stale author", func() error {
		_, e := s.SubmitRecordSemantic(ctx, first.DescriptionCandidate.AuthorTask, a, changed)
		return e
	})
	check("after refusal guards")
	fourth := author(a, changed)
	if fourth.DescriptionCandidate.ID == third.DescriptionCandidate.ID || fourth.DescriptionCandidate.AuthorTask == third.DescriptionCandidate.AuthorTask || fourth.DescriptionCandidate.Raw == third.DescriptionCandidate.Raw {
		t.Fatal("P1 changed-byte fresh identity")
	}
	approval := decide(fourth, "APPROVE", "approve only latest A")
	refuse("duplicate approval", func() error { _, e := s.Submit(ctx, run, fourth.TaskID, "reviewer", approval); return e })
	fifth := author(b, changed)
	if fifth.DescriptionCandidate.ID == second.DescriptionCandidate.ID || fifth.DescriptionCandidate.Raw == second.DescriptionCandidate.Raw {
		t.Fatal("P1 B revision identity")
	}
	decide(fifth, "APPROVE", "approve only latest B")
	v := snapshot()
	if len(work.Records) == 2 {
		if task.Phase != "GroupDecision" || !v.Base.Valid() {
			t.Fatal("P1 final approval group barrier")
		}
	} else if task.Phase != "Describe" || v.Base.Valid() {
		t.Fatal("P1 remaining records must stay pending")
	}
	t.Logf("P1/P4 PASS: selected approvals=2 remaining=%d phase=%s; no publication or semantic qualification", len(work.Records)-2, task.Phase)
}

func TestDescriptionReviewConcurrent(t *testing.T) {
	s, task, _ := descriptionReviewTransitionFixture(t)
	ctx := v4Context(t)
	raw, _ := json.Marshal(reviewDecisionFor(task, "APPROVE"))
	var wg sync.WaitGroup
	results := make(chan error, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := s.Submit(ctx, task.RunID, task.TaskID, "reviewer", raw)
			results <- err
		}()
	}
	wg.Wait()
	close(results)
	success := 0
	for err := range results {
		if err == nil {
			success++
		}
	}
	if success != 1 {
		t.Fatalf("P5 expected one CAS winner, got %d", success)
	}
}
