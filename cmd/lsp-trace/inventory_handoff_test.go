package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	inv "lsp-trace/inventory"
)

func handoffFixture() (inv.Selection, inv.View) {
	task := inv.Task{ID: "task", Evidence: "evidence", Revision: 1, Kind: "describe"}
	selection := inv.Selection{Packet: &inv.PacketRequest{Task: task, Page: inv.PageRequest{Size: 2}, Members: []string{"root"}, Sections: []inv.PacketSelection{{Section: "member", MemberID: "root"}}}}
	return selection, inv.View{Run: "run", Status: "ready", Packet: &inv.Packet{Task: task, Evidence: task.Evidence, Roots: []string{"root"}, Members: []string{"root", "missing"}, Instructions: "native instructions and schema", Parts: []inv.PacketPart{
		{Section: "member", MemberID: "root", ContentPath: "selected.go", Status: "COMPLETE", Offset: 2, Total: 100, Content: []byte("日本語\n\t\x1b\x00")},
		{Section: "member", MemberID: "missing", ContentPath: "unknown.go", Status: "UNAVAILABLE"},
	}}, Page: &inv.PageInfo{Revision: "revision", Total: 12, Next: "packet/cursor/2"}}
}

func TestAssignmentPacketOnlyContract(t *testing.T) {
	for _, role := range []string{"describe", "review"} {
		selection, view := handoffFixture()
		view.Packet.Task.Kind = role
		selection.Packet.Task = view.Packet.Task
		dir := filepath.Join(t.TempDir(), role)
		if err := exportInventoryAssignment(context.Background(), "fixture-inventory", dir, selection, view); err != nil {
			t.Fatal(err)
		}
		raw, err := os.ReadFile(filepath.Join(dir, "brief.md"))
		if err != nil {
			t.Fatal(err)
		}
		text := string(raw)
		for _, want := range []string{"sole code-evidence environment", "exported parts", "URIs and source paths are locators", "not permission", "checkout", "raw artifact store", "prior semantic conclusions", "native selections", "missing context", "narrow", "identifier", "CLI", "not a security sandbox", "Page.Next", "not establish evidence sufficiency"} {
			if !strings.Contains(text, want) {
				t.Errorf("%s brief missing %q", role, want)
			}
		}
		for _, forbidden := range []string{"Read every record", "Read all selected parts"} {
			if strings.Contains(text, forbidden) {
				t.Errorf("%s brief demands exhaustive reading", role)
			}
		}
	}
}

func TestAssignmentBundleExactPage(t *testing.T) {
	selection, view := handoffFixture()
	dir := filepath.Join(t.TempDir(), "bundle")
	if err := exportInventoryAssignment(context.Background(), "inventory dir", dir, selection, view); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "packet.json"))
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		Selection inv.Selection
		inv.View
	}
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got.Selection, selection) || !reflect.DeepEqual(got.View, view) {
		t.Fatal("native view changed")
	}
	for i, name := range []string{"part-0001.bin", "part-0002.bin"} {
		raw, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil || !bytes.Equal(raw, view.Packet.Parts[i].Content) {
			t.Fatal("part bytes changed", err)
		}
	}
	raw, err = os.ReadFile(filepath.Join(dir, "brief.md"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"PARTIAL selected page", "FRAGMENT", "UNAVAILABLE", "NOT_DELIVERED", "native instructions and schema", "'--after' 'packet/cursor/2'", "'--size' '2'", "'--member' 'root'", "'--section' 'member' 'root'", "Read brief.md and packet.json. Describe"} {
		if !strings.Contains(string(raw), want) {
			t.Errorf("missing %q", want)
		}
	}
	var manifest struct{ Parts []inventoryHandoffPart }
	raw, err = os.ReadFile(filepath.Join(dir, "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &manifest); err != nil {
		t.Fatal(err)
	}
	if len(manifest.Parts) != 2 || manifest.Parts[0].Offset != 2 || manifest.Parts[1].Status != "UNAVAILABLE" {
		t.Fatal("native manifest lost bindings")
	}
	if err := exportInventoryAssignment(context.Background(), "inventory", dir, selection, view); !errors.Is(err, os.ErrExist) {
		t.Fatal("existing output accepted", err)
	}
}

func TestAssignmentBundleCandidateFragments(t *testing.T) {
	selection, view := handoffFixture()
	view.Packet.Task.Kind = "review"
	selection.Packet.Task = view.Packet.Task
	exact := []byte(" {\"verdict\":\"ABSTAINED\"} \n")
	view.Packet.Candidate = &inv.PacketCandidate{ID: "candidate", Revision: 1, Bytes: len(exact), SHA256: "native-sha"}
	view.Packet.Parts = []inv.PacketPart{{Section: "candidate", Status: "COMPLETE", Total: len(exact), Content: exact[:5]}}
	partial := filepath.Join(t.TempDir(), "partial")
	if err := exportInventoryAssignment(context.Background(), "inventory", partial, selection, view); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(partial, "candidate.json")); !os.IsNotExist(err) {
		t.Fatal("fragment published as complete candidate", err)
	}
	view.Packet.Parts = append(view.Packet.Parts, inv.PacketPart{Section: "candidate", Status: "COMPLETE", Offset: 5, Total: len(exact), Content: exact[5:]})
	full := filepath.Join(t.TempDir(), "full")
	if err := exportInventoryAssignment(context.Background(), "inventory", full, selection, view); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(full, "candidate.json"))
	if err != nil || !bytes.Equal(got, exact) {
		t.Fatal("candidate bytes changed", err)
	}
}

func TestAssignmentBundleFailuresAndParsing(t *testing.T) {
	selection, view := handoffFixture()
	parent := t.TempDir()
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	output := filepath.Join(parent, "canceled")
	if err := exportInventoryAssignment(canceled, "inventory", output, selection, view); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if _, err := os.Stat(output); !os.IsNotExist(err) {
		t.Fatal("canceled export published", err)
	}
	if err := exportInventoryAssignment(context.Background(), "inventory", filepath.Join(parent, "absent", "bundle"), selection, view); err == nil {
		t.Fatal("missing parent accepted")
	}
	entries, err := os.ReadDir(parent)
	if err != nil || len(entries) != 0 {
		t.Fatal("failure leaked output", err)
	}
	args := []string{"assignment", "inventory", "run", "task", "1", "evidence", "describe", "--out", "bundle", "--size", "2", "--section", "member", "--out", "--member", "root"}
	run, s, out, err := parseInventoryAssignmentOutput(args)
	if err != nil || run != "run" || out != "bundle" || s.Packet.Sections[0].MemberID != "--out" || s.Packet.Page.Size != 2 {
		t.Fatal("selectors changed", s, out, err)
	}
	for _, extra := range [][]string{{"--out", ""}, {"--out", "one", "--out", "two"}, {"--size", "bad", "--out", "one"}, {"--out"}} {
		_, _, _, err := parseInventoryAssignmentOutput(append(append([]string(nil), args[:7]...), extra...))
		if err == nil {
			t.Fatal("invalid export accepted", extra)
		}
	}
	var stdout, stderr bytes.Buffer
	code := runInventoryWithQuestion(context.Background(), []string{"assignment", "missing-inventory", "run", "task", "bad", "evidence", "describe", "--out", output}, nil, &stdout, &stderr, nil)
	if code == 0 || !strings.Contains(stderr.String(), inv.ErrInvalid.Error()) {
		t.Fatal("selection did not fail before admission", code, stderr.String())
	}
}

func TestResponseCurrentRendering(t *testing.T) {
	receipt := inv.Receipt{Task: "old", Revision: 1, Current: &inv.IndexEntry{Evidence: "record", Task: inv.Task{ID: "new", Revision: 2, Kind: "review", Evidence: "record"}, CandidateID: "exact", Pending: true}}
	raw, err := json.Marshal(inventorySubmissionResult{Accepted: true, Receipt: receipt, Directory: "directory"})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"Accepted":true`, `"Current"`, `"Task"`, `"CandidateID":"exact"`, `"ReviewedRevision"`, `"Pending":true`} {
		if !bytes.Contains(raw, []byte(want)) {
			t.Fatal("missing current binding", want)
		}
	}
}
