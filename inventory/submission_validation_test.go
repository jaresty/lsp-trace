package inventory

import (
	"bytes"
	"context"
	"errors"
	"reflect"
	"slices"
	"testing"

	dr "lsp-trace/internal/describerequest"
	"lsp-trace/internal/workcoordination"
)

// submissionValidationFixture is deliberately pre-admission: it supplies only
// replay-valid task state and a typed claim, not captured/reopenable evidence.
// Nonempty ReferenceMembers with no Batch.Reference stops at ErrUnsupported,
// after the early guards and replay but before semantic application or saving.
func submissionValidationFixture(t *testing.T) (*Owner, Task, Answer) {
	t.Helper()
	s := snapshot{
		Run: "direct-validation", Status: "ready",
		Partition: &preparationDocument{Tasks: []ReferenceTask{{Ref: "direct-evidence"}}},
	}
	selected := task(s.Run, "direct-evidence", 1, "describe")
	s.Assignments = []Assignment{{ID: "assignment", Worker: "author", Task: selected, Disposition: "active"}}
	items, _, err := replayWithGroups(s)
	if err != nil || len(items) != 1 || items[0].Task != selected {
		t.Fatalf("pure fixture did not replay its selected task: %v, %v", items, err)
	}
	return &Owner{state: s}, selected, Answer{
		Assignment: "assignment", Actor: "author", Description: bytes.Clone(controlledDescription),
		ReferenceMembers: []string{"pre-admission-member"},
	}
}

// Unlike JSON clone, this copy preserves original string bytes and nil/empty
// slice distinctions, which are part of the typed Retry comparison below.
func submissionValidationAnswerCopy(a Answer) Answer {
	a.Description = bytes.Clone(a.Description)
	a.Grouping = bytes.Clone(a.Grouping)
	a.ReferenceMembers = slices.Clone(a.ReferenceMembers)
	if a.Review != nil {
		review := *a.Review
		a.Review = &review
	}
	return a
}

func submissionValidationCall(t *testing.T, o *Owner, ctx context.Context, run RunID, selected Task, a Answer, want Receipt, wantErr error) {
	t.Helper()
	before, original := clone(o.state), submissionValidationAnswerCopy(a)
	got, err := o.Submit(ctx, run, selected.ID, selected.Revision, a)
	if !errors.Is(err, wantErr) || !reflect.DeepEqual(got, want) {
		t.Fatalf("receipt/error = %+v / %v; want %+v / %v", got, err, want, wantErr)
	}
	if !reflect.DeepEqual(o.state, before) || !reflect.DeepEqual(a, original) {
		t.Fatal("direct submission mutated state or original answer")
	}
}

// Future transfer candidates: run/task/revision/assignment early refusals only.
// Integration coverage for worker/answer, scope/batch/partition/range/claim and
// actual capture/persistence remains in place; this test replaces none of it.
func TestSubmissionDirectGuards(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(*Owner, *RunID, *Task, *Answer)
		want   error
	}{
		{"valid-boundary", func(*Owner, *RunID, *Task, *Answer) {}, ErrUnsupported},
		{"run-empty", func(_ *Owner, run *RunID, _ *Task, _ *Answer) { *run = "" }, ErrInvalid},
		{"run-wrong", func(_ *Owner, run *RunID, _ *Task, _ *Answer) { *run = "other" }, ErrInvalid},
		{"task-empty", func(_ *Owner, _ *RunID, task *Task, _ *Answer) { task.ID = "" }, ErrStale},
		{"task-wrong", func(_ *Owner, _ *RunID, task *Task, _ *Answer) { task.ID = "other" }, ErrStale},
		{"revision-zero", func(_ *Owner, _ *RunID, task *Task, _ *Answer) { task.Revision = 0 }, ErrStale},
		{"revision-wrong", func(_ *Owner, _ *RunID, task *Task, _ *Answer) { task.Revision++ }, ErrStale},
		{"actor-empty", func(_ *Owner, _ *RunID, _ *Task, a *Answer) { a.Actor = "" }, ErrStale},
		{"actor-wrong", func(_ *Owner, _ *RunID, _ *Task, a *Answer) { a.Actor = "other" }, ErrStale},
		{"assignment-empty", func(_ *Owner, _ *RunID, _ *Task, a *Answer) { a.Assignment = "" }, ErrStale},
		{"assignment-wrong", func(_ *Owner, _ *RunID, _ *Task, a *Answer) { a.Assignment = "other" }, ErrStale},
		{"claim-missing", func(o *Owner, _ *RunID, _ *Task, _ *Answer) { o.state.Assignments = nil }, ErrStale},
		{"claim-completed", func(o *Owner, _ *RunID, _ *Task, _ *Answer) { o.state.Assignments[0].Disposition = "completed" }, ErrStale},
		{"claim-released", func(o *Owner, _ *RunID, _ *Task, _ *Answer) { o.state.Assignments[0].Disposition = "released" }, ErrStale},
	} {
		t.Run(tc.name, func(t *testing.T) {
			o, selected, answer := submissionValidationFixture(t)
			run := o.state.Run
			tc.change(o, &run, &selected, &answer)
			want := Receipt{Task: selected.ID, Revision: selected.Revision, Assignment: answer.Assignment}
			submissionValidationCall(t, o, context.Background(), run, selected, answer, want, tc.want)
		})
	}
	t.Run("nil-context", func(t *testing.T) {
		o, selected, answer := submissionValidationFixture(t)
		submissionValidationCall(t, o, nil, o.state.Run, selected, answer, Receipt{}, ErrInvalid)
	})
	t.Run("canceled-context", func(t *testing.T) {
		o, selected, answer := submissionValidationFixture(t)
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		want := Receipt{Task: selected.ID, Revision: selected.Revision, Assignment: answer.Assignment}
		submissionValidationCall(t, o, ctx, o.state.Run, selected, answer, want, context.Canceled)
	})
}

// Build a synthetic accepted-domain history through the actual apply and replay
// functions. It is not a persisted/reopened owner or evidence admission claim.
func submissionValidationAccepted(t *testing.T, actor string, review bool, reason string) (*Owner, submission) {
	t.Helper()
	o, selected, answer := submissionValidationFixture(t)
	answer.Actor, answer.ReferenceMembers = actor, nil
	o.state.Assignments[0].Worker = actor
	items := initial(o.state)
	accepted := submission{selected.ID, selected.Revision, answer}
	if err := apply(o.state, items, accepted); err != nil {
		t.Fatal("description fixture did not apply", err)
	}
	o.state.Submissions = []submission{accepted}
	o.state.Assignments[0].Disposition = "completed"
	if review {
		selected = items[0].Task
		answer = Answer{Assignment: "review-assignment", Actor: "reviewer", Review: &Decision{
			Candidate: items[0].Candidate.ID, Approve: true, Reason: reason,
		}}
		accepted = submission{selected.ID, selected.Revision, answer}
		if err := apply(o.state, items, accepted); err != nil {
			t.Fatal("review fixture did not apply", err)
		}
		o.state.Submissions = append(o.state.Submissions, accepted)
		o.state.Assignments = append(o.state.Assignments, Assignment{ID: answer.Assignment, Worker: answer.Actor, Task: selected, Disposition: "completed"})
	}
	if replayed, _, err := replayWithGroups(o.state); err != nil || !reflect.DeepEqual(replayed, items) {
		t.Fatalf("accepted fixture did not replay: %v", err)
	}
	return o, accepted
}

func submissionValidationDuplicate(t *testing.T, o *Owner, accepted submission) Receipt {
	t.Helper()
	items, _, err := replayWithGroups(o.state)
	if err != nil || len(items) != 1 {
		t.Fatal("duplicate fixture projection", err)
	}
	current := indexEntry(items[0])
	return Receipt{Task: accepted.Task, Revision: accepted.Revision, Assignment: accepted.Answer.Assignment, Duplicate: true, Current: &current}
}

// Future UTF-8 transfer candidate: valid replacement-character controls reach
// Duplicate or ErrStale, not a generic later ErrInvalid that could mask a guard.
func TestSubmissionOriginalUTF8(t *testing.T) {
	for _, field := range []string{"actor", "review-reason", "review-candidate"} {
		t.Run(field, func(t *testing.T) {
			actor, reason := "author", "reviewed"
			if field == "actor" {
				actor = "\uFFFD"
			} else if field == "review-reason" {
				reason = "\uFFFD"
			}
			o, accepted := submissionValidationAccepted(t, actor, field != "actor", reason)
			selected := Task{ID: accepted.Task, Revision: accepted.Revision}
			valid := submissionValidationAnswerCopy(accepted.Answer)
			want, wantErr := submissionValidationDuplicate(t, o, accepted), error(nil)
			if field == "review-candidate" {
				// U+FFFD is valid UTF-8, but not the accepted candidate ID. It must
				// take the conflicting-retry route rather than UTF-8 rejection.
				valid.Review.Candidate = "\uFFFD"
				want = Receipt{Task: selected.ID, Revision: selected.Revision, Assignment: valid.Assignment}
				wantErr = ErrStale
			}
			submissionValidationCall(t, o, context.Background(), o.state.Run, selected, valid, want, wantErr)
			bad := submissionValidationAnswerCopy(valid)
			switch field {
			case "actor":
				bad.Actor = string([]byte{0xff})
			case "review-reason":
				bad.Review.Reason = string([]byte{0xff})
			case "review-candidate":
				bad.Review.Candidate = string([]byte{0xff})
			}
			want = Receipt{Task: selected.ID, Revision: selected.Revision, Assignment: bad.Assignment}
			submissionValidationCall(t, o, context.Background(), o.state.Run, selected, bad, want, ErrInvalid)
		})
	}
}

func TestSubmissionAcceptedDuplicate(t *testing.T) {
	for _, change := range []string{"exact", "description", "assignment"} {
		t.Run(change, func(t *testing.T) {
			o, accepted := submissionValidationAccepted(t, "author", false, "")
			answer := submissionValidationAnswerCopy(accepted.Answer)
			selected := Task{ID: accepted.Task, Revision: accepted.Revision}
			want, wantErr := submissionValidationDuplicate(t, o, accepted), error(nil)
			if change != "exact" {
				if change == "description" {
					answer.Description = append(answer.Description, ' ')
				} else {
					answer.Assignment = "other-assignment"
				}
				want = Receipt{Task: selected.ID, Revision: selected.Revision, Assignment: answer.Assignment}
				wantErr = ErrStale
			}
			// Completed claims cannot pass Fence: the exact retry must be handled
			// first, without new admission, application, persistence or mutation.
			submissionValidationCall(t, o, context.Background(), o.state.Run, selected, answer, want, wantErr)
		})
	}
}

func TestSubmissionTypedRetry(t *testing.T) {
	_, description := submissionValidationAccepted(t, "author", false, "")
	_, review := submissionValidationAccepted(t, "author", true, "reviewed")
	description.Answer.ReferenceMembers = []string{"first", "second"}
	changedDescription := bytes.Replace(controlledDescription, []byte("Controlled behavior"), []byte("Changed behavior"), 1)
	if _, _, err := dr.ParseSemanticResponseV2Unbounded(changedDescription); err != nil {
		t.Fatal("changed-description control", err)
	}
	nilMembers, emptyMembers := description, description
	nilMembers.Answer.ReferenceMembers = nil
	emptyMembers.Answer.ReferenceMembers = []string{}
	for _, tc := range []struct {
		name      string
		base      submission
		change    func(*submission)
		duplicate bool
		want      error
	}{
		{"exact-description", description, func(*submission) {}, true, nil},
		{"new-task", description, func(r *submission) { r.Task = "other" }, false, nil},
		{"revision", description, func(r *submission) { r.Revision++ }, false, workcoordination.ErrConflict},
		{"actor", description, func(r *submission) { r.Answer.Actor = "other" }, false, workcoordination.ErrConflict},
		{"assignment", description, func(r *submission) { r.Answer.Assignment = "other" }, false, workcoordination.ErrConflict},
		{"description", description, func(r *submission) { r.Answer.Description = bytes.Clone(changedDescription) }, false, workcoordination.ErrConflict},
		{"description-whitespace", description, func(r *submission) { r.Answer.Description = append(r.Answer.Description, ' ') }, false, workcoordination.ErrConflict},
		{"member-order", description, func(r *submission) { slices.Reverse(r.Answer.ReferenceMembers) }, false, workcoordination.ErrConflict},
		{"members-nil-empty", nilMembers, func(r *submission) { r.Answer.ReferenceMembers = []string{} }, false, workcoordination.ErrConflict},
		{"members-empty-nil", emptyMembers, func(r *submission) { r.Answer.ReferenceMembers = nil }, false, workcoordination.ErrConflict},
		{"exact-review", review, func(*submission) {}, true, nil},
		{"review-candidate", review, func(r *submission) { r.Answer.Review.Candidate = "other" }, false, workcoordination.ErrConflict},
		{"review-reason", review, func(r *submission) { r.Answer.Review.Reason = "other" }, false, workcoordination.ErrConflict},
		{"review-decision", review, func(r *submission) { r.Answer.Review.Approve = false }, false, workcoordination.ErrConflict},
		{"review-nil", review, func(r *submission) { r.Answer.Review = nil }, false, workcoordination.ErrConflict},
	} {
		t.Run(tc.name, func(t *testing.T) {
			response := tc.base
			response.Answer = submissionValidationAnswerCopy(response.Answer)
			tc.change(&response)
			before := response
			before.Answer = submissionValidationAnswerCopy(response.Answer)
			accepted := []submission{tc.base}
			old := tc.base
			old.Answer = submissionValidationAnswerCopy(old.Answer)
			duplicate, err := workcoordination.Retry(accepted, response, func(a, b submission) bool { return a.Task == b.Task })
			if duplicate != tc.duplicate || !errors.Is(err, tc.want) {
				t.Fatalf("typed Retry = %v, %v; want %v, %v", duplicate, err, tc.duplicate, tc.want)
			}
			if !reflect.DeepEqual(response, before) || !reflect.DeepEqual(accepted, []submission{old}) {
				t.Fatal("typed Retry mutated its domain inputs")
			}
		})
	}
}
