package inventory

import (
	"bytes"
	"context"
	"errors"
	"os"
	"reflect"
	"testing"
)

// Err detects the committed replacement, deterministically exposing a forbidden
// post-return cancellation override without a production post-rename test hook.
type committedSubmissionContext struct {
	context.Context
	path   string
	before []byte
}

func (c committedSubmissionContext) Err() error {
	raw, err := os.ReadFile(c.path)
	if err == nil && !bytes.Equal(raw, c.before) {
		return context.Canceled
	}
	return nil
}
func testSubmissionPostcommit(t *testing.T) {
	original, run, deps, task, answer, _ := submissionFixture(t)
	raw, err := os.ReadFile(original.path)
	if err != nil {
		t.Fatal(err)
	}
	origin := committedSubmissionContext{context.Background(), original.path, raw}
	owner, op, err := ReopenReferenceSubmissionContext(origin, original.path, deps)
	if err != nil {
		t.Fatal(err)
	}
	receipt, err := op.Submit(context.Background(), run, task.ID, task.Revision, answer)
	if err != nil || receipt.Current == nil || receipt.Assignment != answer.Assignment || len(owner.state.Submissions) != 1 || !errors.Is(origin.Err(), context.Canceled) {
		t.Fatal("committed receipt erased", receipt, err)
	}
	answer.Description[0] ^= 1
	if bytes.Equal(owner.state.Submissions[0].Answer.Description, answer.Description) {
		t.Fatal("caller answer retained")
	}
	assertSubmissionConsumed(t, op, run, task, answer)
}

func testSubmissionSelectedAuthority(t *testing.T) {
	for _, role := range []string{"describe", "review", "group"} {
		for _, fault := range []string{"source", "members", "candidate", "released"} {
			t.Run(role+"/"+fault, func(t *testing.T) {
				original, run, deps, task, answer, objects := submissionFixture(t)
				ctx := context.Background()
				var selectedSource ReferenceMember
				// Declare all available members as context on the candidate, including those
				// outside this community. Review/group validation must inherit those inputs.
				for _, m := range original.state.Partition.Members {
					if m.Source != nil {
						answer.ReferenceMembers = append(answer.ReferenceMembers, m.ID)
						objects.target = *m.Source
						selectedSource = m
					}
				}
				if role != "describe" {
					receipt, err := original.Submit(ctx, run, task.ID, task.Revision, answer)
					if err != nil {
						t.Fatal(err)
					}
					task = receipt.Current.Task
					token, err := fixtureAssignment(t, original, run, task.ID, "reviewer")
					if err != nil {
						t.Fatal(err)
					}
					answer = Answer{Actor: "reviewer", Assignment: token, Review: &Decision{Candidate: receipt.Current.CandidateID, Approve: true, Reason: "controlled"}}
				}
				if role == "group" {
					if _, err := original.Submit(ctx, run, task.ID, task.Revision, answer); err != nil {
						t.Fatal(err)
					}
					items, err := replay(original.state)
					if err != nil {
						t.Fatal(err)
					}
					for _, item := range items {
						if pending(item) {
							r, e := fixtureSubmit(t, original, ctx, run, item.Task.ID, item.Task.Revision, Answer{Actor: "author", Description: controlledDescription})
							if e != nil {
								t.Fatal(e)
							}
							if _, e = fixtureSubmit(t, original, ctx, run, r.Current.Task.ID, r.Current.Task.Revision, Answer{Actor: "reviewer", Review: &Decision{Candidate: r.Current.CandidateID, Approve: true, Reason: "controlled"}}); e != nil {
								t.Fatal(e)
							}
						}
					}
					view, err := original.ReadContext(ctx, run, Selection{Grouping: true})
					if err != nil {
						t.Fatal(err)
					}
					task = view.Grouping.Task
					token, err := fixtureAssignment(t, original, run, task.ID, "grouper")
					if err != nil {
						t.Fatal(err)
					}
					answer = Answer{Actor: "grouper", Assignment: token, Grouping: assignmentGroupProposal(t, original, run)}
				}
				owner, op, err := ReopenReferenceSubmissionContext(ctx, original.path, deps)
				if err != nil {
					t.Fatal(err)
				}
				restoreSource := func() {}
				switch fault {
				case "source":
					// Poison both caches deliberately: refresh must discard them.
					op.reader.objects[objects.target] = []byte("poisoned cached source")
					for _, m := range owner.state.Partition.Members {
						op.reader.verified[m.URI] = true
					}
					restoreSource = captureSourceFault(t, selectedSource, "missing")
					defer restoreSource()
				case "members":
					answer.ReferenceMembers = []string{"unknown", "unknown"}
				case "candidate":
					if answer.Review != nil {
						answer.Review.Candidate = "wrong"
					} else if role == "group" {
						answer.Grouping = []byte("invalid")
					} else {
						answer.Description = []byte{255}
					}
				case "released":
					if _, e := owner.ReleaseWork(ctx, run, answer.Assignment, answer.Actor); e != nil {
						t.Fatal(e)
					}
				}
				state := clone(owner.state)
				disk, _ := os.ReadFile(owner.path)
				_, a := op.Submit(ctx, run, task.ID, task.Revision, answer)
				_, b := owner.Submit(ctx, run, task.ID, task.Revision, answer)
				if a == nil || b == nil {
					t.Fatal("invalid selected authority", a, b)
				}
				after, _ := os.ReadFile(owner.path)
				if !bytes.Equal(disk, after) || !reflect.DeepEqual(state, owner.state) {
					t.Fatal("refusal changed state")
				}
				assertSubmissionConsumed(t, op, run, task, answer)
				if fault == "source" {
					restoreSource()
					objects.fault = ""
					_, retry, e := ReopenReferenceSubmissionContext(ctx, original.path, deps)
					if e != nil {
						t.Fatal(e)
					}
					if _, e = retry.Submit(ctx, run, task.ID, task.Revision, answer); e != nil {
						t.Fatal("fresh operation retry failed", e)
					}
				}
			})
		}
	}
}
