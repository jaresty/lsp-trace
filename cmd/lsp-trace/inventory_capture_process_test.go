package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	inv "lsp-trace/inventory"
	"lsp-trace/structure"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func TestCaptureInventoryCLIChild(t *testing.T) {
	if os.Getenv("CAPTURE_INVENTORY_CHILD") != "1" {
		return
	}
	for i, arg := range os.Args {
		if arg == "--" {
			os.Exit(runContext(context.Background(), os.Args[i+1:], os.Stdout, os.Stderr))
		}
	}
	os.Exit(2)
}

// Every command starts a fresh ordinary CLI process. The optional binary variable
// selects the separately built deliverable; otherwise re-exec uses the same parser.
func TestCaptureInventoryCLIProcesses(t *testing.T) {
	cd, ref, workspace, manifest := projectionFixture(t, projectionOptions{supportOnly: true})
	fixtureConfig(t, "artifact_store = "+strconv.Quote(cd.Artifacts.Path())+"\n")
	binary := os.Getenv("CAPTURE_INVENTORY_BINARY")
	var prefix []string
	if binary == "" {
		var err error
		binary, err = os.Executable()
		if err != nil {
			t.Fatal(err)
		}
		prefix = []string{"-test.run=^TestCaptureInventoryCLIChild$", "--"}
	}
	sequence := 0
	command := func(ok bool, input string, args ...string) []byte {
		t.Helper()
		sequence++
		cmd := exec.Command(binary, append(append([]string{}, prefix...), args...)...)
		cmd.Env = append(os.Environ(), "CAPTURE_INVENTORY_CHILD=1")
		cmd.Stdin = strings.NewReader(input)
		var out, stderr bytes.Buffer
		cmd.Stdout = &out
		cmd.Stderr = &stderr
		err := cmd.Run()
		if logdir := os.Getenv("CAPTURE_INVENTORY_LOG_DIR"); logdir != "" {
			raw, _ := json.MarshalIndent(struct {
				Args                  []string
				Stdout, Stderr, Error string
			}{args, out.String(), stderr.String(), fmt.Sprint(err)}, "", "  ")
			if e := os.WriteFile(filepath.Join(logdir, fmt.Sprintf("cli-%02d.json", sequence)), raw, 0600); e != nil {
				t.Fatal(e)
			}
		}
		if ok && err != nil || !ok && err == nil {
			t.Fatalf("command %v: %v\n%s\n%s", args, err, stderr.String(), out.String())
		}
		return out.Bytes()
	}
	dir := filepath.Join(t.TempDir(), "inventory")
	raw := command(true, "", "inventory", "start", filepath.Dir(manifest), dir)
	var started inv.View
	if err := json.Unmarshal(raw, &started); err != nil || started.Status != "ready" {
		t.Fatal(string(raw), err)
	}
	command(false, "", "inventory", "start", filepath.Dir(manifest), filepath.Join(t.TempDir(), "legacy"), "--structure", "unused")
	roots := command(true, "", "inventory", "read", dir, `{"StructureRead":{"Kind":"roots","Page":{"Size":10}}}`)
	var accounting inv.View
	if json.Unmarshal(roots, &accounting) != nil || len(accounting.Structure.CaptureRoots) != 4 {
		t.Fatal("roots", string(roots))
	}
	// Capture-dependent inputs are retained references, not this mutable manifest.
	if err := os.Remove(manifest); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"x.go", "y.go"} {
		if err := os.Remove(filepath.Join(workspace, name)); err != nil {
			t.Fatal(err)
		}
	}
	read := []string{"inventory", "read", dir, "--worker", "worker-a", "--request", "first", "--size", "3"}
	raw = command(true, "", read...)
	var first inventoryWorkResult
	if json.Unmarshal(raw, &first) != nil || first.Assignment == nil || first.View == nil || first.View.Packet == nil {
		t.Fatal(string(raw))
	}
	// Ordinary continuation carries the exact unchanged selector, never acquires work.
	selection := *first.Selection
	selection.Packet.Page.Size = 1000
	selection.Packet.Page.After = first.View.Page.Next
	q, _ := json.Marshal(selection)
	rest := command(true, "", "inventory", "read", dir, string(q))
	var continuation inv.View
	if json.Unmarshal(rest, &continuation) != nil || continuation.Packet == nil {
		t.Fatal(string(rest))
	}
	body := false
	for _, p := range append(first.View.Packet.Parts, continuation.Packet.Parts...) {
		if p.Section == "member" && strings.Contains(string(p.Content), "func ") {
			body = true
		}
	}
	if !body {
		t.Fatal("no actual source body")
	}
	task := first.Assignment.Task
	description := `{"verdict":"COMPLETE","target_role":"Controlled capture","consumer_need":{"status":"UNRESOLVED","value":""},"provided_behavior":{"value":"Controlled source behavior","consumer_relative":false},"boundary_contribution":"Controlled boundary","limitations":["Process control, not semantic acceptance"]}`
	response := []string{"inventory", "respond", dir, string(started.Run), string(task.ID), fmt.Sprint(task.Revision), "worker-a", "describe", "-", "--assignment", first.Assignment.ID}
	command(true, description, response...) // Deliberately do not parse the first acknowledgement.
	raw = command(true, description, response...)
	var ack inventorySubmissionResult
	if json.Unmarshal(raw, &ack) != nil || !ack.Receipt.Duplicate || ack.Receipt.Current == nil || ack.Receipt.Current.Task.Kind != "review" {
		t.Fatal(string(raw))
	}
	command(false, " "+description, response...)
	raw = command(true, "", read...)
	var completed inventoryWorkResult
	if json.Unmarshal(raw, &completed) != nil || completed.Disposition != "completed" {
		t.Fatal(string(raw))
	}
	raw = command(true, "", "inventory", "read", dir, "--worker", "worker-a", "--request", "next")
	var next inventoryWorkResult
	if json.Unmarshal(raw, &next) != nil || next.Assignment == nil || next.Assignment.Task.Kind != "describe" || next.Assignment.Task.ID == task.ID {
		t.Fatal(string(raw))
	}
	reviewOut := filepath.Join(t.TempDir(), "review-bundle")
	raw = command(true, "", "inventory", "read", dir, "--worker", "worker-b", "--request", "review", "--size", "1000", "--out", reviewOut)
	var review inventoryWorkResult
	if json.Unmarshal(raw, &review) != nil || review.Assignment == nil || review.Assignment.Task.Kind != "review" || review.View.Packet.Candidate == nil {
		t.Fatal(string(raw))
	}
	brief, e := os.ReadFile(filepath.Join(reviewOut, "brief.md"))
	if e != nil || !strings.Contains(string(brief), "Independently review the exact candidate") || strings.Contains(string(brief), "Describe the selected subject(s)") {
		t.Fatal("review handoff wording changed", e, string(brief))
	}
	found := false
	for _, p := range review.View.Packet.Parts {
		if p.Section == "candidate" && string(p.Content) == description {
			found = true
		}
	}
	if !found {
		t.Fatal("exact candidate not delivered")
	}
	// A separate capture with no units must refuse grouping but admit explicit subjects.
	cd2, ref2, _, manifest2 := projectionFixture(t, projectionOptions{noUnits: true, conflict: true})
	fixtureConfig(t, "artifact_store = "+strconv.Quote(cd2.Artifacts.Path())+"\n")
	result, err := structure.DeriveCapture(context.Background(), ref2, cd2, structure.CaptureRequest{})
	if err != nil {
		t.Fatal(err)
	}
	token := ""
	for _, o := range result.Occurrences {
		if o.Symbol.Name == "a" && o.SelectedFile && o.Symbol.Readable {
			token = o.Symbol.Occurrence
			break
		}
	}
	command(false, "", "inventory", "start", filepath.Dir(manifest2), filepath.Join(t.TempDir(), "insufficient"))
	subjectDir := filepath.Join(t.TempDir(), "subject")
	command(true, "", "inventory", "start", filepath.Dir(manifest2), subjectDir, "--subject", token)
	subjectOut := filepath.Join(t.TempDir(), "subject-claim")
	raw = command(true, "", "inventory", "read", subjectDir, "--worker", "subject-worker", "--request", "one", "--size", "1000", "--out", subjectOut)
	var subject inventoryWorkResult
	if json.Unmarshal(raw, &subject) != nil || subject.View == nil || strings.Contains(subject.View.Packet.Instructions, "Describe the provisional community") {
		t.Fatal(string(raw))
	}
	assignmentOut := filepath.Join(t.TempDir(), "subject-assignment")
	task = subject.Assignment.Task
	command(true, "", "inventory", "assignment", subjectDir, string(subject.View.Run), string(task.ID), fmt.Sprint(task.Revision), string(task.Evidence), task.Kind, "--out", assignmentOut)
	for _, bundle := range []string{subjectOut, assignmentOut} {
		raw, e := os.ReadFile(filepath.Join(bundle, "brief.md"))
		if e != nil || strings.Contains(string(raw), "Describe the provisional community") || !strings.Contains(string(raw), "Describe the selected subject(s)") || !strings.Contains(string(raw), "No checkout, direct source-file access") {
			t.Fatal("subject bundle wording/source boundary", e, string(raw))
		}
	}
	command(false, "", "inventory", "start", filepath.Dir(manifest2), filepath.Join(t.TempDir(), "duplicate"), "--subject", token, "--subject", token)
	_ = ref
}
