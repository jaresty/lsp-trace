package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"lsp-trace/internal/sourceobject"
	inv "lsp-trace/inventory"
)

func TestInventoryReferenceSubmissionSelectedDependencies(t *testing.T) {
	f := newReferenceFixture(t)
	task := f.first(t)
	var root inv.ReferenceMember
	for _, target := range f.batch.Reference.Tasks {
		if target.Ref == task.Evidence {
			for _, m := range f.batch.Reference.Members {
				if m.ID == target.Root {
					root = m
				}
			}
		}
	}
	if root.Source == nil {
		t.Fatal("missing root")
	}
	var contextMember inv.ReferenceMember
	for _, m := range f.batch.Reference.Members {
		if m.Source != nil && *m.Source != *root.Source && m.Source.ByteLength > 0 {
			contextMember = m
			break
		}
	}
	if contextMember.Source == nil {
		t.Fatal("missing independent context")
	}
	objectPath := func(id sourceobject.Identity) string {
		return filepath.Join(f.root, strings.TrimPrefix(id.Digest, "sha256:"))
	}
	contextPath := objectPath(*contextMember.Source)
	contextRaw, err := os.ReadFile(contextPath)
	if err != nil {
		t.Fatal(err)
	}
	answer := inv.Answer{Actor: "author", Description: []byte(" {\"verdict\":\"COMPLETE\",\"target_role\":\"controlled function\",\"consumer_need\":{\"status\":\"UNRESOLVED\",\"value\":\"\"},\"provided_behavior\":{\"value\":\"declares a function\",\"consumer_relative\":false},\"boundary_contribution\":\"fixture\",\"limitations\":[\"not semantic acceptance\"]} \n")}
	if err = os.Remove(contextPath); err != nil {
		t.Fatal(err)
	}
	required := answer
	required.ReferenceMembers = []string{contextMember.ID}
	if _, err = f.owner.Submit(context.Background(), f.run, task.ID, task.Revision, required); !sourceobject.IsCode(err, sourceobject.CodeMissing) {
		t.Fatal("missing declared context accepted", err)
	}
	// A root-only candidate is independent of this missing source object.
	f.store.reset()
	if _, err = f.owner.Submit(context.Background(), f.run, task.ID, task.Revision, answer); err != nil {
		t.Fatal("unrelated source required for root-only submission", err)
	}
	if f.store.gets[*contextMember.Source] != 0 {
		t.Fatal("unrelated source read during submission")
	}
	index := f.read(t, inv.Selection{Index: &inv.PageRequest{Size: 100}})
	var reviewTask inv.Task
	for _, entry := range index.Index {
		if entry.Evidence == task.Evidence {
			reviewTask = entry.Task
		}
	}
	review := f.packet(t, reviewTask, nil)
	reject := inv.Answer{Actor: "reviewer", Review: &inv.Decision{Candidate: review.Packet.Candidate.ID, Approve: false, Reason: "declare claim-critical context"}}
	if _, err = f.owner.Submit(context.Background(), f.run, reviewTask.ID, reviewTask.Revision, reject); err != nil {
		t.Fatal("unrelated source required for root-only review", err)
	}
	index = f.read(t, inv.Selection{Index: &inv.PageRequest{Size: 100}})
	for _, entry := range index.Index {
		if entry.Evidence == task.Evidence {
			task = entry.Task
		}
	}
	if err = os.WriteFile(contextPath, contextRaw, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = f.owner.Submit(context.Background(), f.run, task.ID, task.Revision, required); err != nil {
		t.Fatal(err)
	}
	f.owner, err = inv.ReopenReference(f.path, f.deps)
	if err != nil {
		t.Fatal(err)
	}
	index = f.read(t, inv.Selection{Index: &inv.PageRequest{Size: 100}})
	var candidate string
	for _, entry := range index.Index {
		if entry.Evidence == task.Evidence {
			reviewTask = entry.Task
			candidate = entry.CandidateID
		}
	}
	approve := inv.Answer{Actor: "reviewer", Review: &inv.Decision{Candidate: candidate, Approve: true, Reason: "controlled protocol only"}}
	if err = os.Remove(contextPath); err != nil {
		t.Fatal(err)
	}
	if _, err = f.owner.Read(f.run, inv.Selection{Packet: &inv.PacketRequest{Task: reviewTask}}); !sourceobject.IsCode(err, sourceobject.CodeMissing) {
		t.Fatal("review packet omitted candidate dependency", err)
	}
	if _, err = f.owner.Submit(context.Background(), f.run, reviewTask.ID, reviewTask.Revision, approve); !sourceobject.IsCode(err, sourceobject.CodeMissing) {
		t.Fatal("review trusted prior validation", err)
	}
	if err = os.WriteFile(contextPath, []byte("changed"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = f.owner.Submit(context.Background(), f.run, reviewTask.ID, reviewTask.Revision, approve); !sourceobject.IsCode(err, sourceobject.CodeCorrupt) {
		t.Fatal("review accepted corrupt context", err)
	}
	if err = os.WriteFile(contextPath, contextRaw, 0600); err != nil {
		t.Fatal(err)
	}
	review = f.packet(t, reviewTask, nil)
	if len(review.Packet.Candidate.ReferenceMembers) != 1 || review.Packet.Candidate.ReferenceMembers[0] != contextMember.ID {
		t.Fatal("candidate context identity lost")
	}
	var exact []byte
	for _, part := range review.Packet.Parts {
		if part.Section == "candidate" {
			exact = append(exact, part.Content...)
		}
	}
	if !bytes.Equal(exact, answer.Description) {
		t.Fatal("candidate bytes changed")
	}
	rootPath := objectPath(*root.Source)
	rootRaw, err := os.ReadFile(rootPath)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Remove(rootPath); err != nil {
		t.Fatal(err)
	}
	if _, err = f.owner.Submit(context.Background(), f.run, reviewTask.ID, reviewTask.Revision, approve); !sourceobject.IsCode(err, sourceobject.CodeMissing) {
		t.Fatal("root dependency not mandatory", err)
	}
	if err = os.WriteFile(rootPath, rootRaw, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = f.owner.Submit(context.Background(), f.run, reviewTask.ID, reviewTask.Revision, approve); err != nil {
		t.Fatal(err)
	}
}
