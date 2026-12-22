package inventory

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"reflect"
	"testing"

	dr "lsp-trace/internal/describerequest"
)

// Product contract: rejected bytes remain readable for correction after reopen.
// Historical request producers supply test material, not compatibility policy.
func TestRetainedExactRevisionCorrection(t *testing.T) {
	for _, version := range []string{"RETAINED_WORKSPACE_REFERENCE_V3", dr.RetainedDescribeContractV4} {
		t.Run(version, func(t *testing.T) {
			b, _, _ := retainedSample(t, version)
			o, err := New(filepath.Join(t.TempDir(), "run.json"), func(context.Context, Scope) (Batch, error) { return b, nil })
			if err != nil {
				t.Fatal(err)
			}
			run, err := o.Start(t.Context(), Scope{Roots: []string{"controlled"}})
			if err != nil {
				t.Fatal(err)
			}
			ready(t, o, run)
			answer := description("first exact attempt")
			answer.Description = append([]byte(" \n"), answer.Description...)
			var previous *PacketCandidate
			var previousTask Task
			var previousDecision Answer
			var latestRejection *Rejection
			for attempt := 1; attempt <= 3; attempt++ {
				author := retainedTask(t, o, run)
				if _, err = o.Submit(t.Context(), run, author.ID, author.Revision, answer); err != nil {
					t.Fatal(err)
				}
				review := retainedTask(t, o, run)
				q := PacketRequest{Task: review, Members: []string{"helper"}}
				if version == "RETAINED_WORKSPACE_REFERENCE_V3" {
					q.Sections = []PacketSelection{{Section: "shared-context", MemberID: "-"}}
				}
				p := retainedRead(t, o, run, q)
				if !bytes.Equal(packetSections(p)["candidate:"], answer.Description) {
					t.Fatal("raw candidate bytes changed")
				}
				if previous != nil {
					if p.Candidate.ID == previous.ID {
						t.Fatal("new author attempt reused candidate identity")
					}
					if (p.Candidate.SHA256 == previous.SHA256) != (attempt == 2) {
						t.Fatal("identical versus changed raw revision")
					}
					if _, err = o.Submit(t.Context(), run, previousTask.ID, previousTask.Revision, Answer{Actor: previousDecision.Actor, Review: &Decision{Candidate: previous.ID, Approve: true, Reason: "obsolete approval"}}); !errors.Is(err, ErrStale) {
						t.Fatal("obsolete decision admitted", err)
					}
				}
				v, err := o.Read(run, Selection{Evidence: []EvidenceRef{p.Evidence}})
				if err != nil || v.Items[0].Feedback != nil || v.Items[0].Reviewed != nil {
					t.Fatal("rejection contaminated next candidate or premature approval", err)
				}
				decision := retainedReviewer(t, p, b.Evidence[0])
				decision.Review.Approve = attempt == 3
				decision.Review.Reason = fmt.Sprintf(" \nexact feedback attempt %d — no semantic acceptance\t", attempt)
				sameAuthor := decision
				sameAuthor.Actor = answer.Actor
				if _, err = o.Submit(t.Context(), run, review.ID, review.Revision, sameAuthor); !errors.Is(err, ErrInvalid) {
					t.Fatal("author self-review admitted", err)
				}
				if _, err = o.Submit(t.Context(), run, review.ID, review.Revision, decision); err != nil {
					t.Fatal(err)
				}
				previous, previousTask, previousDecision = p.Candidate, review, decision
				v, err = o.Read(run, Selection{Evidence: []EvidenceRef{p.Evidence}})
				if err != nil {
					t.Fatal(err)
				}
				if attempt < 3 && (v.Items[0].Reviewed != nil || v.Items[0].Feedback == nil || v.Items[0].Feedback.Approve) {
					t.Fatal("rejection not retained")
				}
				if attempt == 3 {
					if v.Items[0].Reviewed == nil || !bytes.Equal(v.Items[0].Reviewed.Description, answer.Description) {
						t.Fatal("approved revision not frozen")
					}
					ref := p.Evidence
					last, err := o.Read(run, Selection{Rejection: &ref})
					if err != nil || !reflect.DeepEqual(last.Rejection, latestRejection) {
						t.Fatal("approval replaced latest rejection", err)
					}
				}
				if attempt < 3 {
					o, err = Reopen(o.path)
					if err != nil {
						t.Fatal(err)
					}
					// RunID-only discovery, then explicit rejection read without source/history dump.
					index, err := o.Read(run, Selection{Index: &PageRequest{Size: 1}})
					if err != nil {
						t.Fatal(err)
					}
					ref := index.Index[0].Evidence
					rejected, err := o.Read(run, Selection{Rejection: &ref})
					if err != nil {
						t.Fatal(err)
					}
					if rejected.Rejection == nil || !bytes.Equal(rejected.Rejection.Candidate.Description, answer.Description) || rejected.Rejection.Candidate.ID != p.Candidate.ID || rejected.Rejection.Candidate.Revision != author.Revision || !reflect.DeepEqual(rejected.Rejection.Feedback, *decision.Review) {
						t.Fatal("latest rejection exact bytes and feedback unavailable after reopen/discovery")
					}
					latestRejection = rejected.Rejection
					if len(rejected.Items) != 0 || len(rejected.Index) != 0 || rejected.Packet != nil || rejected.Next != nil {
						t.Fatal("rejection read dumped source or task work")
					}
					authorPacket := retainedRead(t, o, run, PacketRequest{Task: index.Index[0].Task})
					if authorPacket.RejectionReading == nil || !reflect.DeepEqual(*authorPacket.RejectionReading, Selection{Rejection: &ref}) {
						t.Fatal("author packet missing explicit rejection link")
					}
					for _, part := range authorPacket.Parts {
						if part.Section == "candidate" || part.Section == "feedback" {
							t.Fatal("author packet automatically dumped rejection")
						}
					}
					if receipt, err := o.Submit(t.Context(), run, author.ID, author.Revision, answer); err != nil || !receipt.Duplicate {
						t.Fatal("reopened exact author retry", err)
					}
					if receipt, err := o.Submit(t.Context(), run, review.ID, review.Revision, decision); err != nil || !receipt.Duplicate {
						t.Fatal("reopened exact decision retry", err)
					}
				}
				if attempt == 2 {
					answer.Description = description("changed exact attempt").Description
				}
			}
		})
	}
}
