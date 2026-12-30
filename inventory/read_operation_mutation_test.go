package inventory

import (
	"context"
	"fmt"
	"reflect"
	"testing"
)

// Kept under TestReadOperationAuthority so the existing qualification root owns
// the mutation-lifetime regression. Count only delivery, not Submit's admission.
func checkReadOperationMutationBoundary(t *testing.T) {
	for _, mode := range []string{"unchanged", "claim", "claim-retry", "existing-claim-retry", "description", "review", "release", "cancel", "waiting", "multiple-claims"} {
		t.Run(mode, func(t *testing.T) {
			b, deps, _ := captureLifecycleBatch(t)
			original, run, index := startGroupFixture(t, b, deps, nil)
			ctx := context.Background()
			var existing Work
			var receipt Receipt
			var err error
			task := index.Index[0].Task
			if mode == "existing-claim-retry" || mode == "release" {
				existing, err = original.AcquireWork(ctx, run, "worker", "claim")
				if err != nil || existing.Assignment == nil {
					t.Fatal(existing, err)
				}
			}
			if mode == "review" {
				receipt, err = fixtureSubmit(t, original, ctx, run, task.ID, task.Revision, Answer{Actor: "author", Description: controlledDescription})
				if err != nil {
					t.Fatal(err)
				}
				task = receipt.Current.Task
			}
			if mode == "waiting" {
				for i, entry := range index.Index {
					work, err := original.AcquireTask(ctx, run, "worker", fmt.Sprint("reserved-", i), entry.Task)
					if err != nil || work.Disposition != "assignment" {
						t.Fatal(work, err)
					}
				}
			}
			owner, operation, err := ReopenReferenceReadContext(ctx, original.path, deps)
			if err != nil {
				t.Fatal(err)
			}
			selection := Selection{Structure: true} // Still requests full admission after cancel.
			wantAdmissions := 1
			switch mode {
			case "unchanged":
				wantAdmissions = 0
			case "claim", "claim-retry", "existing-claim-retry":
				work, err := owner.AcquireWork(ctx, run, "worker", "claim")
				if err != nil || work.Disposition != "assignment" || work.Selection == nil {
					t.Fatal(work, err)
				}
				if mode == "claim-retry" {
					retry, err := owner.AcquireWork(ctx, run, "worker", "claim")
					if err != nil || !reflect.DeepEqual(work, retry) {
						t.Fatal("claim retry changed", err)
					}
				}
				if mode == "existing-claim-retry" && !reflect.DeepEqual(work, existing) {
					t.Fatal("existing claim replay changed")
				}
				selection = *work.Selection
				wantAdmissions = 0
			case "description":
				receipt, err = fixtureSubmit(t, owner, ctx, run, task.ID, task.Revision, Answer{Actor: "author", Description: controlledDescription})
				if err != nil {
					t.Fatal(err)
				}
				selection = Selection{Packet: &PacketRequest{Task: receipt.Current.Task, Page: PageRequest{Size: 12}}}
			case "review":
				_, err = fixtureSubmit(t, owner, ctx, run, task.ID, task.Revision, Answer{Actor: "reviewer", Review: &Decision{Candidate: receipt.Current.CandidateID, Approve: true, Reason: "controlled"}})
				if err != nil {
					t.Fatal(err)
				}
			case "release":
				work, err := owner.ReleaseWork(ctx, run, existing.Assignment.ID, "worker")
				if err != nil || work.Disposition != "released" {
					t.Fatal(work, err)
				}
			case "cancel":
				if err := owner.Cancel(run); err != nil {
					t.Fatal(err)
				}
			case "waiting":
				work, err := owner.AcquireWork(ctx, run, "poller", "poll")
				if err != nil || work.Disposition != "waiting" {
					t.Fatal(work, err)
				}
			case "multiple-claims":
				for i, entry := range index.Index[:2] {
					work, err := owner.AcquireTask(ctx, run, "worker", fmt.Sprint("claim-", i), entry.Task)
					if err != nil || work.Disposition != "assignment" {
						t.Fatal(work, err)
					}
				}
			}
			count := 0
			testHookReferenceReaderFor = func() { count++ }
			defer func() { testHookReferenceReaderFor = nil }()
			got, err := operation.ReadContext(ctx, run, selection)
			if err != nil {
				t.Fatal(err)
			}
			if count != wantAdmissions {
				t.Errorf("%s delivery full admissions = %d, want %d", mode, count, wantAdmissions)
			}
			if mode == "description" && (got.Packet == nil || got.Packet.Candidate == nil) {
				t.Fatal("current candidate missing")
			}
			want, err := owner.ReadContext(ctx, run, selection)
			if err != nil || !reflect.DeepEqual(got, want) {
				t.Fatal("fresh read differs", err)
			}
			if count != wantAdmissions+1 {
				t.Errorf("ordinary read count = %d, want %d", count, wantAdmissions+1)
			}
		})
	}
}
