package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"path/filepath"
	"reflect"
	"testing"

	inv "lsp-trace/inventory"
)

// Qualification is procedural, not semantic acceptance or model independence.
// Each leaf owns its fixture; every product operation is a fresh CLI process.
func TestCaptureInventorySemanticProcesses(t *testing.T) {
	for _, name := range []string{"approve", "reject-repropose"} {
		t.Run(name, func(t *testing.T) { testCaptureSemantic(t, name == "reject-repropose") })
	}
}

func semanticDescription(i int) []byte {
	return []byte(fmt.Sprintf(" \n{\"verdict\":\"COMPLETE\",\"target_role\":\"Controlled contribution %d\",\"consumer_need\":{\"status\":\"UNRESOLVED\",\"value\":\"\"},\"provided_behavior\":{\"value\":\"Captured fixture function contribution\",\"consumer_relative\":false},\"boundary_contribution\":\"Controlled boundary\",\"limitations\":[\"Selected fixture evidence only; global evidence unread; not semantic acceptance\"]}\n ", i))
}

// The existing fixture has two structural records. Keep its resource width;
// a singleton semantic group plus explicit unassigned contribution is valid.
func semanticProposal(members []string, round int) []byte {
	ids, _ := json.Marshal(members)
	return []byte(fmt.Sprintf(" \n{ \"Groups\" : [ { \"id\" : \"selected-contribution\", \"label\" : \"Controlled selected contribution %d\", \"reason\" : \"Provisional boundary hypothesis from reviewed descriptions\", \"members\" : %s } ],\n \"RejectionConditions\" : [\"Reject if exact reviewed contributions do not support this boundary\"], \"Uncertainty\" : \"Global context unread; unassigned contribution not absent; no semantic acceptance\" }\n ", round, ids))
}

func semanticSubmitArgs(p *correctionProcess, w inventoryWorkResult, a inv.Answer) []string {
	p.t.Helper()
	if w.Assignment == nil {
		p.t.Fatal("missing group assignment")
	}
	task := w.Assignment.Task
	return []string{"inventory", "submit", p.dir, string(p.run), string(task.ID), fmt.Sprint(task.Revision), a.Actor, p.input(p.marshal(a))}
}

func semanticAnswer(w inventoryWorkResult, raw []byte, d *inv.Decision) inv.Answer {
	return inv.Answer{Actor: w.Assignment.Worker, Assignment: w.Assignment.ID, Grouping: raw, Review: d}
}

// Independent expected identity comes from the submitted tuple, not group output.
func semanticCandidate(p *correctionProcess, w inventoryWorkResult, raw []byte) inv.Candidate {
	a := semanticAnswer(w, raw, nil)
	s := struct {
		Task     inv.TaskID
		Revision inv.Revision
		Answer   inv.Answer
	}{w.Assignment.Task.ID, w.Assignment.Task.Revision, a}
	return inv.Candidate{ID: correctionDigest(p.marshal(s)), Revision: w.Assignment.Task.Revision, Author: a.Actor, Description: bytes.Clone(raw)}
}

func semanticExactSubmission(p *correctionProcess, w inventoryWorkResult, a inv.Answer) {
	p.t.Helper()
	matches := 0
	for _, raw := range p.history {
		var s struct {
			Task     inv.TaskID
			Revision inv.Revision
			Answer   inv.Answer
		}
		p.decode(raw, &s)
		if s.Task == w.Assignment.Task.ID {
			matches++
			if s.Revision != w.Assignment.Task.Revision || !reflect.DeepEqual(s.Answer, a) {
				p.t.Fatal("exact group submission tuple changed", s)
			}
		}
	}
	if matches != 1 {
		p.t.Fatal("group submission identity cardinality", matches)
	}
}

// Small complete packets avoid re-running slice07's fragment/page-walk matrix.
func semanticReadPacket(p *correctionProcess, w inventoryWorkResult, body []byte, id string) {
	p.t.Helper()
	if w.Assignment == nil || w.View == nil || w.View.Packet == nil || w.View.Page == nil || w.Selection == nil || w.Selection.Packet == nil {
		p.t.Fatal("missing native packet")
	}
	packet, page := w.View.Packet, w.View.Page
	if page.Next != "" || page.Total != len(packet.Parts) {
		p.t.Fatal("explicit limit: fixture packet was not completely delivered", page)
	}
	expected := map[string][]byte{}
	for _, member := range packet.Members {
		b, ok := p.expected[member]
		if !ok {
			p.t.Fatal("unknown fixture member", member)
		}
		expected[member] = b
	}
	if len(expected) == 0 {
		p.t.Fatal("empty source reading")
	}
	if _, err := captureReviewSources(packet.Parts, expected); err != nil {
		p.t.Fatal(err)
	}
	if body == nil {
		if packet.Candidate != nil {
			p.t.Fatal("author packet contains candidate")
		}
		return
	}
	c := packet.Candidate
	if c == nil || c.ID != id || c.Author == w.Assignment.Worker || c.Revision != w.Assignment.Task.Revision || c.SHA256 != correctionDigest(body) || c.Bytes != len(body) {
		p.t.Fatal("description review identity/digest/length", c)
	}
	var got []byte
	for _, part := range packet.Parts {
		if part.Section != "candidate" {
			continue
		}
		if part.Offset != len(got) || part.Total != len(body) || part.SHA256 != correctionDigest(body) {
			p.t.Fatal("candidate fragment binding")
		}
		got = append(got, part.Content...)
	}
	if !bytes.Equal(got, body) {
		p.t.Fatal("exact reviewed candidate bytes missing")
	}
}

// Marshal compacts RawMessage Content without normalizing base64 Description bytes.
func semanticJSONEqual(a, b any) bool {
	x, e := json.Marshal(a)
	y, f := json.Marshal(b)
	return e == nil && f == nil && bytes.Equal(x, y)
}

func semanticDescriptions(got []inv.ReviewedDescription, want []correctionDescriptionTuple) error {
	for _, d := range got {
		if !semanticJSONEqual(d.Content, json.RawMessage(d.Description)) {
			return fmt.Errorf("readable Content differs from exact description for %q", d.Candidate)
		}
	}
	// Reuse the accepted09 independently bound bijection oracle, including its
	// validation of duplicate/unknown tuples. A synthetic single group here only
	// adapts the oracle's input shape; no product evidence is fabricated.
	members := make([]string, len(got))
	for i, d := range got {
		members[i] = d.Candidate
	}
	return correctionGroupDescriptions(inv.GroupRevision{Descriptions: got, Groups: []inv.ReadableGroup{{Group: inv.Group{ID: "oracle", Members: members}, Descriptions: got}}}, want)
}

func semanticReadGrouping(p *correctionProcess, w inventoryWorkResult, task inv.Task, expected []correctionDescriptionTuple, candidate *inv.Candidate) *inv.GroupingView {
	p.t.Helper()
	if w.Assignment == nil || w.Assignment.Task != task || w.Assignment.Target == nil || *w.Assignment.Target != task || w.Selection == nil || !w.Selection.Grouping || w.View == nil || w.View.Grouping == nil || w.View.Page != nil {
		p.t.Fatal("incomplete exact native grouping claim", w)
	}
	g := w.View.Grouping
	if g.Task != task || !reflect.DeepEqual(g.Candidate, candidate) {
		p.t.Fatal("exact group candidate/task mismatch", g)
	}
	if err := semanticDescriptions(g.Unassigned, expected); err != nil {
		p.t.Fatal(err)
	}
	if candidate != nil {
		if candidate.Author == w.Assignment.Worker || g.Proposal == nil {
			p.t.Fatal("self review or missing parsed proposal")
		}
		var want inv.GroupProposal
		p.decode(candidate.Description, &want)
		if !reflect.DeepEqual(*g.Proposal, want) {
			p.t.Fatal("parsed group proposal differs from submitted bytes")
		}
		p.save(fmt.Sprintf("group-candidate-%d.json", candidate.Revision), p.marshal(struct {
			Candidate inv.Candidate
			SHA256    string
			Bytes     int
		}{*candidate, correctionDigest(candidate.Description), len(candidate.Description)}))
	}
	return g
}

func semanticOutcome(g *inv.GroupingView, expected []correctionDescriptionTuple, candidate inv.Candidate, decision inv.Decision, reviewer string, rejected *inv.Rejection) error {
	if g == nil || g.Stale || g.Candidate != nil || g.Proposal != nil || !reflect.DeepEqual(g.Reviewed, &candidate) || !reflect.DeepEqual(g.Feedback, &decision) || !reflect.DeepEqual(g.Rejection, rejected) || len(g.History) != 1 {
		return fmt.Errorf("current/approved/rejected group identity mismatch")
	}
	var proposal inv.GroupProposal
	if err := json.Unmarshal(candidate.Description, &proposal); err != nil || len(proposal.Groups) != 1 || len(proposal.Groups[0].Members) == 0 {
		return fmt.Errorf("expected nonempty proposal")
	}
	h := g.History[0]
	if !reflect.DeepEqual(h.Candidate, candidate) || h.Reviewer != reviewer || h.Decision != decision || !semanticJSONEqual(g.Groups, h.Groups) || len(g.Groups) != 1 || !reflect.DeepEqual(g.Groups[0].Group, proposal.Groups[0]) {
		return fmt.Errorf("approved history candidate/decision/member tuple mismatch")
	}
	if err := correctionGroupDescriptions(h, expected); err != nil {
		return err
	}
	if err := semanticDescriptions(h.Descriptions, expected); err != nil {
		return err
	}
	for _, d := range g.Groups[0].Descriptions {
		if !semanticJSONEqual(d.Content, json.RawMessage(d.Description)) {
			return fmt.Errorf("current member readable Content mismatch")
		}
	}
	assigned := map[string]bool{}
	for _, id := range proposal.Groups[0].Members {
		assigned[id] = true
	}
	var unassigned []correctionDescriptionTuple
	for _, d := range expected {
		if !assigned[d.Candidate] {
			unassigned = append(unassigned, d)
		}
	}
	if len(unassigned) == 0 {
		return fmt.Errorf("fixture must retain explicit unassigned contribution")
	}
	if err := semanticDescriptions(g.Unassigned, unassigned); err != nil {
		return fmt.Errorf("unassigned: %w", err)
	}
	return nil
}

func testCaptureSemantic(t *testing.T, reject bool) {
	p := newCorrectionProcess(t, false)
	initial := p.view(inv.Selection{Index: &inv.PageRequest{Size: 1000}})
	if initial.Page == nil || initial.Page.Next != "" || initial.Page.Total != len(initial.Index) || len(initial.Index) != 2 {
		t.Fatal("expected complete existing two-record capture fixture", initial.Page, len(initial.Index))
	}
	var expected []correctionDescriptionTuple
	for i, it := range initial.Index {
		a := p.acquire("description-author", fmt.Sprintf("semantic-author-%d", i), &it.Task)
		semanticReadPacket(p, a, nil, "")
		raw := semanticDescription(i)
		receipt := p.submit(p.response(a, "describe", "", raw), 1)
		p.exactSubmission(a, raw, nil)
		if receipt.Receipt.Current == nil || receipt.Receipt.Current.Task.Kind != "review" {
			t.Fatal("missing review task")
		}
		cur := receipt.Receipt.Current
		b := p.acquire("description-reviewer", fmt.Sprintf("semantic-review-%d", i), &cur.Task)
		semanticReadPacket(p, b, raw, cur.CandidateID)
		reason := []byte("Controlled selected-evidence review; global context unread; not semantic acceptance.\n")
		p.submit(p.response(b, "approve", cur.CandidateID, reason), 1)
		p.exactSubmission(b, nil, &inv.Decision{Candidate: cur.CandidateID, Approve: true, Reason: string(reason)})
		expected = append(expected, correctionDescriptionTuple{it.Evidence, cur.CandidateID, cur.Task.Revision, bytes.Clone(raw)})
	}
	// These identities and bytes were recorded at initial approval, never derived
	// by accepting self-consistent current or historical grouping output.
	p.save("initial-approval-tuples.json", p.marshal(expected))
	g := p.view(inv.Selection{Grouping: true}).Grouping
	if g == nil || g.Task.Kind != "group-propose" {
		t.Fatal("missing group proposal task")
	}
	var rejected *inv.Rejection
	rounds := 1
	if reject {
		rounds = 2
	}
	var approved inv.Candidate
	var decision inv.Decision
	var reviewer string
	for round := 0; round < rounds; round++ {
		target := g.Task
		a := p.acquire("group-author", fmt.Sprintf("proposal-%d", round), &target)
		semanticReadGrouping(p, a, target, expected, nil)
		raw := semanticProposal([]string{expected[0].Candidate}, round)
		if !reject {
			// Structure IDs, derived evidence references, and reviewed description
			// IDs are three distinct native identities, not interchangeable members.
			structure := p.view(inv.Selection{StructureRead: &inv.StructureRequest{Kind: "communities", Page: inv.PageRequest{Size: 1000}}})
			if structure.Structure == nil || structure.Page == nil || structure.Page.Next != "" || structure.Page.Total != len(structure.Structure.Communities) {
				t.Fatal("explicit limit: structural community rows incomplete")
			}
			community := ""
			for _, row := range structure.Structure.Communities {
				if row.Evidence == expected[0].Evidence {
					community = row.ID
				}
			}
			if community == "" || community == string(expected[0].Evidence) || community == expected[0].Candidate {
				t.Fatal("missing distinct structural/evidence/candidate identities")
			}
			for _, id := range []string{string(expected[0].Evidence), community, "sha256:obsolete-description"} {
				bad := semanticAnswer(a, semanticProposal([]string{id}, round), nil)
				p.refuse("inventory: submission failed: "+inv.ErrStale.Error(), semanticSubmitArgs(p, a, bad)...)
			}
		}
		answer := semanticAnswer(a, raw, nil)
		args := semanticSubmitArgs(p, a, answer)
		p.submit(args, 1)
		semanticExactSubmission(p, a, answer)
		candidate := semanticCandidate(p, a, raw)
		g = p.view(inv.Selection{Grouping: true}).Grouping
		if g == nil || g.Task.Kind != "group-review" || g.Task.Revision != target.Revision || !reflect.DeepEqual(g.Candidate, &candidate) {
			t.Fatal("proposal candidate identity/exact bytes", g)
		}
		reviewTarget := g.Task
		// Native eligibility must block the proposal author, not merely use a label.
		if !reject {
			self := p.acquire("group-author", "self-review", &reviewTarget)
			if self.Disposition != "blocked" || self.Assignment != nil || self.View != nil || self.Selection != nil {
				t.Fatal("self review admitted or delivered")
			}
			p.checkHistory(0)
		}
		reviewer = "group-reviewer"
		b := p.acquire(reviewer, fmt.Sprintf("review-%d", round), &reviewTarget)
		semanticReadGrouping(p, b, reviewTarget, expected, &candidate)
		decision = inv.Decision{Candidate: candidate.ID, Approve: !reject || round == 1, Reason: fmt.Sprintf("Controlled review round %d; selected descriptions only, global evidence unread", round)}
		reviewAnswer := semanticAnswer(b, nil, &decision)
		if !reject {
			bad := reviewAnswer
			wrong := decision
			wrong.Candidate = "wrong-proposal"
			bad.Review = &wrong
			p.refuse("inventory: submission failed: "+inv.ErrInvalid.Error(), semanticSubmitArgs(p, b, bad)...)
			bad = reviewAnswer
			bad.Actor = "wrong-reviewer"
			p.refuse("inventory: submission failed: "+inv.ErrStale.Error(), semanticSubmitArgs(p, b, bad)...)
			bad = reviewAnswer
			bad.Assignment = "wrong-assignment"
			p.refuse("inventory: submission failed: "+inv.ErrStale.Error(), semanticSubmitArgs(p, b, bad)...)
		} else if round == 1 {
			bad := reviewAnswer
			wrong := decision
			wrong.Candidate = rejected.Candidate.ID
			bad.Review = &wrong
			p.refuse("inventory: submission failed: "+inv.ErrInvalid.Error(), semanticSubmitArgs(p, b, bad)...)
			stale := b
			copyAssignment := *b.Assignment
			stale.Assignment = &copyAssignment
			stale.Assignment.Task.Revision--
			p.refuse("inventory: submission failed: "+inv.ErrStale.Error(), semanticSubmitArgs(p, stale, reviewAnswer)...)
		}
		reviewArgs := semanticSubmitArgs(p, b, reviewAnswer)
		if !reject {
			// Withhold application-level consumption of the first acknowledgement;
			// recover using the exact saved answer in a new ordinary process.
			_ = p.command("", reviewArgs...)
			p.checkHistory(1)
			before := p.file(filepath.Join(p.dir, "inventory.json"))
			var retry inventorySubmissionResult
			p.decode(p.command("", reviewArgs...), &retry)
			if !retry.Accepted || !retry.Receipt.Duplicate || retry.Receipt.Assignment != b.Assignment.ID || retry.Receipt.Task != reviewTarget.ID || retry.Receipt.Revision != reviewTarget.Revision || !bytes.Equal(before, p.file(filepath.Join(p.dir, "inventory.json"))) {
				t.Fatal("withheld acknowledgement exact retry", retry)
			}
			p.checkHistory(0)
			bad := reviewAnswer
			conflict := decision
			conflict.Reason += " conflicting retry"
			bad.Review = &conflict
			p.refuse("inventory: submission failed: "+inv.ErrStale.Error(), semanticSubmitArgs(p, b, bad)...)
			completed := p.acquire(reviewer, "review-0", &reviewTarget)
			if completed.Disposition != "completed" || completed.Assignment == nil || completed.Assignment.ID != b.Assignment.ID || completed.View != nil || completed.Selection != nil || !bytes.Equal(before, p.file(filepath.Join(p.dir, "inventory.json"))) {
				t.Fatal("completed claim recovery", completed)
			}
		} else {
			p.submit(reviewArgs, 1)
		}
		semanticExactSubmission(p, b, reviewAnswer)
		g = p.view(inv.Selection{Grouping: true}).Grouping
		if !decision.Approve {
			rejected = &inv.Rejection{Candidate: candidate, Feedback: decision}
			if g == nil || !reflect.DeepEqual(g.Rejection, rejected) || !reflect.DeepEqual(g.Feedback, &decision) || g.Candidate != nil || g.Reviewed != nil || len(g.History) != 0 || len(g.Groups) != 0 || g.Task.Kind != "group-propose" || g.Task.Revision != target.Revision+1 {
				t.Fatal("rejected proposal/feedback lifecycle", g)
			}
			if err := semanticDescriptions(g.Unassigned, expected); err != nil {
				t.Fatal(err)
			}
		} else {
			approved = candidate
		}
	}
	if err := semanticOutcome(g, expected, approved, decision, reviewer, rejected); err != nil {
		t.Fatal(err)
	}
	// Explicit existing Reviewed selections independently resolve each group input.
	for _, d := range expected {
		p.reviewed(d.Evidence, d.Candidate, d.Revision, d.Description, false)
	}
	done := p.acquire("poller", "done", nil)
	if done.Disposition != "complete" || done.Assignment != nil {
		t.Fatal("not complete", done)
	}
	p.checkHistory(0)
	p.save("final-snapshot.json", p.file(filepath.Join(p.dir, "inventory.json")))
	p.save("final-grouping.json", p.marshal(g))
	t.Logf("nonempty semantic loop: rejected=%t, reviewed=%d, grouped=%d, unassigned=%d; global evidence unread; procedural identity only", reject, len(expected), len(g.Groups[0].Members), len(g.Unassigned))
}

func TestCaptureInventorySemanticOutcomeOracle(t *testing.T) {
	expected := []correctionDescriptionTuple{{"e1", "c1", 1, []byte(`{"a":1}`)}, {"e2", "c2", 1, []byte(`{"b":2}`)}}
	rows := []inv.ReviewedDescription{{Evidence: "e1", Candidate: "c1", Revision: 1, Description: expected[0].Description, Content: expected[0].Description}, {Evidence: "e2", Candidate: "c2", Revision: 1, Description: expected[1].Description, Content: expected[1].Description}}
	raw := semanticProposal([]string{"c1"}, 0)
	candidate := inv.Candidate{ID: "proposal", Revision: 1, Author: "author", Description: raw}
	decision := inv.Decision{Candidate: "proposal", Approve: true, Reason: "controlled"}
	var proposal inv.GroupProposal
	if err := json.Unmarshal(raw, &proposal); err != nil {
		t.Fatal(err)
	}
	group := inv.ReadableGroup{Group: proposal.Groups[0], Descriptions: rows[:1]}
	good := inv.GroupingView{Reviewed: &candidate, Feedback: &decision, Groups: []inv.ReadableGroup{group}, Unassigned: rows[1:], History: []inv.GroupRevision{{Candidate: candidate, Decision: decision, Reviewer: "reviewer", Groups: []inv.ReadableGroup{group}, Descriptions: rows}}}
	for _, fault := range []string{"valid", "missing-unassigned", "wrong-unassigned", "wrong-member", "empty-group", "wrong-bytes", "wrong-reviewer", "wrong-decision", "missing-history", "duplicate-description", "self-consistent-wrong-binding", "unexpected-rejection", "wrong-readable-content"} {
		t.Run(fault, func(t *testing.T) {
			b, _ := json.MarshalIndent(good, "", "  ")
			var g inv.GroupingView
			if err := json.Unmarshal(b, &g); err != nil {
				t.Fatal(err)
			}
			switch fault {
			case "missing-unassigned":
				g.Unassigned = nil
			case "wrong-unassigned":
				g.Unassigned[0].Candidate = "c1"
			case "wrong-member":
				g.Groups[0].Members[0] = "e1"
			case "empty-group":
				g.Groups = nil
			case "wrong-bytes":
				g.History[0].Candidate.Description = bytes.TrimSpace(raw)
			case "wrong-reviewer":
				g.History[0].Reviewer = "author"
			case "wrong-decision":
				g.History[0].Decision.Approve = false
			case "missing-history":
				g.History = nil
			case "duplicate-description":
				g.History[0].Descriptions[1] = g.History[0].Descriptions[0]
			case "self-consistent-wrong-binding":
				g.Groups[0].Descriptions[0].Evidence = "e2"
				g.History[0].Groups[0].Descriptions[0].Evidence = "e2"
				g.History[0].Descriptions[0].Evidence = "e2"
			case "unexpected-rejection":
				g.Rejection = &inv.Rejection{Candidate: candidate, Feedback: decision}
			case "wrong-readable-content":
				g.Unassigned[0].Content = json.RawMessage(`{"wrong":true}`)
			}
			err := semanticOutcome(&g, expected, candidate, decision, "reviewer", nil)
			if (err == nil) != (fault == "valid") {
				t.Fatalf("oracle %s: %v", fault, err)
			}
			t.Logf("%s accepted=%t diagnostic=%v", fault, err == nil, err)
		})
	}
}
