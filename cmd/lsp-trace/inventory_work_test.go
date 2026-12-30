package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	inv "lsp-trace/inventory"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func workCLIFixture(t *testing.T) (string, inv.RunID) {
	return workCLISeedFixture(t, []int{0, 2})
}

func workCLISeedFixture(t *testing.T, seeds []int) (string, inv.RunID) {
	t.Helper()
	b, deps, _ := assignmentCLISeedBatch(t, seeds)
	fixtureConfig(t, "artifact_store = "+strconv.Quote(deps.Artifacts.Path())+"\n")
	dir := t.TempDir()
	o, run, e := inv.StartRetained(context.Background(), filepath.Join(dir, "inventory.json"), b.Reference.Acquisition, nil, deps)
	if e != nil {
		t.Fatal(e)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		v, e := o.ReadContext(context.Background(), run, inv.Selection{})
		if e != nil {
			t.Fatal(e)
		}
		if v.Status == "ready" {
			break
		}
		if v.Status != "acquiring" || time.Now().After(deadline) {
			t.Fatal(v.Status, v.Failure)
		}
		time.Sleep(time.Millisecond)
	}
	return dir, run
}

func invokeWorkCLI(t *testing.T, args []string, input string) (int, []byte, string) {
	t.Helper()
	var out, stderr bytes.Buffer
	code := runInventoryWithQuestion(context.Background(), args, strings.NewReader(input), &out, &stderr, nil)
	return code, out.Bytes(), stderr.String()
}

func TestInventoryWorkCLI(t *testing.T) {
	dir, run := workCLIFixture(t)
	read := []string{"read", dir, "--worker", "author", "--request", "r1"}
	code, raw, stderr := invokeWorkCLI(t, read, "")
	if code != 0 {
		t.Fatal(code, stderr)
	}
	var work inventoryWorkResult
	if e := json.Unmarshal(raw, &work); e != nil {
		t.Fatal(e)
	}
	if work.Disposition != "assignment" || work.View == nil || work.View.Packet == nil || work.Assignment.Worker != "author" {
		t.Fatal(string(raw))
	}
	snapshot := filepath.Join(dir, "inventory.json")
	before, e := os.ReadFile(snapshot)
	if e != nil {
		t.Fatal(e)
	}
	selection, _ := json.Marshal(work.Selection)
	if code, _, stderr = invokeWorkCLI(t, []string{"read", dir, string(selection)}, ""); code != 0 {
		t.Fatal(stderr)
	}
	after, e := os.ReadFile(snapshot)
	if e != nil || !bytes.Equal(before, after) {
		t.Fatal("selector acquired/mutated work", e)
	}
	if code, _, stderr = invokeWorkCLI(t, read, ""); code != 0 {
		t.Fatal(stderr)
	}
	after, _ = os.ReadFile(snapshot)
	if !bytes.Equal(before, after) {
		t.Fatal("retry changed claims")
	}
	task := work.Assignment.Task
	args := []string{"respond", dir, string(run), string(task.ID), fmt.Sprint(task.Revision), "author", "describe", "-", "--assignment", work.Assignment.ID}
	description := `{"verdict":"COMPLETE","target_role":"Controlled community","consumer_need":{"status":"UNRESOLVED","value":""},"provided_behavior":{"value":"Controlled behavior","consumer_relative":false},"boundary_contribution":"Controlled boundary","limitations":["Not semantic acceptance"]}`
	if code, _, _ = invokeWorkCLI(t, args[:len(args)-2], description); code == 0 {
		t.Fatal("unbound response accepted")
	}
	code, raw, stderr = invokeWorkCLI(t, args, description)
	if code != 0 {
		t.Fatal(code, stderr, string(raw))
	}
	var ack inventorySubmissionResult
	if e = json.Unmarshal(raw, &ack); e != nil || !ack.Accepted || ack.Receipt.Assignment != work.Assignment.ID {
		t.Fatal("ack", e, string(raw))
	}
	code, raw, stderr = invokeWorkCLI(t, args, description)
	if code != 0 || json.Unmarshal(raw, &ack) != nil || !ack.Receipt.Duplicate {
		t.Fatal("exact retry", code, stderr, string(raw))
	}
	code, raw, stderr = invokeWorkCLI(t, read, "")
	if code != 0 || json.Unmarshal(raw, &work) != nil || work.Disposition != "completed" {
		t.Fatal("request reused", code, stderr, string(raw))
	}
	code, raw, stderr = invokeWorkCLI(t, []string{"read", dir, "--worker", "reviewer", "--request", "review"}, "")
	work = inventoryWorkResult{}
	if code != 0 || json.Unmarshal(raw, &work) != nil || work.Assignment.Task.Kind != "review" {
		t.Fatal("review", code, stderr, string(raw))
	}
	code, raw, stderr = invokeWorkCLI(t, []string{"release", dir, string(run), work.Assignment.ID, "reviewer"}, "")
	if code != 0 || !bytes.Contains(raw, []byte(`"Disposition": "released"`)) {
		t.Fatal("release", code, stderr, string(raw))
	}
	old := work.Assignment.ID
	code, raw, stderr = invokeWorkCLI(t, []string{"read", dir, "--worker", "reviewer", "--request", "review-replacement"}, "")
	work = inventoryWorkResult{}
	if code != 0 || json.Unmarshal(raw, &work) != nil || work.Assignment.ID == old {
		t.Fatal("replacement", code, stderr, string(raw))
	}
	task = work.Assignment.Task
	args = []string{"respond", dir, string(run), string(task.ID), fmt.Sprint(task.Revision), "reviewer", "revise", work.View.Packet.Candidate.ID, "-", "--assignment", old}
	if code, _, _ = invokeWorkCLI(t, args, "controlled revision"); code == 0 {
		t.Fatal("released fence accepted through CLI")
	}
	args[len(args)-1] = work.Assignment.ID
	code, raw, stderr = invokeWorkCLI(t, args, "controlled revision")
	if code != 0 || json.Unmarshal(raw, &ack) != nil || ack.Receipt.Current.Task.Revision != 2 || ack.Receipt.Current.Task.Kind != "describe" {
		t.Fatal("review response contract", code, stderr, string(raw))
	}
	code, raw, stderr = invokeWorkCLI(t, []string{"read", dir, "--worker", "author", "--request", "correction"}, "")
	work = inventoryWorkResult{}
	if code != 0 || json.Unmarshal(raw, &work) != nil || work.Assignment.Task != ack.Receipt.Current.Task {
		t.Fatal("correction acquisition", code, stderr, string(raw))
	}
	// Exercise native submit as well as respond; semantic bytes remain base64.
	answer, _ := json.Marshal(inv.Answer{Assignment: work.Assignment.ID, Actor: "author", Description: []byte(description)})
	task = work.Assignment.Task
	code, raw, stderr = invokeWorkCLI(t, []string{"submit", dir, string(run), string(task.ID), fmt.Sprint(task.Revision), "author", "-"}, string(answer))
	if code != 0 || json.Unmarshal(raw, &ack) != nil || !ack.Accepted {
		t.Fatal("native submit", code, stderr, string(raw))
	}
	// Complete the reject -> correction -> fresh independent approval cycle.
	// This is a controlled CLI fixture, not a semantic/model independence trial.
	target, _ := json.Marshal(ack.Receipt.Current.Task)
	code, raw, stderr = invokeWorkCLI(t, []string{"read", dir, "--worker", "author", "--request", "self-review", "--task", string(target)}, "")
	var self inventoryWorkResult
	if code != 0 || json.Unmarshal(raw, &self) != nil || self.Disposition != "blocked" || self.Assignment != nil {
		t.Fatal("correction self-review allowed", code, stderr, string(raw))
	}
	code, raw, stderr = invokeWorkCLI(t, []string{"read", dir, "--worker", "fresh-reviewer", "--request", "corrected-review", "--task", string(target)}, "")
	work = inventoryWorkResult{}
	if code != 0 || json.Unmarshal(raw, &work) != nil || work.Assignment == nil || work.View.Packet.Candidate.ID != ack.Receipt.Current.CandidateID {
		t.Fatal("corrected exact candidate", code, stderr, string(raw))
	}
	task = work.Assignment.Task
	code, raw, stderr = invokeWorkCLI(t, []string{"respond", dir, string(run), string(task.ID), fmt.Sprint(task.Revision), "fresh-reviewer", "approve", work.View.Packet.Candidate.ID, "-", "--assignment", work.Assignment.ID}, "controlled independent approval")
	if code != 0 || json.Unmarshal(raw, &ack) != nil || !ack.Accepted || ack.Receipt.Current.Pending || ack.Receipt.Current.ReviewedRevision != 2 {
		t.Fatal("corrected approval", code, stderr, string(raw))
	}
}

func TestInventoryWorkPresentationReceipt(t *testing.T) {
	f := &submissionFixture{readErr: fmt.Errorf("controlled packet failure")}
	a := &inv.Assignment{ID: "fence", Worker: "worker", Request: "request", Disposition: "active"}
	w := inv.Work{Disposition: "assignment", Assignment: a, Selection: &inv.Selection{}}
	var out, stderr bytes.Buffer
	if code := renderInventoryWork(context.Background(), f, "directory", "run", w, &out, &stderr); code != 1 {
		t.Fatal(code)
	}
	var got inventoryWorkResult
	if e := json.Unmarshal(out.Bytes(), &got); e != nil || got.Assignment.ID != "fence" || got.PostAssignmentError == "" || got.View != nil {
		t.Fatal("claim receipt lost", e, out.String())
	}
}

// Re-executes only this helper test, not a provider or live suite. Both children
// enter the real CLI parser, directory guard, reopen, allocator and packet path.
func TestInventoryWorkProcessHelper(t *testing.T) {
	dir := os.Getenv("CONTROLLED_INVENTORY_WORK_DIR")
	if dir == "" {
		return
	}
	args := []string{"read", dir, "--worker", os.Getenv("CONTROLLED_INVENTORY_WORKER"), "--request", os.Getenv("CONTROLLED_INVENTORY_WORKER")}
	os.Exit(runInventoryWithQuestion(context.Background(), args, nil, os.Stdout, os.Stderr, nil))
}

func TestInventoryWorkTwoProcesses(t *testing.T) {
	dir, _ := workCLIFixture(t)
	type child struct {
		cmd         *exec.Cmd
		out, stderr bytes.Buffer
		worker      string
	}
	children := []*child{{worker: "process-a"}, {worker: "process-b"}}
	for _, c := range children {
		c.cmd = exec.Command(os.Args[0], "-test.run=^TestInventoryWorkProcessHelper$")
		c.cmd.Env = append(os.Environ(), "CONTROLLED_INVENTORY_WORK_DIR="+dir, "CONTROLLED_INVENTORY_WORKER="+c.worker)
		c.cmd.Stdout = &c.out
		c.cmd.Stderr = &c.stderr
		if e := c.cmd.Start(); e != nil {
			t.Fatal(e)
		}
	}
	assignments := map[inv.TaskID]bool{}
	for _, c := range children {
		e := c.cmd.Wait()
		if e != nil {
			if !strings.Contains(c.stderr.String(), errInventoryBusy.Error()) || c.out.Len() != 0 {
				t.Fatal("unexpected process failure", e, c.stderr.String())
			}
			t.Logf("%s returned busy; retrying same request after both launches", c.worker)
			// Wait has completed this process; the other may still own the guard. Retry
			// below after both processes are reaped, never remove the guard ourselves.
			continue
		}
		var w inventoryWorkResult
		if json.Unmarshal(c.out.Bytes(), &w) != nil || w.Assignment == nil {
			t.Fatal(c.out.String())
		}
		if assignments[w.Assignment.Task.ID] {
			t.Fatal("duplicate active task across processes")
		}
		assignments[w.Assignment.Task.ID] = true
	}
	for _, c := range children {
		if c.cmd.ProcessState.Success() {
			continue
		}
		code, raw, stderr := invokeWorkCLI(t, []string{"read", dir, "--worker", c.worker, "--request", c.worker}, "")
		var w inventoryWorkResult
		if code != 0 || json.Unmarshal(raw, &w) != nil || w.Assignment == nil {
			t.Fatal(code, stderr, string(raw))
		}
		if assignments[w.Assignment.Task.ID] {
			t.Fatal("busy retry duplicated active task")
		}
		assignments[w.Assignment.Task.ID] = true
	}
	if len(assignments) != 2 {
		t.Fatal("two workers not assigned", len(assignments))
	}
	// Deterministic busy control, with guard ownership retained by this test.
	_, release, e := inventoryAdmit(filepath.Join(dir, "inventory.json"))
	if e != nil {
		t.Fatal(e)
	}
	code, raw, stderr := invokeWorkCLI(t, []string{"read", dir, "--worker", "third", "--request", "third"}, "")
	if e = release(); e != nil {
		t.Fatal(e)
	}
	if code != 1 || len(raw) != 0 || !strings.Contains(stderr, errInventoryBusy.Error()) {
		t.Fatal("busy contract", code, stderr, string(raw))
	}
}
