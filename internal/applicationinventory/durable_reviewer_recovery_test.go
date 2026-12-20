//go:build darwin || linux

package applicationinventory

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	cat "lsp-trace/internal/provisionalfeaturecatalog"
	"lsp-trace/internal/publication"
)

func reviewerRecoveryFixture(t *testing.T, rejectedAttempts ...int) (DurableStore, ReviewerRecoveryRequest, durableInventoryHead) {
	t.Helper()
	return reviewerRecoveryBodyFixture(t, "", rejectedAttempts...)
}
func reviewerRecoveryBodyFixture(t *testing.T, body string, rejectedAttempts ...int) (DurableStore, ReviewerRecoveryRequest, durableInventoryHead) {
	t.Helper()
	text := "first\nsecond\rthird\tfourth"
	semantic, _ := json.Marshal(map[string]any{"verdict": "COMPLETE", "target_role": text, "consumer_need": map[string]string{"status": "UNRESOLVED", "value": ""}, "provided_behavior": map[string]any{"value": text, "consumer_relative": false}, "boundary_contribution": text, "limitations": []string{text}})
	s, task, _ := descriptionReviewBodyFixture(t, body, semantic)
	ctx := context.Background()
	if len(rejectedAttempts) == 1 {
		// Controlled history extension uses the same authored transition fixture,
		// not fresh V4 source/provider acquisition or fabricated final identity.
		for n := 0; n < rejectedAttempts[0]; n++ {
			description := task.DescriptionCandidate.Description
			rejection, _ := json.Marshal(reviewDecisionFor(task, "REJECT"))
			var err error
			task, err = s.Submit(ctx, task.RunID, task.TaskID, "reviewer", rejection)
			if err != nil {
				t.Fatal("history stage 1", n, err)
			}
			h, old, err := s.head(task.RunID)
			if err != nil {
				t.Fatal("history stage 2", n, err)
			}
			v, err := s.recordSnapshot(ctx, h)
			if err != nil {
				t.Fatal("history stage 3", n, err)
			}
			b, err := recoveryBudget(ctx)
			if err != nil {
				t.Fatal("history stage 4", n, err)
			}
			if err = s.prepareDescriptionCandidate(ctx, &h, &v, recordBinding(v, 0), description, semantic); err != nil {
				t.Fatal("history stage 5", n, err)
			}
			h.Completion.StagedDescribe = false
			h.CompletionCursor = h.Sequence
			if err = s.issueNext(&h, v); err != nil {
				t.Fatal("history stage 6", n, err)
			}
			if err = s.buildDelivery(ctx, &h, b); err != nil {
				t.Fatal("history stage 7", n, err)
			}
			h.State, err = s.saveState(ctx, v, b)
			if err != nil {
				t.Fatal("history stage 8", n, err)
			}
			h.Acceptance = "inventory-accepted-" + h.RunID + "-" + h.TaskID
			if _, err = s.change(ctx, old, h); err != nil {
				t.Fatal("history stage 9", n, err)
			}
			if err = publication.PublishTimedCompletion(ctx, s.Root, h.Acceptance, inventoryAcceptance(h), time.Unix(0, h.AcceptanceDeadline)); err != nil {
				t.Fatal("history stage 10", n, err)
			}
			task, err = s.Task(ctx, h.RunID, h.TaskID)
			if err != nil {
				t.Fatal("history stage 11", n, err)
			}
		}
	}
	decision, _ := json.Marshal(reviewDecisionFor(task, "APPROVE"))
	task, e := s.Submit(ctx, task.RunID, task.TaskID, "reviewer", decision)
	if e != nil {
		t.Fatal(e)
	}
	h, _, e := s.head(task.RunID)
	if e != nil {
		t.Fatal(e)
	}
	baseRaw, e := publication.ReadObject(s.Root, "inventory-catalog-", h.Input)
	if e != nil {
		t.Fatal(e)
	}
	var base cat.NativeCatalogWireV3
	if json.Unmarshal(baseRaw, &base) != nil {
		t.Fatal("base")
	}
	members := []string{}
	for _, ev := range base.Evidence {
		members = append(members, ev.ID)
	}
	group := cat.NativeDecisionV3{Predecessor: base.Revision, Actor: task.Actor, Reason: text, Affected: []string{}, Groups: []cat.NativeGroupV3{{ID: "g", Label: "Group", Reason: text, Members: members}}}
	raw, _ := json.Marshal(group)
	task, e = s.Submit(ctx, task.RunID, task.TaskID, "interpreter", raw)
	if e != nil {
		t.Fatal(e)
	}
	h, _, e = s.head(task.RunID)
	if e != nil {
		t.Fatal(e)
	}
	proposedRaw, e := publication.ReadObject(s.Root, "inventory-catalog-", h.Input)
	if e != nil {
		t.Fatal(e)
	}
	var proposed cat.NativeCatalogWireV3
	if json.Unmarshal(proposedRaw, &proposed) != nil {
		t.Fatal("proposal")
	}
	review := cat.NativeDecisionV3{Predecessor: proposed.Revision, Actor: task.Actor, Reason: text, Affected: []string{}, Groups: proposed.Groups}
	answer, _ := json.Marshal(review)
	answer = append([]byte("{\n\t"), answer[1:]...)
	b, e := cat.NewObservationalCallerBudgetV3(time.Now().Add(time.Minute), 0)
	if e != nil {
		t.Fatal(e)
	}
	c, e := cat.ReopenStoredNativeV3(ctx, s.Root, h.Input, b, base.Actor, false)
	if e != nil {
		t.Fatal(e)
	}
	corrected, e := applyInventoryDecision(ctx, b, c, answer, true, task.Actor)
	if e != nil {
		t.Fatal(e)
	}
	expected, e := corrected.Bytes(ctx)
	if e != nil {
		t.Fatal(e)
	}
	ref := publication.StoredObject{ID: strings.TrimPrefix(cat.NativeDigestV3(expected), "sha256:"), Bytes: len(expected)}
	interrupted, cancel := context.WithCancel(ctx)
	_, e = s.submitRecordOrTask(interrupted, task.RunID, task.TaskID, "reviewer", answer, nil, func(stage string) {
		if stage == "corrected-stored" {
			lock, lockErr := publication.LockReviewerOperation(context.Background(), s.Root, task.RunID)
			if lock != nil {
				_ = lock.Close()
			}
			if !errors.Is(lockErr, publication.ErrBoundFileBusy) {
				t.Fatal("P4 ordinary final Reviewer did not hold operation lock", lockErr)
			}
			cancel()
		}
	})
	cancel()
	if e == nil {
		t.Fatal("fixture did not interrupt final reviewer")
	}
	stored, e := publication.ReadObject(s.Root, "inventory-catalog-", ref)
	if e != nil || !bytes.Equal(stored, expected) {
		t.Fatal("corrected cutpoint", e)
	}
	original, _, e := s.head(task.RunID)
	if e != nil || original.Status != "CLAIMED" {
		t.Fatal("claim", e)
	}
	binding, e := s.ReviewerPublicationRecoveryBinding(ctx, task.RunID)
	if e != nil {
		t.Fatal("binding", e)
	}
	id, e := newDurableID()
	if e != nil {
		t.Fatal(e)
	}
	q := ReviewerRecoveryRequest{Binding: binding, RecoveryID: id, Reason: "fixture publication recovery", Quiescence: ReviewerRecoveryQuiescence, Answer: answer, AnswerSHA256: cat.NativeDigestV3(answer), Corrected: ref}
	return s, q, original
}

func TestReviewerRecoveryOwner(t *testing.T) {
	s, q, original := reviewerRecoveryFixture(t)
	ctx := context.Background()
	task, e := s.RecoverReviewerPublication(ctx, q)
	if e != nil {
		t.Fatal("P1 owner recovery failed", e)
	}
	if task.Phase != "Published" || task.Status != "PUBLISHED" || task.PreviousTaskID != original.TaskID || task.Sequence != original.Sequence+1 {
		t.Fatal("P7 successor", task)
	}
	report, e := s.Result(ctx, task.RunID, task.TaskID)
	if e != nil {
		t.Fatal("P6 recovered Result", e)
	}
	if report.ReviewerRecovery == nil || report.ReviewerRecovery.OriginalBytes != original.Used || report.ReviewerRecovery.Operations != 2 || !report.Published || report.Accepted || report.Authority != 0 || report.Completeness != "UNKNOWN" {
		t.Fatal("P2 accounting or qualifications", report.ReviewerRecovery)
	}
	raw, e := os.ReadFile(report.InventoryPath)
	if e != nil {
		t.Fatal(e)
	}
	var inv discoveryInventory
	if json.Unmarshal(raw, &inv) != nil || len(inv.DecisionSteps) != 2 || inv.DecisionSteps[1].TaskID != original.TaskID || inv.DecisionSteps[1].Sequence != original.Sequence || inv.Explanation.ReviewReason != "first\nsecond\rthird\tfourth" {
		t.Fatal("P2 semantic lineage or bytes")
	}
	text := "first\nsecond\rthird\tfourth"
	if inv.Explanation.ProposalReason != text || len(inv.Groups) != 1 || inv.Groups[0].Description != text || len(inv.Explanation.ProposedGroups) != 1 || inv.Explanation.ProposedGroups[0].Description != text {
		t.Fatal("P2 recovered grouping bytes")
	}
	for _, item := range inv.Explanation.Items {
		j := item.Judgment
		if j.Role != text || j.Behavior != text || j.Boundary != text || len(j.Limitations) != 1 || j.Limitations[0] != text {
			t.Fatal("P2 recovered narrative bytes")
		}
	}
	again, e := s.RecoverReviewerPublication(ctx, q)
	if e != nil || again.TaskID != task.TaskID {
		t.Fatal("P7 duplicate recovery", e)
	}
	h, _, e := s.head(task.RunID)
	if e != nil || h.Used != original.Used || h.Work != original.Work || h.Packets != original.Packets || h.SemanticNS != original.SemanticNS {
		t.Fatal("P2 original spend mutated", e)
	}
	if _, e = s.Submit(ctx, q.Binding.RunID, q.Binding.SpentTaskID, "reviewer", q.Answer); e == nil {
		t.Fatal("P2 spent submit replay")
	}
	intent, plan, e := s.loadRecovery(task.RunID)
	if e != nil || !bytes.Equal(intent.Request.Answer, q.Answer) || plan.Head.TaskID != task.TaskID {
		t.Fatal("P3 durable plan", e)
	}
	var before durableInventoryState
	snapshot, snapshotErr := publication.ReadObject(s.Root, "inventory-state-", intent.StateSnapshot)
	if snapshotErr != nil || strictInventory(snapshot, &before) != nil {
		t.Fatal("snapshot")
	}
	b, e := recoveryBudget(ctx)
	if e != nil {
		t.Fatal(e)
	}
	after, e := s.state(ctx, h, b)
	if e != nil || !reflect.DeepEqual(before.Prepared, after.Prepared) || !reflect.DeepEqual(before.Descriptions, after.Descriptions) || !reflect.DeepEqual(before.DescriptionHistory, after.DescriptionHistory) {
		t.Fatal("P2 original description/evidence custody changed", e)
	}
	if _, e = s.Read(ctx, task.RunID, task.TaskID, "input", 0, 1); e == nil {
		t.Fatal("P2 ordinary read spent recovery semantic ledger")
	}
	t.Log("P1/P2/P3/P6/P7 recovery owner Published and Result PASS")
}

func TestReviewerRecoveryCrashResume(t *testing.T) {
	for _, stage := range []string{"intent", "plan", "published", "verified", "head-CAS", "receipt"} {
		t.Run(stage, func(t *testing.T) {
			s, q, _ := reviewerRecoveryFixture(t)
			crash := errors.New("fixture crash")
			_, e := s.recoverReviewerPublication(context.Background(), q, func(at string) error {
				if at == stage {
					return crash
				}
				return nil
			})
			if !errors.Is(e, crash) {
				t.Fatal("cutpoint", e)
			}
			var expected string
			if _, plan, e := s.loadRecovery(q.Binding.RunID); e == nil {
				expected = plan.Head.TaskID
			}
			if stage == "head-CAS" {
				h, _, e := s.head(q.Binding.RunID)
				if e != nil || s.accepted(h) == nil {
					t.Fatal("P6 candidate-only accepted", e)
				}
			}
			task, e := s.RecoverReviewerPublication(context.Background(), q)
			if e != nil {
				t.Fatal("P7 resume", e)
			}
			if expected != "" && task.TaskID != expected {
				t.Fatal("P7 replaced frozen successor")
			}
			if _, e = s.Result(context.Background(), task.RunID, task.TaskID); e != nil {
				t.Fatal("P6 result", e)
			}
		})
	}
}

func recoveryFiles(t *testing.T, dir string) map[string][]byte {
	t.Helper()
	out := map[string][]byte{}
	err := filepath.WalkDir(dir, func(path string, d os.DirEntry, e error) error {
		if e != nil {
			return e
		}
		if d.IsDir() {
			return nil
		}
		raw, e := os.ReadFile(path)
		if e == nil {
			out[strings.TrimPrefix(path, dir)] = raw
		}
		return e
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}
func TestReviewerRecoveryWrongBinding(t *testing.T) {
	cases := map[string]func(*ReviewerRecoveryRequest){
		"version":           func(q *ReviewerRecoveryRequest) { q.Binding.Version = "unsupported" },
		"run":               func(q *ReviewerRecoveryRequest) { q.Binding.RunID = strings.Repeat("b", 64) },
		"recovery-id":       func(q *ReviewerRecoveryRequest) { q.RecoveryID = "invalid" },
		"reason":            func(q *ReviewerRecoveryRequest) { q.Reason = "" },
		"answer-digest":     func(q *ReviewerRecoveryRequest) { q.AnswerSHA256 = cat.NativeDigestV3(nil) },
		"alternate-catalog": func(q *ReviewerRecoveryRequest) { q.Corrected = q.Binding.Input },
		"reviewer-actor": func(q *ReviewerRecoveryRequest) {
			var d cat.NativeDecisionV3
			_ = json.Unmarshal(q.Answer, &d)
			d.Actor = "unassigned"
			q.Answer, _ = json.Marshal(d)
			q.AnswerSHA256 = cat.NativeDigestV3(q.Answer)
		},
		"head": func(q *ReviewerRecoveryRequest) { q.Binding.HeadBytes++ }, "digest": func(q *ReviewerRecoveryRequest) { q.Binding.HeadSHA256 = cat.NativeDigestV3(nil) }, "task": func(q *ReviewerRecoveryRequest) { q.Binding.SpentTaskID = strings.Repeat("b", 64) }, "sequence": func(q *ReviewerRecoveryRequest) { q.Binding.Sequence++ }, "state": func(q *ReviewerRecoveryRequest) { q.Binding.State.Bytes++ }, "input": func(q *ReviewerRecoveryRequest) { q.Binding.Input.Bytes++ }, "proposal-view": func(q *ReviewerRecoveryRequest) { q.Binding.ProposalView.Bytes++ }, "proposal-task": func(q *ReviewerRecoveryRequest) { q.Binding.ProposalTaskID = strings.Repeat("b", 64) }, "proposal-sequence": func(q *ReviewerRecoveryRequest) { q.Binding.ProposalSequence++ }, "proposal-catalog": func(q *ReviewerRecoveryRequest) { q.Binding.ProposalCatalog.Bytes++ }, "answer": func(q *ReviewerRecoveryRequest) {
			q.Answer = []byte("{}")
			q.AnswerSHA256 = cat.NativeDigestV3(q.Answer)
		}, "corrected": func(q *ReviewerRecoveryRequest) { q.Corrected.Bytes++ }, "quiescence": func(q *ReviewerRecoveryRequest) { q.Quiescence = "" },
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			s, q, _ := reviewerRecoveryFixture(t)
			before := recoveryFiles(t, s.Directory)
			mutate(&q)
			if _, e := s.RecoverReviewerPublication(context.Background(), q); e == nil {
				t.Fatal("P1 invalid request accepted")
			}
			assertRecoveryRefusalOnlyAccounting(t, s, q.Binding.RunID, before)
		})
	}
}
func TestReviewerRecoveryUnknownOutput(t *testing.T) {
	for _, kind := range []string{"partial", "extra", "wrong", "symlink", "hardlink"} {
		t.Run(kind, func(t *testing.T) {
			s, q, _ := reviewerRecoveryFixture(t)
			stop := errors.New("stop")
			stage := "published"
			if kind == "partial" {
				stage = "plan"
			}
			_, e := s.recoverReviewerPublication(context.Background(), q, func(at string) error {
				if at == stage {
					return stop
				}
				return nil
			})
			if !errors.Is(e, stop) {
				t.Fatal(e)
			}
			dest := filepath.Join(s.Directory, "inventory-output-"+q.Binding.RunID)
			if kind == "partial" {
				if e = os.Mkdir(dest, 0700); e != nil {
					t.Fatal(e)
				}
			}
			switch kind {
			case "partial", "extra":
				e = os.WriteFile(filepath.Join(dest, "unknown"), []byte("keep"), 0600)
			case "wrong":
				e = os.WriteFile(filepath.Join(dest, "report.json"), []byte("keep"), 0600)
			case "symlink":
				outside := filepath.Join(s.Directory, "fixture-retained-report")
				e = os.Rename(filepath.Join(dest, "report.json"), outside)
				if e == nil {
					e = os.Symlink(outside, filepath.Join(dest, "report.json"))
				}
			case "hardlink":
				e = os.Link(filepath.Join(dest, "report.json"), filepath.Join(s.Directory, "fixture-report-alias"))
			}
			if e != nil {
				t.Fatal(e)
			}
			before := recoveryFiles(t, dest)
			dirBefore, statErr := os.Lstat(dest)
			if statErr != nil {
				t.Fatal(statErr)
			}
			if _, e = s.RecoverReviewerPublication(context.Background(), q); e == nil {
				t.Fatal("P5 unknown output accepted")
			}
			dirAfter, statErr := os.Lstat(dest)
			if statErr != nil || !os.SameFile(dirBefore, dirAfter) || !reflect.DeepEqual(before, recoveryFiles(t, dest)) {
				t.Fatal("P5 unknown output changed")
			}
			if kind == "symlink" {
				info, err := os.Lstat(filepath.Join(dest, "report.json"))
				if err != nil || info.Mode()&os.ModeSymlink == 0 {
					t.Fatal("P5 symlink changed", err)
				}
			}
		})
	}
}
func TestReviewerRecoveryRepeatedResultBeyondFormerCap(t *testing.T) {
	s, q, _ := reviewerRecoveryFixture(t)
	task, e := s.RecoverReviewerPublication(context.Background(), q)
	if e != nil {
		t.Fatal(e)
	}
	var previous uint64
	for n := 2; n <= 35; n++ {
		report, e := s.Result(context.Background(), task.RunID, task.TaskID)
		if e != nil {
			t.Fatal("P1 Result retained an operation quota", n, e)
		}
		a := report.ReviewerRecovery
		if a == nil || a.Operations != n || a.ObservedOperations != n || a.UnobservedOperations != 0 || a.ObservedBytes <= previous {
			t.Fatal("P2 accounting", a)
		}
		previous = a.ObservedBytes
	}
	t.Log("P1 Result verifies beyond former operation cap with observed work")
}
