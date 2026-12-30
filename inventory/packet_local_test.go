package inventory

import (
	"bytes"
	"context"
	"errors"
	"os"
	"reflect"
	"testing"

	"lsp-trace/internal/readablejson"
)

func TestPacketContinuationTaskLocal(t *testing.T) {
	b, deps, _ := sourceBatch(t)
	o, run, v := startGroupFixture(t, b, deps, nil)
	ctx := context.Background()
	selected, other := v.Index[0].Task, v.Index[1].Task
	q := PacketRequest{Task: selected, Page: PageRequest{Size: 1}}
	first, err := o.ReadContext(ctx, run, Selection{Packet: &q})
	if err != nil || first.Page.Next == "" {
		t.Fatal("first page", err)
	}
	q.Page.After = first.Page.Next
	control, err := o.ReadContext(ctx, run, Selection{Packet: &q})
	if err != nil {
		t.Fatal(err)
	}
	check := func(label string) {
		t.Helper()
		reopened, err := ReopenReferenceContext(ctx, o.path, deps)
		if err != nil {
			t.Fatal(err)
		}
		got, err := reopened.ReadContext(ctx, run, Selection{Packet: &q})
		if err != nil {
			t.Errorf("%s invalidated unrelated packet: %v", label, err)
			return
		}
		if !reflect.DeepEqual(got.Packet, control.Packet) || !reflect.DeepEqual(got.Page, control.Page) {
			t.Errorf("%s changed selected packet", label)
		}
	}
	receipt, err := fixtureSubmit(t, o, ctx, run, other.ID, other.Revision, Answer{Actor: "other-author", Description: controlledDescription})
	if err != nil {
		t.Fatal(err)
	}
	check("description")
	review := receipt.Current.Task
	_, err = fixtureSubmit(t, o, ctx, run, review.ID, review.Revision, Answer{Actor: "other-reviewer", Review: &Decision{Candidate: receipt.Current.CandidateID, Approve: true, Reason: "controlled"}})
	if err != nil {
		t.Fatal(err)
	}
	check("review")
	claim, err := o.AcquireTask(ctx, run, "third", "claim", v.Index[2].Task)
	if err != nil {
		t.Fatal(err)
	}
	check("claim")
	if _, err = o.ReleaseWork(ctx, run, claim.Assignment.ID, "third"); err != nil {
		t.Fatal(err)
	}
	check("release")
	for _, changed := range []PacketRequest{
		{Task: selected, Members: []string{first.Packet.Members[0]}, Page: q.Page},
		{Task: selected, Sections: []PacketSelection{{Section: "member", MemberID: first.Packet.Members[0]}}, Page: q.Page},
	} {
		if _, err := o.ReadContext(ctx, run, Selection{Packet: &changed}); !errors.Is(err, ErrStale) {
			t.Errorf("selector change accepted: %v", err)
		}
	}
	if _, err := fixtureSubmit(t, o, ctx, run, selected.ID, selected.Revision, Answer{Actor: "selected-author", Description: controlledDescription}); err != nil {
		t.Fatal(err)
	}
	if _, err := o.ReadContext(ctx, run, Selection{Packet: &q}); !errors.Is(err, ErrStale) {
		t.Errorf("selected transition accepted: %v", err)
	}
	items, err := replay(o.state)
	if err != nil {
		t.Fatal(err)
	}
	q = PacketRequest{Task: items[0].Task, Page: PageRequest{Size: 1}}
	first, err = o.ReadContext(ctx, run, Selection{Packet: &q})
	if err != nil {
		t.Fatal(err)
	}
	q.Page.After = first.Page.Next
	control, err = o.ReadContext(ctx, run, Selection{Packet: &q})
	if err != nil {
		t.Fatal(err)
	}
	third := v.Index[2].Task
	if _, err = fixtureSubmit(t, o, ctx, run, third.ID, third.Revision, Answer{Actor: "third-author", Description: controlledDescription}); err != nil {
		t.Fatal(err)
	}
	check("review packet during another description")
}

// A previously issued cursor is not a cached source-admission verdict.
func TestPacketContinuationFreshSourceValidation(t *testing.T) {
	b, deps, _ := captureLifecycleBatch(t)
	objects := &changingSelectedObjects{ReferenceObjects: deps.Objects}
	deps.Objects = objects
	o, run, v := startGroupFixture(t, b, deps, nil)
	q := PacketRequest{Task: v.Index[0].Task, Page: PageRequest{Size: 1}}
	first, err := o.ReadContext(context.Background(), run, Selection{Packet: &q})
	if err != nil || first.Page.Next == "" {
		t.Fatal(err)
	}
	var selected ReferenceMember
	for _, m := range o.state.Partition.Members {
		if m.ID == first.Packet.Members[0] && m.Source != nil {
			objects.blocked = *m.Source
			selected = m
		}
	}
	if objects.blocked.Digest == "" {
		t.Fatal("missing source control")
	}
	before, err := os.ReadFile(o.path)
	if err != nil {
		t.Fatal(err)
	}
	restore := captureSourceFault(t, selected, "missing")
	defer restore()
	q.Page.After = first.Page.Next
	if _, err := o.ReadContext(context.Background(), run, Selection{Packet: &q}); err == nil {
		t.Fatal("cursor bypassed fresh selected source validation")
	}
	after, err := os.ReadFile(o.path)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("failed read changed snapshot", err)
	}
	restore()
	if _, err := o.ReadContext(context.Background(), run, Selection{Packet: &q}); err != nil {
		t.Fatal("restored source", err)
	}
}

// Changes to actual presentation/dependency inputs must stale even if Task stays
// the same. This tests the fingerprint separately from snapshot admission (which
// rejects inconsistent persisted bindings before packetView).
func TestPacketRevisionDependencies(t *testing.T) {
	s := snapshot{Run: "run", Batch: Batch{Reference: &SourceReference{}}, Partition: &preparationDocument{StructureSHA256: digest([]byte("partition"))}}
	q := PacketRequest{Task: Task{ID: "task", Kind: "review", Revision: 1, Evidence: "evidence"}}
	p := Packet{Presentation: packetPresentationRevision, Task: q.Task, InputSHA256: digest([]byte("input")), Candidate: &PacketCandidate{ID: "candidate", SHA256: digest(controlledDescription)}}
	e := Evidence{Trace: []byte("selected source and reference bindings")}
	r := &Rejection{Feedback: Decision{Reason: "feedback"}}
	parts := []PacketPart{{Section: "member", MemberID: "member", ContentPath: "locator", Status: "COMPLETE", SHA256: digest([]byte("content")), Total: 7, Records: []readablejson.Record{{Path: "path"}}}}
	revision, err := packetRevision(s, q, &p, e, r, parts)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"run", "task", "candidate", "evidence", "bindings", "acquisition", "partition", "members", "selectors", "presentation", "instructions", "section-content", "section-locator", "record-span", "rejection"} {
		t.Run(name, func(t *testing.T) {
			s, q, p, e, r, parts := clone(s), clone(q), clone(p), clone(e), clone(r), clone(parts)
			switch name {
			case "run":
				s.Run = "other"
			case "task":
				q.Task.Revision++
			case "candidate":
				p.Candidate.SHA256 = digest([]byte("changed candidate"))
			case "evidence":
				p.InputSHA256 = digest([]byte("changed input"))
			case "bindings":
				e.Trace = []byte("changed source bindings")
			case "acquisition":
				s.Batch.Reference.Acquisition.ID = "changed"
			case "partition":
				s.Partition.StructureSHA256 = digest([]byte("changed partition"))
			case "members":
				q.Members = []string{"member"}
			case "selectors":
				q.Sections = []PacketSelection{{Section: "member", MemberID: "member"}}
			case "presentation":
				p.Presentation = "previous-presentation"
			case "instructions":
				p.Instructions = "changed instructions"
			case "section-content":
				parts[0].SHA256 = digest([]byte("changed section"))
			case "section-locator":
				parts[0].ContentPath = "changed locator"
			case "record-span":
				parts[0].Records[0].End++
			case "rejection":
				r.Feedback.Reason = "changed feedback"
			}
			changed, err := packetRevision(s, q, &p, e, r, parts)
			if err != nil {
				t.Fatal(err)
			}
			_, _, _, err = pageWindow(PageRequest{After: "packet/" + revision + "/1"}, "packet", changed, 2)
			if !errors.Is(err, ErrStale) {
				t.Fatal("changed dependency accepted old cursor", err)
			}
		})
	}
}
