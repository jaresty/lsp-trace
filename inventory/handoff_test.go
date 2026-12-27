package inventory

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPacketOnlyEvidenceContract(t *testing.T) {
	b, deps, _ := sourceBatch(t)
	o, run, v := startGroupFixture(t, b, deps, nil)
	task := v.Index[0].Task
	for _, role := range []string{"describe", "review"} {
		got, err := o.ReadContext(context.Background(), run, Selection{Packet: &PacketRequest{Task: task}})
		if err != nil {
			t.Fatal(err)
		}
		for _, text := range []string{got.Packet.Instructions, string(got.Packet.Parts[0].Content)} {
			for _, want := range []string{"sole code-evidence environment", "exported parts", "URIs and source paths are locators", "not permission", "checkout", "raw artifact store", "prior semantic conclusions", "native selections", "missing context", "narrow", "identifier", "CLI", "not a security sandbox"} {
				if !strings.Contains(text, want) {
					t.Errorf("%s instructions missing %q", role, want)
				}
			}
			for _, forbidden := range []string{"Read every record", "Read all selected parts"} {
				if strings.Contains(text, forbidden) {
					t.Errorf("%s instructions demand exhaustive reading", role)
				}
			}
		}
		if got.Packet.Presentation != "root-first-packet-only-v4" {
			t.Error("active instruction revision not bumped")
		}
		if role == "describe" {
			r, err := fixtureSubmit(t, o, context.Background(), run, task.ID, task.Revision, Answer{Actor: "controlled-author", Description: controlledDescription})
			if err != nil {
				t.Fatal(err)
			}
			task = r.Current.Task
		}
	}
}

func TestReceiptCurrentRecord(t *testing.T) {
	b, deps, _ := sourceBatch(t)
	o, run, v := startGroupFixture(t, b, deps, nil)
	ctx := context.Background()
	original := v.Index[0].Task
	answer := Answer{Actor: "author", Description: controlledDescription}
	r, err := fixtureSubmit(t, o, ctx, run, original.ID, original.Revision, answer)
	if err != nil || r.Current == nil || r.Current.Task.Kind != "review" || r.Current.CandidateID == "" || r.Current.Evidence != original.Evidence {
		t.Fatalf("describe binding: %+v %v", r, err)
	}
	review := *r.Current
	r, err = fixtureSubmit(t, o, ctx, run, review.Task.ID, review.Task.Revision, Answer{Actor: "reviewer", Review: &Decision{Candidate: review.CandidateID, Reason: "controlled revision"}})
	if err != nil || r.Current == nil || r.Current.Task.Kind != "describe" || r.Current.Task.Revision != original.Revision+1 || !r.Current.Pending || r.Current.CandidateID != "" {
		t.Fatalf("revise binding: %+v %v", r, err)
	}
	next := *r.Current
	retry, err := fixtureSubmit(t, o, ctx, run, original.ID, original.Revision, answer)
	if err != nil || !retry.Duplicate || retry.Current == nil || *retry.Current != next {
		t.Fatalf("current retry: %+v %v", retry, err)
	}
	r, err = fixtureSubmit(t, o, ctx, run, next.Task.ID, next.Task.Revision, answer)
	if err != nil {
		t.Fatal(err)
	}
	review = *r.Current
	r, err = fixtureSubmit(t, o, ctx, run, review.Task.ID, review.Task.Revision, Answer{Actor: "reviewer", Review: &Decision{Candidate: review.CandidateID, Approve: true, Reason: "controlled approval"}})
	if err != nil || r.Current == nil || r.Current.ReviewedRevision != review.Task.Revision || r.Current.Pending {
		t.Fatalf("approved binding: %+v %v", r, err)
	}
	approved := *r.Current
	if err := o.Cancel(run); err != nil {
		t.Fatal(err)
	}
	retry, err = fixtureSubmit(t, o, ctx, run, original.ID, original.Revision, answer)
	if err != nil || !retry.Duplicate || retry.Current == nil || *retry.Current != approved {
		t.Fatalf("canceled duplicate: %+v %v", retry, err)
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	retry, err = fixtureSubmit(t, o, canceled, run, original.ID, original.Revision, answer)
	if !errors.Is(err, context.Canceled) || retry.Current != nil {
		t.Fatal("canceled context exposed binding", retry, err)
	}
}

func TestReceiptFailedSaveHasNoCurrent(t *testing.T) {
	b, deps, _ := sourceBatch(t)
	o, run, v := startGroupFixture(t, b, deps, nil)
	task := v.Index[0].Task
	token, err := fixtureAssignment(t, o, run, task.ID, "author")
	if err != nil {
		t.Fatal("claim control", err)
	}
	// Ordinary Submit save failure after successful acquisition: destination is a directory.
	blocked := filepath.Join(t.TempDir(), "blocked")
	if err := os.Mkdir(blocked, 0700); err != nil {
		t.Fatal(err)
	}
	o.path = blocked
	r, err := o.Submit(context.Background(), run, task.ID, task.Revision, Answer{Assignment: token, Actor: "author", Description: controlledDescription})
	if err == nil || r.Current != nil || len(o.state.Submissions) != 0 {
		t.Fatalf("failed persistence exposed binding: %+v %v", r, err)
	}
	if len(o.state.Assignments) != 1 || o.state.Assignments[0].Disposition != "active" || r.Assignment != o.state.Assignments[0].ID {
		t.Fatal("test did not reach claimed Submit save failure")
	}
	var renameError *os.LinkError
	if !errors.As(err, &renameError) || renameError.Op != "rename" || renameError.New != blocked {
		t.Fatalf("expected Submit snapshot rename failure, got %v", err)
	}
}

// Complements the CLI's injected persistence seam with the real Owner save/read
// boundary. Only controlled fixture inventory is used.
func TestReceiptPostSubmissionReadFailure(t *testing.T) {
	for _, failure := range []string{"cancel-after-save", "read-admission"} {
		t.Run(failure, func(t *testing.T) {
			b, deps, _ := sourceBatch(t)
			o, run, v := startGroupFixture(t, b, deps, nil)
			task := v.Index[0].Task
			answer := Answer{Actor: "author", Description: controlledDescription}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			r, err := fixtureSubmit(t, o, ctx, run, task.ID, task.Revision, answer)
			if err != nil || r.Current == nil {
				t.Fatalf("submission failed: %+v %v", r, err)
			}
			committed, err := os.ReadFile(o.path)
			if err != nil {
				t.Fatal(err)
			}
			selection := Selection{}
			if failure == "cancel-after-save" {
				cancel()
			} else {
				// Empty/grouping views use metadata only; a native packet read
				// requires reference admission. This is a supplementary API check,
				// not a claim that the CLI's empty view reads source objects.
				o.references = nil
				selection.Packet = &PacketRequest{Task: r.Current.Task}
			}
			if _, err := o.ReadContext(ctx, run, selection); err == nil {
				t.Fatal("post-submission read unexpectedly succeeded")
			}
			after, err := os.ReadFile(o.path)
			if err != nil || string(after) != string(committed) {
				t.Fatal("failed read changed persisted submission", err)
			}
			reopened, err := ReopenReferenceContext(context.Background(), o.path, deps)
			if err != nil {
				t.Fatal(err)
			}
			retry, err := fixtureSubmit(t, reopened, context.Background(), run, task.ID, task.Revision, answer)
			if err != nil || !retry.Duplicate || retry.Current == nil || *retry.Current != *r.Current {
				t.Fatalf("durable acceptance lost: %+v %v", retry, err)
			}
		})
	}
}

func TestRootFirstActualCommunity(t *testing.T) {
	b, deps, _ := sourceBatch(t)
	o, run, v := startGroupFixture(t, b, deps, nil)
	got, err := o.ReadContext(context.Background(), run, Selection{Packet: &PacketRequest{Task: v.Index[0].Task}})
	if err != nil {
		t.Fatal(err)
	}
	roots := map[string]bool{}
	for _, id := range got.Packet.Roots {
		roots[id] = true
	}
	found := false
	for _, p := range got.Packet.Parts {
		if p.Section == "member" {
			found = true
			if !roots[p.MemberID] {
				t.Fatal("first source is not a root")
			}
			break
		}
	}
	if !found {
		t.Fatal("default page lacks root source")
	}
}
