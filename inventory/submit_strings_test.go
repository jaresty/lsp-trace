package inventory

import (
	"bytes"
	"errors"
	"os"
	"reflect"
	"testing"
)

// Check both durable bytes and the public head: refusing an answer must not
// consume an attempt, publish a candidate/feedback, or change pagination state.
func assertSubmitStringsUnchanged(t *testing.T, o *Owner, run RunID, path string, before View, stored []byte) {
	t.Helper()
	after, err := o.Read(run, Selection{Index: &PageRequest{Size: 1}})
	if err != nil || !reflect.DeepEqual(after, before) {
		t.Errorf("invalid strings changed head/receipt state: %v", err)
	}
	now, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(now, stored) {
		t.Errorf("invalid strings changed accepted submissions: %v", err)
	}
}

func TestSubmitOriginalStringsRejectWithoutSpending(t *testing.T) {
	for _, field := range []string{"author-actor", "reviewer-actor", "review-reason"} {
		t.Run(field, func(t *testing.T) {
			o, run, path := startSample(t)
			current, _ := firstItemRead(o, run)
			task := current.Items[0].Task
			valid := description("exact Unicode 雪")
			valid.Actor = "author 雪 café"
			if field != "author-actor" {
				if _, err := o.Submit(t.Context(), run, task.ID, task.Revision, valid); err != nil {
					t.Fatal(err)
				}
				current, _ = firstItemRead(o, run)
				task = current.Items[0].Task
				valid = Answer{Actor: "reviewer 雪 café", Review: &Decision{Candidate: current.Items[0].Candidate.ID, Reason: " \nexact rejection 雪 café\t"}}
			}
			before, err := o.Read(run, Selection{Index: &PageRequest{Size: 1}})
			if err != nil {
				t.Fatal(err)
			}
			stored, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			invalid := clone(valid) // Introduce malformed ORIGINAL strings after this clone.
			if field == "review-reason" {
				invalid.Review.Reason = "bad-" + string([]byte{0xff})
			} else {
				invalid.Actor = "bad-" + string([]byte{0xff})
			}
			receipt, err := o.Submit(t.Context(), run, task.ID, task.Revision, invalid)
			if !errors.Is(err, ErrInvalid) || receipt != (Receipt{Task: task.ID, Revision: task.Revision}) {
				t.Errorf("original %s accepted or acknowledged: receipt=%+v err=%v", field, receipt, err)
			}
			assertSubmitStringsUnchanged(t, o, run, path, before, stored)
			if t.Failed() {
				return
			}
			// The exact same valid task is still usable, and valid strings are not normalized.
			expected := clone(valid)
			if receipt, err := o.Submit(t.Context(), run, task.ID, task.Revision, valid); err != nil || receipt.Duplicate {
				t.Fatal("valid task spent by invalid strings", receipt, err)
			}
			// Caller-owned pointers/bytes must not become retained state.
			valid.Actor = "caller mutation"
			if valid.Review != nil {
				valid.Review.Reason = "caller mutation"
			} else {
				valid.Description[0] = '!'
			}
			o, err = Reopen(path)
			if err != nil {
				t.Fatal(err)
			}
			current, err = firstItemRead(o, run)
			if err != nil {
				t.Fatal(err)
			}
			if expected.Review == nil {
				candidate := current.Items[0].Candidate
				if candidate == nil || candidate.Author != expected.Actor || !bytes.Equal(candidate.Description, expected.Description) {
					t.Fatal("valid Unicode author/description not exact and detached")
				}
			} else if !reflect.DeepEqual(current.Items[0].Feedback, expected.Review) {
				t.Fatal("valid Unicode feedback not exact and detached")
			}
			if receipt, err := o.Submit(t.Context(), run, task.ID, task.Revision, expected); err != nil || !receipt.Duplicate {
				t.Fatal("valid Unicode accepted answer not retained exactly", receipt, err)
			}
		})
	}
}

func TestSubmitOriginalStringsCannotAliasRetry(t *testing.T) {
	for _, field := range []string{"author-actor", "reviewer-actor", "review-reason"} {
		t.Run(field, func(t *testing.T) {
			o, run, path := startSample(t)
			current, _ := firstItemRead(o, run)
			task := current.Items[0].Task
			answer := description("Unicode replacement character is valid")
			answer.Actor = "actor-\ufffd 雪"
			if field != "author-actor" {
				answer.Actor = "original-author"
				if _, err := o.Submit(t.Context(), run, task.ID, task.Revision, answer); err != nil {
					t.Fatal(err)
				}
				current, _ = firstItemRead(o, run)
				task = current.Items[0].Task
				answer = Answer{Actor: "reviewer-\ufffd 雪", Review: &Decision{Candidate: current.Items[0].Candidate.ID, Reason: "reason-\ufffd 雪"}}
			}
			if _, err := o.Submit(t.Context(), run, task.ID, task.Revision, answer); err != nil {
				t.Fatal(err)
			}
			for _, reopened := range []bool{false, true} {
				var err error
				if reopened {
					o, err = Reopen(path)
					if err != nil {
						t.Fatal(err)
					}
				}
				before, err := o.Read(run, Selection{Index: &PageRequest{Size: 1}})
				if err != nil {
					t.Fatal(err)
				}
				stored, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				for _, bad := range []byte{0xff, 0xfe} {
					invalid := clone(answer)
					if field == "review-reason" {
						invalid.Review.Reason = "reason-" + string([]byte{bad}) + " 雪"
					} else if field == "reviewer-actor" {
						invalid.Actor = "reviewer-" + string([]byte{bad}) + " 雪"
					} else {
						invalid.Actor = "actor-" + string([]byte{bad}) + " 雪"
					}
					receipt, err := o.Submit(t.Context(), run, task.ID, task.Revision, invalid)
					if !errors.Is(err, ErrInvalid) || receipt != (Receipt{Task: task.ID, Revision: task.Revision}) {
						t.Errorf("malformed %s %x aliased accepted retry (reopen=%v): receipt=%+v err=%v", field, bad, reopened, receipt, err)
					}
					assertSubmitStringsUnchanged(t, o, run, path, before, stored)
				}
				if receipt, err := o.Submit(t.Context(), run, task.ID, task.Revision, answer); err != nil || !receipt.Duplicate {
					t.Fatal("valid identical retry changed", receipt, err)
				}
			}
		})
	}
}
