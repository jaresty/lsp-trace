package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	inv "lsp-trace/inventory"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// Exercise the published pre-claim procedure from a saved ordinary read, not
// an acquisition response. Preserve its raw Task object for the --task argument.
func groupingCLIView(t *testing.T, dir string) (inv.View, json.RawMessage) {
	t.Helper()
	snapshot := filepath.Join(dir, "inventory.json")
	before, err := os.ReadFile(snapshot)
	if err != nil {
		t.Fatal(err)
	}
	code, raw, stderr := invokeWorkCLI(t, []string{"read", dir, `{"Grouping":true}`}, "")
	after, err := os.ReadFile(snapshot)
	if code != 0 || err != nil || !bytes.Equal(before, after) {
		t.Fatal("nonallocating grouping read", code, stderr, err)
	}
	saved := filepath.Join(t.TempDir(), "grouping-read.json")
	if err := os.WriteFile(saved, raw, 0600); err != nil {
		t.Fatal(err)
	}
	raw, err = os.ReadFile(saved)
	var v inv.View
	if err != nil || json.Unmarshal(raw, &v) != nil || v.Grouping == nil {
		t.Fatal("saved grouping view", err, string(raw))
	}
	return v, checkGroupingEnvelope(t, raw, false, v)
}

func checkGroupingEnvelope(t *testing.T, raw []byte, nested bool, expected inv.View) json.RawMessage {
	t.Helper()
	var view map[string]json.RawMessage
	if err := json.Unmarshal(raw, &view); err != nil {
		t.Fatal(err)
	}
	if nested {
		if _, present := view["Grouping"]; present {
			t.Fatal("claim unexpectedly has top-level Grouping")
		}
		var inner map[string]json.RawMessage
		if err := json.Unmarshal(view["View"], &inner); err != nil {
			t.Fatal("claim missing nested View", err)
		}
		view = inner
	} else if _, present := view["View"]; present {
		t.Fatal("ordinary read/grouping.json unexpectedly wraps View")
	}
	var grouping struct {
		Task      json.RawMessage
		Candidate *struct{ ID string }
	}
	if err := json.Unmarshal(view["Grouping"], &grouping); err != nil {
		t.Fatal("missing Grouping", err)
	}
	var target inv.Task
	var fields map[string]json.RawMessage
	if json.Unmarshal(grouping.Task, &target) != nil || target != expected.Grouping.Task ||
		json.Unmarshal(grouping.Task, &fields) != nil || len(fields) != 4 {
		t.Fatal("complete exact Task not preserved", string(grouping.Task))
	}
	if (grouping.Candidate == nil) != (expected.Grouping.Candidate == nil) ||
		(grouping.Candidate != nil && grouping.Candidate.ID != expected.Grouping.Candidate.ID) {
		t.Fatal("current Candidate.ID not preserved")
	}
	return grouping.Task
}

// Use the existing native CLI fixture and fenced response path; no synthetic
// snapshot or private state injection. Stop before acquiring grouping work.
func groupingCLIFixture(t *testing.T) (string, inv.RunID) {
	t.Helper()
	// One actual positive component; grouping protocol does not require four descriptions.
	dir, run := workCLISeedFixture(t, []int{0})
	for n := 0; n < 20; n++ {
		code, raw, stderr := invokeWorkCLI(t, []string{"read", dir}, "")
		var view inv.View
		if code != 0 || json.Unmarshal(raw, &view) != nil {
			t.Fatal(code, stderr)
		}
		if view.Grouping != nil && view.Grouping.Task.Kind == "group-propose" {
			return dir, run
		}
		worker := fmt.Sprintf("fixture-%d", n)
		code, raw, stderr = invokeWorkCLI(t, []string{"read", dir, "--worker", worker, "--request", worker}, "")
		var w inventoryWorkResult
		if code != 0 || json.Unmarshal(raw, &w) != nil || w.Assignment == nil || w.View == nil {
			t.Fatal(code, stderr, string(raw))
		}
		a := w.Assignment
		args := []string{"respond", dir, string(run), string(a.Task.ID), fmt.Sprint(a.Task.Revision), worker}
		input := "controlled independent fixture review"
		switch a.Task.Kind {
		case "describe":
			args = append(args, "describe", "-")
			input = `{"verdict":"COMPLETE","target_role":"Controlled community","consumer_need":{"status":"UNRESOLVED","value":""},"provided_behavior":{"value":"Controlled behavior","consumer_relative":false},"boundary_contribution":"Controlled boundary","limitations":["Not semantic acceptance"]}`
		case "review":
			args = append(args, "approve", w.View.Packet.Candidate.ID, "-")
		default:
			t.Fatal("unexpected fixture stage", a.Task)
		}
		args = append(args, "--assignment", a.ID)
		code, raw, stderr = invokeWorkCLI(t, args, input)
		var ack inventorySubmissionResult
		if code != 0 || json.Unmarshal(raw, &ack) != nil || !ack.Accepted {
			t.Fatal(code, stderr, string(raw))
		}
	}
	t.Fatal("grouping fixture did not finish records")
	return "", ""
}

func TestInventoryTargetedGroupingCLI(t *testing.T) {
	for _, kind := range []string{"group-propose", "group-review"} {
		t.Run(kind, func(t *testing.T) {
			// Each phase has its own real lifecycle so disjoint five-minute runs need no shared test state.
			dir, run := groupingCLIFixture(t)
			snapshot := filepath.Join(dir, "inventory.json")
			advance := func(expected string) {
				t.Helper()
				worker := "setup-" + expected
				code, raw, stderr := invokeWorkCLI(t, []string{"read", dir, "--worker", worker, "--request", worker}, "")
				var w inventoryWorkResult
				if code != 0 || json.Unmarshal(raw, &w) != nil || w.Assignment == nil || w.Assignment.Task.Kind != expected {
					t.Fatal("controlled grouping transition", code, stderr)
				}
				answer := inv.Answer{Actor: worker, Assignment: w.Assignment.ID}
				if expected == "group-propose" {
					answer.Grouping = []byte(`{"Groups":[],"RejectionConditions":["controlled"],"Uncertainty":"unassigned controlled fixture"}`)
				} else {
					answer.Review = &inv.Decision{Candidate: w.View.Grouping.Candidate.ID, Approve: true, Reason: "controlled independent approval"}
				}
				input, _ := json.Marshal(answer)
				task := w.Assignment.Task
				code, _, stderr = invokeWorkCLI(t, []string{"submit", dir, string(run), string(task.ID), fmt.Sprint(task.Revision), worker, "-"}, string(input))
				if code != 0 {
					t.Fatal("controlled grouping response", code, stderr)
				}
			}
			if kind == "group-review" {
				advance("group-propose")
			}
			v, rawTarget := groupingCLIView(t, dir)
			target := v.Grouping.Task
			if target.Kind != kind {
				t.Fatal(target)
			}
			worker := "target-" + kind
			args := []string{"read", dir, "--worker", worker, "--request", worker, "--task", string(rawTarget)}
			destination := filepath.Join(t.TempDir(), "claim")
			code, raw, stderr := invokeWorkCLI(t, append(append([]string{}, args...), "--out", destination), "")
			var w inventoryWorkResult
			if code != 0 || json.Unmarshal(raw, &w) != nil || w.Assignment == nil || w.Assignment.Target == nil || *w.Assignment.Target != target || w.Assignment.Task != target || w.Selection == nil || !w.Selection.Grouping || w.View == nil || w.View.Grouping == nil {
				t.Fatal("targeted grouping bundle", code, stderr, string(raw))
			}
			checkGroupingEnvelope(t, raw, true, v)
			var request inventoryClaimRequest
			var saved inventoryWorkResult
			var grouped inv.View
			for name, value := range map[string]any{"request.json": &request, "claim.json": &saved, "grouping.json": &grouped} {
				body, err := os.ReadFile(filepath.Join(destination, name))
				if err != nil || json.Unmarshal(body, value) != nil {
					t.Fatal(name, err)
				}
				if name != "request.json" {
					checkGroupingEnvelope(t, body, name == "claim.json", v)
				}
			}
			// Content is readable RawMessage JSON; its indentation differs when
			// nested under View. Re-encoding normalizes that whitespace while
			// preserving the exact base64 Description bytes and every binding.
			groupedJSON, groupErr := json.Marshal(grouped)
			viewJSON, viewErr := json.Marshal(*w.View)
			if request.Target == nil || *request.Target != target || request.Worker != worker || request.Request != worker || !reflect.DeepEqual(saved, w) || groupErr != nil || viewErr != nil || !bytes.Equal(groupedJSON, viewJSON) {
				t.Fatal("bundle bindings", request, groupErr, viewErr)
			}
			if _, err := os.Stat(filepath.Join(destination, "packet.json")); !os.IsNotExist(err) {
				t.Fatal("invented grouping packet", err)
			}
			before, err := os.ReadFile(snapshot)
			if err != nil {
				t.Fatal(err)
			}
			code, raw, stderr = invokeWorkCLI(t, append(append([]string{}, args...), "--size", "6", "--out", filepath.Join(t.TempDir(), "retry")), "")
			var retry inventoryWorkResult
			after, readErr := os.ReadFile(snapshot)
			if code != 0 || json.Unmarshal(raw, &retry) != nil || !reflect.DeepEqual(retry, w) || readErr != nil || !bytes.Equal(before, after) {
				t.Fatal("active exact retry", code, stderr)
			}
			bad := target
			bad.Evidence = "wrong"
			badRaw, _ := json.Marshal(bad)
			for _, testArgs := range [][]string{
				{"read", dir, "--worker", worker, "--request", worker},
				{"read", dir, "--worker", "other", "--request", worker, "--task", string(rawTarget)},
				{"read", dir, "--worker", worker, "--request", worker, "--task", string(badRaw)},
				{"read", dir, "--worker", worker, "--request", "stale", "--task", string(badRaw)},
				{"read", dir, "--worker", worker, "--request", "invalid", "--task", `{"Kind":"group-review"}`},
			} {
				out := filepath.Join(t.TempDir(), "rejected")
				code, raw, _ := invokeWorkCLI(t, append(testArgs, "--out", out), "")
				after, readErr := os.ReadFile(snapshot)
				_, outErr := os.Stat(out)
				if code != 1 || len(raw) != 0 || readErr != nil || !bytes.Equal(before, after) || !os.IsNotExist(outErr) {
					t.Fatal("rejected request persisted", testArgs)
				}
			}
			answer := inv.Answer{Actor: worker, Assignment: w.Assignment.ID}
			if kind == "group-propose" {
				answer.Grouping = []byte(`{"Groups":[],"RejectionConditions":["controlled"],"Uncertainty":"unassigned controlled fixture"}`)
			} else {
				answer.Review = &inv.Decision{Candidate: w.View.Grouping.Candidate.ID, Approve: true, Reason: "controlled independent approval"}
			}
			input, _ := json.Marshal(answer)
			submit := []string{"submit", dir, string(run), string(target.ID), fmt.Sprint(target.Revision), worker, "-"}
			for i := 0; i < 2; i++ {
				code, raw, stderr = invokeWorkCLI(t, submit, string(input))
				var ack inventorySubmissionResult
				if code != 0 || json.Unmarshal(raw, &ack) != nil || !ack.Accepted || ack.Receipt.Duplicate != (i == 1) {
					t.Fatal("group submission/reopen", code, stderr, string(raw))
				}
			}
			before, err = os.ReadFile(snapshot)
			if err != nil {
				t.Fatal(err)
			}
			inactive := filepath.Join(t.TempDir(), "inactive")
			code, raw, stderr = invokeWorkCLI(t, append(append([]string{}, args...), "--out", inactive), "")
			after, readErr = os.ReadFile(snapshot)
			if code != 0 || json.Unmarshal(raw, &retry) != nil || retry.Disposition != "completed" || readErr != nil || !bytes.Equal(before, after) {
				t.Fatal("inactive replay", code, stderr)
			}
			// Decode into a fresh value: JSON omits nil View/Selection on inactive replay.
			var completed inventoryWorkResult
			if json.Unmarshal(raw, &completed) != nil || completed.View != nil || completed.Selection != nil {
				t.Fatal("inactive delivery", string(raw))
			}
			if _, err := os.Stat(filepath.Join(inactive, "grouping.json")); !os.IsNotExist(err) {
				t.Fatal("invented inactive grouping", err)
			}
			if kind == "group-propose" {
				advance("group-review")
			}
			code, raw, stderr = invokeWorkCLI(t, []string{"read", dir, "--worker", "poller", "--request", "done"}, "")
			var done inventoryWorkResult
			if code != 0 || json.Unmarshal(raw, &done) != nil || done.Disposition != "complete" {
				t.Fatal("ordinary complete", code, stderr)
			}
		})
	}
}

func TestInventoryTargetedGroupingGuard(t *testing.T) {
	dir, _ := groupingCLIFixture(t)
	_, target := groupingCLIView(t, dir)
	args := []string{"read", dir, "--worker", "targeted", "--request", "claim", "--task", string(target)}
	out := &inventoryOutputBarrier{entered: make(chan struct{}), release: make(chan struct{})}
	var stderr bytes.Buffer
	done := make(chan int, 1)
	destination := filepath.Join(t.TempDir(), "claim")
	go func() {
		done <- runInventoryWithQuestion(context.Background(), append(append([]string{}, args...), "--out", destination), nil, out, &stderr, nil)
	}()
	select {
	case <-out.entered:
	case code := <-done:
		t.Fatalf("claim ended before output: %d %s", code, stderr.String())
	}
	// Always release the barrier before reporting a failed assertion.
	code, _, diagnostic := invokeWorkCLI(t, args, "")
	_, publishedErr := os.Stat(filepath.Join(destination, "grouping.json"))
	close(out.release)
	firstCode := <-done
	if firstCode != 0 || code != 1 || !strings.Contains(diagnostic, errInventoryBusy.Error()) || publishedErr != nil {
		t.Fatal("guard/output lifetime", firstCode, code, diagnostic, publishedErr)
	}
	var first, retry inventoryWorkResult
	if json.Unmarshal(out.Bytes(), &first) != nil {
		t.Fatal(out.String())
	}
	code, raw, diagnostic := invokeWorkCLI(t, args, "")
	if code != 0 || json.Unmarshal(raw, &retry) != nil || !reflect.DeepEqual(first.Assignment, retry.Assignment) {
		t.Fatal("postguard retry", code, diagnostic)
	}
}
