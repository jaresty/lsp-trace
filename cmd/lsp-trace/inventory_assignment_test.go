package main

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	inv "lsp-trace/inventory"
)

func assignmentArgs(path string, run inv.RunID, task inv.Task, tail ...string) []string {
	return append([]string{"assignment", path, string(run), string(task.ID), strconv.FormatUint(uint64(task.Revision), 10), string(task.Evidence), task.Kind}, tail...)
}
func responseArgs(path string, run inv.RunID, task inv.Task, actor, mode string, tail ...string) []string {
	return append([]string{"respond", path, string(run), string(task.ID), strconv.FormatUint(uint64(task.Revision), 10), actor, mode}, tail...)
}
func assignmentCall(t *testing.T, args []string, in io.Reader) (int, string, string) {
	t.Helper()
	var out, diagnostic bytes.Buffer
	code := runInventory(t.Context(), args, in, &out, &diagnostic)
	return code, out.String(), diagnostic.String()
}
func assignmentFirst(t *testing.T) (string, inv.RunID, inv.Task) {
	t.Helper()
	path, run := inventoryBrowseStart(t)
	o := inventoryBrowseOwner(t, path)
	v := inventoryBrowseRead(t, o, run, inv.Selection{Index: &inv.PageRequest{Size: 1}})
	return path, run, v.Index[0].Task
}
func assignmentOK(t *testing.T, args []string, in io.Reader) string {
	t.Helper()
	code, out, diagnostic := assignmentCall(t, args, in)
	if code != 0 {
		t.Fatalf("adapter failed: %s", diagnostic)
	}
	return out
}

func TestInventoryAssignmentPages(t *testing.T) {
	path, run, author := assignmentFirst(t)
	// Author instructions and original evidence are also readable through explicit continuation.
	authorOwner := inventoryBrowseOwner(t, path)
	after := ""
	for {
		q := inv.PacketRequest{Task: author, Page: inv.PageRequest{Size: 1, After: after}}
		v := inventoryBrowseRead(t, authorOwner, run, inv.Selection{Packet: &q})
		args := assignmentArgs(path, run, author, "--size", "1")
		if after != "" {
			args = append(args, "--after", after)
		}
		text := assignmentOK(t, args, inventoryBrowseNoInput{})
		if len(v.Packet.Parts) != 1 || strings.Count(text, "--- BEGIN part ") != 1 || !strings.Contains(text, inventoryBrowseBody(string(v.Packet.Parts[0].Content))) {
			t.Fatal("author page omitted content or silently advanced")
		}
		if v.Page.Next == "" {
			break
		}
		after = v.Page.Next
	}
	// A candidate large enough to span native chunks. Fixture bodies are native retained evidence.
	a := inventoryProcessAnswer(strings.Repeat("candidate 雪 ", 4000))
	a.Actor = "author"
	inventoryBrowseSubmit(t, inventoryBrowseOwner(t, path), run, author, a)
	o := inventoryBrowseOwner(t, path)
	it := inventoryBrowseRead(t, o, run, inv.Selection{Evidence: []inv.EvidenceRef{author.Evidence}}).Items[0]
	for _, task := range []inv.Task{it.Task} {
		for _, size := range []int{1, 3, 20} {
			after := ""
			var candidate []byte
			pages := 0
			for {
				q := inv.PacketRequest{Task: task, Page: inv.PageRequest{Size: size, After: after}}
				v := inventoryBrowseRead(t, o, run, inv.Selection{Packet: &q})
				args := assignmentArgs(path, run, task, "--size", strconv.Itoa(size))
				if after != "" {
					args = append(args, "--after", after)
				}
				text := assignmentOK(t, args, inventoryBrowseNoInput{})
				for _, s := range []string{inventoryBrowseQuote(string(task.ID)), inventoryBrowseQuote(string(task.Evidence)), inventoryBrowseQuote(v.Packet.RequestID), inventoryBrowseQuote(v.Packet.InputSHA256), inventoryBrowseBody(v.Packet.Coverage), inventoryBrowseBody(v.Packet.Delivery), fmt.Sprintf("PartsFetched: %d", len(v.Packet.Parts)), fmt.Sprintf("TotalParts: %d", v.Page.Total), "Page.Next: " + inventoryBrowseQuote(v.Page.Next), inventoryBrowseQuote(it.Candidate.ID)} {
					if !strings.Contains(text, s) {
						t.Fatalf("missing page metadata %q", s)
					}
				}
				if strings.Count(text, "--- BEGIN part ") != len(v.Packet.Parts) {
					t.Fatal("silent paging or lost part")
				}
				for i, p := range v.Packet.Parts {
					for _, s := range []string{fmt.Sprintf("Part %d: Section=%s Member=%s Path=%s Status=%s Offset=%d Total=%d Bytes=%d SHA256=%s", i+1, inventoryBrowseQuote(p.Section), inventoryBrowseQuote(p.MemberID), inventoryBrowseQuote(p.ContentPath), inventoryBrowseQuote(p.Status), p.Offset, p.Total, len(p.Content), inventoryBrowseQuote(p.SHA256)), "\n" + inventoryBrowseBody(string(p.Content)) + "\n--- END part"} {
						if !strings.Contains(text, s) {
							t.Fatalf("part content/metadata lost: %q", s[:min(len(s), 160)])
						}
					}
					if p.Section == "candidate" {
						candidate = append(candidate, p.Content...)
					}
				}
				pages++
				if v.Page.Next == "" {
					break
				}
				after = v.Page.Next
				if pages > 100 {
					t.Fatal("pagination loop")
				}
			}
			if !bytes.Equal(candidate, a.Description) {
				t.Fatal("candidate incomplete")
			}
			if size == 1 && pages < 3 {
				t.Fatal("fixture did not exercise continuation")
			}
		}
	}
	bad := author
	bad.Kind = "review"
	for _, task := range []inv.Task{author, bad, {ID: it.Task.ID, Kind: "describe", Revision: it.Task.Revision, Evidence: it.Task.Evidence}} {
		code, _, diagnostic := assignmentCall(t, assignmentArgs(path, run, task), inventoryBrowseNoInput{})
		if code == 0 || !strings.Contains(diagnostic, "stale") {
			t.Fatalf("task mismatch accepted: %s", diagnostic)
		}
	}
}

func TestInventoryRespondExact(t *testing.T) {
	path, run, task := assignmentFirst(t)
	if code, _, _ := assignmentCall(t, responseArgs(path, run, task, "host-reviewer", "approve", "not-a-candidate", "-"), strings.NewReader("reason")); code == 0 {
		t.Fatal("author task accepted review")
	}
	a := inventoryProcessAnswer("DESCRIPTION_SENTINEL 雪")
	raw := append(append([]byte(" \n\t"), a.Description...), []byte("\n ")...)
	args := responseArgs(path, run, task, "host-author", "describe", "-")
	out := assignmentOK(t, args, bytes.NewReader(raw))
	if !strings.Contains(out, "Duplicate: false") {
		t.Fatal(out)
	}
	out = assignmentOK(t, args, bytes.NewReader(raw))
	if !strings.Contains(out, "Duplicate: true") {
		t.Fatal("retry not idempotent", out)
	}
	if code, _, _ := assignmentCall(t, args, bytes.NewReader(append(raw, ' '))); code == 0 {
		t.Fatal("conflicting retry accepted")
	}
	o := inventoryBrowseOwner(t, path)
	it := inventoryBrowseRead(t, o, run, inv.Selection{Evidence: []inv.EvidenceRef{task.Evidence}}).Items[0]
	if !bytes.Equal(it.Candidate.Description, raw) || it.Candidate.Author != "host-author" {
		t.Fatal("description or host actor changed")
	}
	if code, _, _ := assignmentCall(t, responseArgs(path, run, it.Task, "host-reviewer", "approve", "wrong-candidate", "-"), strings.NewReader("reason")); code == 0 {
		t.Fatal("candidate mismatch accepted")
	}
	review := responseArgs(path, run, it.Task, "host-author", "approve", it.Candidate.ID, "-")
	if code, _, _ := assignmentCall(t, review, strings.NewReader("self review")); code == 0 {
		t.Fatal("same author accepted")
	}
	if code, _, _ := assignmentCall(t, responseArgs(path, run, it.Task, "host-reviewer", "describe", "-"), bytes.NewReader(raw)); code == 0 {
		t.Fatal("review accepted description")
	}
	reason := " \n\tREASON_SENTINEL 雪\n "
	file := filepath.Join(t.TempDir(), "reason.txt")
	if err := os.WriteFile(file, []byte(reason), 0600); err != nil {
		t.Fatal(err)
	}
	review = responseArgs(path, run, it.Task, "host-reviewer", "revise", it.Candidate.ID, file)
	out = assignmentOK(t, review, inventoryBrowseNoInput{})
	if strings.Contains(out, "SENTINEL") || strings.Contains(out, "Grouping") || len(out) > 600 {
		t.Fatal("receipt leaks history", out)
	}
	assignmentOK(t, review, inventoryBrowseNoInput{})
	o = inventoryBrowseOwner(t, path)
	ref := task.Evidence
	rejected := inventoryBrowseRead(t, o, run, inv.Selection{Rejection: &ref})
	// Exact correction selector is authoritative; text must remain present byte-for-byte in the view.
	if rejected.Rejection == nil {
		t.Fatal("missing rejection")
	}
	current := inventoryBrowseRead(t, o, run, inv.Selection{Evidence: []inv.EvidenceRef{ref}}).Items[0]
	if current.Feedback == nil || current.Feedback.Reason != reason {
		t.Fatalf("reason changed: %+v", current.Feedback)
	}
	correction := assignmentOK(t, assignmentArgs(path, run, current.Task), inventoryBrowseNoInput{})
	if !strings.Contains(correction, "RejectionReading:") || strings.Contains(correction, "REASON_SENTINEL") {
		t.Fatal("implicit rejection read")
	}
	// Author may correct from a file, and a distinct host actor may approve the new exact candidate.
	contentFile := filepath.Join(t.TempDir(), "description.json")
	if err := os.WriteFile(contentFile, raw, 0600); err != nil {
		t.Fatal(err)
	}
	assignmentOK(t, responseArgs(path, run, current.Task, "host-author", "describe", contentFile), inventoryBrowseNoInput{})
	o = inventoryBrowseOwner(t, path)
	current = inventoryBrowseRead(t, o, run, inv.Selection{Evidence: []inv.EvidenceRef{ref}}).Items[0]
	reviewerPacket := assignmentOK(t, assignmentArgs(path, run, current.Task), inventoryBrowseNoInput{})
	if strings.Contains(reviewerPacket, "RejectionReading:") || strings.Contains(reviewerPacket, "REASON_SENTINEL") {
		t.Fatal("reviewer inherited feedback")
	}
	assignmentOK(t, responseArgs(path, run, current.Task, "host-reviewer", "approve", current.Candidate.ID, "-"), strings.NewReader(reason))
}

func TestInventoryAssignmentGuard(t *testing.T) {
	path, run, task := assignmentFirst(t)
	valid := assignmentArgs(path, run, task)
	selected := assignmentArgs(path, run, task, "--size", "0", "--after", "exact cursor", "--member", " member ", "--member", "other", "--section", "root", "-")
	parsedRun, parsed, parseErr := parseInventoryAssignment(selected)
	if parseErr != nil || parsedRun != run || parsed.Packet == nil || parsed.Packet.Task != task || parsed.Packet.Page.Size != 0 || parsed.Packet.Page.After != "exact cursor" || len(parsed.Packet.Members) != 2 || parsed.Packet.Members[0] != " member " || len(parsed.Packet.Sections) != 1 || parsed.Packet.Sections[0].MemberID != "-" || parsed.Grouping || parsed.Index != nil {
		t.Fatal("exact selection changed", parsed, parseErr)
	}
	// First assert the new dispatch exists so baseline RED isn't a vacuous parser pass.
	assignmentOK(t, valid, inventoryBrowseNoInput{})
	layout, err := resolveInventoryDirectory(path)
	if err != nil {
		t.Fatal(err)
	}
	snapshot, release, err := inventoryAdmit(layout.Snapshot)
	if err != nil {
		t.Fatal(err)
	}
	released := false
	t.Cleanup(func() {
		if !released {
			if err := release(); err != nil {
				t.Error(err)
			}
		}
	})
	before, err := os.ReadFile(snapshot)
	if err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{valid, responseArgs(path, run, task, "author", "describe", "-")} {
		code, _, diagnostic := assignmentCall(t, args, bytes.NewReader(inventoryProcessAnswer("x").Description))
		if code == 0 || !strings.Contains(diagnostic, "busy") {
			t.Fatal("occupied guard bypassed", diagnostic)
		}
	}
	bad := [][]string{
		assignmentArgs(path, run, task, "--size", "-1"), assignmentArgs(path, run, task, "--size", "1", "--size", "2"), assignmentArgs(path, run, task, "--after", ""), assignmentArgs(path, run, task, "--section", "root"), assignmentArgs(path, run, task, "--wat", "x"),
		responseArgs(path, run, task, "", "describe", "-"), responseArgs(path, run, task, "author", "approve", "candidate"), responseArgs(path, run, task, "author", "blocked", "-"), responseArgs(path, run, task, "author", "describe", "-", "extra"),
	}
	for _, index := range []int{2, 3, 4, 5, 6} {
		args := append([]string{}, valid...)
		args[index] = ""
		bad = append(bad, args)
	}
	for _, rev := range []string{"0", "-1", "18446744073709551616", "1.1"} {
		args := append([]string{}, valid...)
		args[4] = rev
		bad = append(bad, args)
	}
	for _, tail := range [][]string{{"--size", "18446744073709551616"}, {"--after", "a", "--after", "b"}, {"--member", "\xff"}, {"--section", "root", ""}} {
		bad = append(bad, assignmentArgs(path, run, task, tail...))
	}
	for _, args := range bad {
		code, _, diagnostic := assignmentCall(t, args, inventoryBrowseNoInput{})
		if code == 0 || !strings.Contains(diagnostic, "invalid") || strings.Contains(diagnostic, "busy") {
			t.Fatalf("parse consumed input/admitted: %v %s", args, diagnostic)
		}
	}
	after, err := os.ReadFile(snapshot)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("refused requests changed snapshot", err)
	}
	err = release()
	released = true
	if err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{valid, responseArgs(path, run, task, "author", "describe", "-")} {
		diagnostic := bytes.Buffer{}
		writer := inventoryBrowseWriteFunc(func(b []byte) (int, error) {
			if _, err := os.Stat(snapshot + ".inventory-writer"); err != nil {
				t.Fatal("released before output", err)
			}
			return 0, errors.New("output\x1b\u202e\nfailed")
		})
		if runInventory(t.Context(), args, bytes.NewReader(inventoryProcessAnswer("x").Description), writer, &diagnostic) == 0 || strings.ContainsAny(diagnostic.String(), "\x1b\u202e") {
			t.Fatal("output error swallowed/unsafe", diagnostic.String())
		}
		inventoryExpectReleased(t, snapshot)
	}
}

func TestInventoryAssignmentPresentation(t *testing.T) {
	path, run, task := assignmentFirst(t)
	text := assignmentOK(t, assignmentArgs(path, run, task), inventoryBrowseNoInput{})
	if !strings.Contains(text, "NEEDS_EVIDENCE") || !strings.Contains(text, "BLOCKED") {
		t.Fatal("missing host handoff")
	}
	// Renderer guard: controls, literal escape text, Unicode and whitespace in native parts.
	unsafe := "\x1b\r\x00\u202e\u2066\u2028\u2029"
	body := " \n\t\\u001b" + unsafe + " 雪\t\n "
	packet := &inv.Packet{Task: task, Evidence: task.Evidence, Root: unsafe, RequestID: unsafe, InputSHA256: unsafe, Members: []string{unsafe}, Coverage: body, Delivery: body, Candidate: &inv.PacketCandidate{ID: unsafe, Author: unsafe, SHA256: unsafe}, Parts: []inv.PacketPart{{Section: unsafe, MemberID: unsafe, ContentPath: unsafe, Status: unsafe, SHA256: unsafe, Content: []byte(body), Total: len(body)}}}
	packet.SourceReading = &inv.Selection{Structure: true}
	packet.AdditionalReading = inv.Selection{Evidence: []inv.EvidenceRef{task.Evidence}}
	var out bytes.Buffer
	v := inv.View{Run: run, Status: "ready", Packet: packet, Page: &inv.PageInfo{Total: 1}, Grouping: &inv.GroupingView{Feedback: &inv.Decision{Reason: "HISTORY_SENTINEL"}}}
	if err := renderInventoryAssignment(&out, inv.Selection{Packet: &inv.PacketRequest{Task: task}}, v); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "SourceReading:") || !strings.Contains(out.String(), "AdditionalReading:") {
		t.Fatal("missing locators")
	}
	if strings.ContainsAny(out.String(), unsafe) || strings.Contains(out.String(), "HISTORY_SENTINEL") || !strings.Contains(out.String(), "\n"+inventoryBrowseBody(body)+"\n--- END part") {
		t.Fatal("unsafe/lossy presentation", out.String())
	}
}
