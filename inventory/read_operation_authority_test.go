package inventory

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"reflect"
	"testing"
)

func TestReadOperationContinuation(t *testing.T) {
	b, deps, _ := captureLifecycleBatch(t)
	original, run, index := startGroupFixture(t, b, deps, nil)
	ctx := context.Background()
	q := Selection{Packet: &PacketRequest{Task: index.Index[0].Task, Page: PageRequest{Size: 3}}}
	pages := 0
	for {
		owner, operation, err := ReopenReferenceReadContext(ctx, original.path, deps)
		if err != nil {
			t.Fatal(err)
		}
		got, err := operation.ReadContext(ctx, run, q)
		if err != nil {
			t.Fatal(err)
		}
		want, err := owner.ReadContext(ctx, run, q)
		if err != nil {
			t.Fatal(err)
		}
		a, _ := json.Marshal(got)
		z, _ := json.Marshal(want)
		if !bytes.Equal(a, z) {
			t.Fatal("continuation payload/cursor bytes differ")
		}
		pages++
		if got.Page.Next == "" {
			break
		}
		q.Packet.Page.After = got.Page.Next
		q.Packet.Page.Size = 12
	}
	if pages < 2 {
		t.Fatal("fixture did not continue")
	}
}

func TestReadOperationAuthority(t *testing.T) {
	t.Run("mutation-boundary", checkReadOperationMutationBoundary)
	for _, mode := range []string{"task", "selector", "candidate", "current-candidate", "canceled"} {
		t.Run(mode, func(t *testing.T) {
			b, deps, _ := captureLifecycleBatch(t)
			original, run, index := startGroupFixture(t, b, deps, nil)
			ctx := context.Background()
			task := index.Index[0].Task
			if mode == "candidate" {
				receipt, err := fixtureSubmit(t, original, ctx, run, task.ID, task.Revision, Answer{Actor: "author", Description: controlledDescription})
				if err != nil {
					t.Fatal(err)
				}
				task = receipt.Current.Task
			}
			owner, operation, err := ReopenReferenceReadContext(ctx, original.path, deps)
			if err != nil {
				t.Fatal(err)
			}
			q := Selection{Packet: &PacketRequest{Task: task, Page: PageRequest{Size: 1}}}
			first, err := owner.ReadContext(ctx, run, q)
			if err != nil {
				t.Fatal(err)
			}
			q.Packet.Page.After = first.Page.Next
			wantErr := error(ErrStale)
			switch mode {
			case "selector":
				q.Packet.Members = []string{first.Packet.Members[0]}
			case "task":
				q.Packet.Task.Revision++
			case "candidate":
				receipt, err := fixtureSubmit(t, owner, ctx, run, task.ID, task.Revision, Answer{Actor: "reviewer", Review: &Decision{Candidate: first.Packet.Candidate.ID, Approve: false, Reason: "controlled revision"}})
				if err != nil {
					t.Fatal(err)
				}
				next := receipt.Current.Task
				receipt, err = fixtureSubmit(t, owner, ctx, run, next.ID, next.Revision, Answer{Actor: "author", Description: controlledDescription})
				if err != nil {
					t.Fatal(err)
				}
				q.Packet.Task = receipt.Current.Task // old candidate cursor, current task
			case "current-candidate":
				receipt, err := fixtureSubmit(t, owner, ctx, run, task.ID, task.Revision, Answer{Actor: "author", Description: controlledDescription})
				if err != nil {
					t.Fatal(err)
				}
				q.Packet.Task = receipt.Current.Task
				q.Packet.Page.After = ""
				q.Packet.Page.Size = 12
				wantErr = nil
			case "canceled":
				if err := owner.Cancel(run); err != nil {
					t.Fatal(err)
				}
				wantErr = ErrCanceled
			}
			count := 0
			if mode == "current-candidate" {
				testHookReferenceReaderFor = func() { count++ }
				defer func() { testHookReferenceReaderFor = nil }()
			}
			got, fastErr := operation.ReadContext(ctx, run, q)
			if mode == "current-candidate" && count != 1 {
				t.Errorf("post-description delivery full admissions = %d, want 1", count)
			}
			want, freshErr := owner.ReadContext(ctx, run, q)
			if wantErr != nil {
				if !errors.Is(fastErr, wantErr) || !errors.Is(freshErr, wantErr) || fastErr.Error() != freshErr.Error() || !reflect.DeepEqual(got, View{}) {
					t.Fatalf("authority refusal: fast=%v ordinary=%v want=%v", fastErr, freshErr, wantErr)
				}
			} else if fastErr != nil || freshErr != nil || !reflect.DeepEqual(got, want) || got.Packet.Candidate == nil {
				t.Fatal("did not replay current candidate", fastErr, freshErr)
			}
		})
	}
}

func TestReadOperationClaimBoundary(t *testing.T) {
	b, deps, _ := captureLifecycleBatch(t)
	objects := &operationObjects{ReferenceObjects: deps.Objects}
	deps.Objects = objects
	original, run, _ := startGroupFixture(t, b, deps, nil)
	ctx := context.Background()
	owner, operation, err := ReopenReferenceReadContext(ctx, original.path, deps)
	if err != nil {
		t.Fatal(err)
	}
	work, err := owner.AcquireWork(ctx, run, "worker", "request")
	if err != nil || work.Selection == nil {
		t.Fatal(work, err)
	}
	raw, err := os.ReadFile(owner.path)
	if err != nil {
		t.Fatal(err)
	}
	var committed envelope
	if err := json.Unmarshal(raw, &committed); err != nil {
		t.Fatal(err)
	}
	if len(committed.State.Assignments) != 1 || committed.State.Assignments[0].ID != work.Assignment.ID {
		t.Fatal("claim not persisted before delivery")
	}
	objects.target = operation.reader.resolved[0]
	objects.fault = "missing"
	if _, err := operation.ReadContext(ctx, run, *work.Selection); err == nil {
		t.Fatal("failed delivery accepted")
	}
	after, err := os.ReadFile(owner.path)
	if err != nil || !bytes.Equal(raw, after) {
		t.Fatal("delivery failure changed committed claim", err)
	}
	objects.fault = ""
	retry, err := owner.AcquireWork(ctx, run, "worker", "request")
	if err != nil || retry.Assignment.ID != work.Assignment.ID {
		t.Fatal("claim retry changed fence", err)
	}
	// A successful operation read cannot authorize either a later description or
	// review when a mandatory source becomes unavailable.
	for _, role := range []string{"describe", "review"} {
		owner, operation, err = ReopenReferenceReadContext(ctx, original.path, deps)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := operation.ReadContext(ctx, run, *retry.Selection); err != nil {
			t.Fatal(err)
		}
		var selected ReferenceMember
		for _, member := range owner.state.Partition.Members {
			if member.Source != nil {
				objects.target = *member.Source
				selected = member
				break
			}
		}
		answer := Answer{Actor: retry.Assignment.Worker, Assignment: retry.Assignment.ID}
		if role == "describe" {
			answer.Description = controlledDescription
		} else {
			items, err := replay(owner.state)
			if err != nil {
				t.Fatal(err)
			}
			for _, item := range items {
				if item.Task == retry.Assignment.Task {
					answer.Review = &Decision{Candidate: item.Candidate.ID, Approve: true, Reason: "controlled"}
				}
			}
		}
		task := retry.Assignment.Task
		before, err := os.ReadFile(owner.path)
		if err != nil {
			t.Fatal(err)
		}
		restore := captureSourceFault(t, selected, "missing")
		defer restore()
		if _, err := owner.Submit(ctx, run, task.ID, task.Revision, answer); err == nil {
			t.Fatalf("%s borrowed delivered source admission", role)
		}
		after, err := os.ReadFile(owner.path)
		if err != nil || !bytes.Equal(before, after) {
			t.Fatal("refused submission mutated state", err)
		}
		restore()
		receipt, err := owner.Submit(ctx, run, task.ID, task.Revision, answer)
		if err != nil {
			t.Fatal(err)
		}
		if role == "describe" {
			retry, err = owner.AcquireTask(ctx, run, "reviewer", "review-request", receipt.Current.Task)
			if err != nil || retry.Selection == nil {
				t.Fatal(retry, err)
			}
		}
	}
}

func TestReadOperationImmutableBinding(t *testing.T) {
	b, deps, _ := captureLifecycleBatch(t)
	original, run, index := startGroupFixture(t, b, deps, nil)
	ctx := context.Background()
	for _, field := range []string{"scope", "batch", "partition", "range"} {
		t.Run(field, func(t *testing.T) {
			owner, operation, err := ReopenReferenceReadContext(ctx, original.path, deps)
			if err != nil {
				t.Fatal(err)
			}
			switch field {
			case "scope":
				owner.state.Scope.Roots[0] = "changed"
			case "batch":
				owner.state.Batch.Reference.Failure = "changed"
			case "partition":
				owner.state.Partition.Roots[0].Endpoint = "changed"
			case "range":
				owner.state.Partition.Members[0].Range.End.Line += 100000
			}
			count := 0
			testHookReferenceReaderFor = func() { count++ }
			defer func() { testHookReferenceReaderFor = nil }()
			q := Selection{Packet: &PacketRequest{Task: index.Index[0].Task}}
			_, fastErr := operation.ReadContext(ctx, run, q)
			_, freshErr := owner.ReadContext(ctx, run, q)
			if count != 2 || fastErr == nil || freshErr == nil || fastErr.Error() != freshErr.Error() {
				t.Fatalf("changed immutable inputs reused: admissions=%d fast=%v ordinary=%v", count, fastErr, freshErr)
			}
		})
	}
}
