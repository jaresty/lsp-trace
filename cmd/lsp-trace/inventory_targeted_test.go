package main

import (
	"encoding/json"
	"fmt"
	inv "lsp-trace/inventory"
	"os"
	"path/filepath"
	"testing"
)

func TestInventoryTargetedCorrectionCLI(t *testing.T) {
	dir, run := workCLIFixture(t)
	acquire := func(worker, request string, target *inv.Task) inventoryWorkResult {
		t.Helper()
		args := []string{"read", dir, "--worker", worker, "--request", request}
		if target != nil {
			raw, _ := json.Marshal(target)
			args = append(args, "--task", string(raw))
		}
		code, raw, stderr := invokeWorkCLI(t, args, "")
		var w inventoryWorkResult
		if code != 0 || json.Unmarshal(raw, &w) != nil {
			t.Fatal("acquire", code, stderr, string(raw))
		}
		return w
	}
	respond := func(w inventoryWorkResult, mode, candidate, content string) inventorySubmissionResult {
		t.Helper()
		a := w.Assignment
		args := []string{"respond", dir, string(run), string(a.Task.ID), fmt.Sprint(a.Task.Revision), a.Worker, mode}
		if candidate != "" {
			args = append(args, candidate)
		}
		args = append(args, "-", "--assignment", a.ID)
		code, raw, stderr := invokeWorkCLI(t, args, content)
		var ack inventorySubmissionResult
		if code != 0 || json.Unmarshal(raw, &ack) != nil || !ack.Accepted {
			t.Fatal("respond", code, stderr, string(raw))
		}
		return ack
	}
	description := `{"verdict":"COMPLETE","target_role":"Controlled community","consumer_need":{"status":"UNRESOLVED","value":""},"provided_behavior":{"value":"Controlled behavior","consumer_relative":false},"boundary_contribution":"Controlled boundary","limitations":["Not semantic acceptance"]}`
	author := acquire("author", "describe", nil)
	r := respond(author, "describe", "", description)
	review := acquire("reviewer", "review", nil)
	r = respond(review, "approve", r.Receipt.Current.CandidateID, "controlled approval")
	target := r.Receipt.Current.Task
	ordinary := acquire("ordinary", "pending-only", nil)
	if ordinary.Assignment.Task == target {
		t.Fatal("ordinary allocation reopened approval")
	}
	correction := acquire("corrector", "targeted", &target)
	if correction.Assignment == nil || correction.Assignment.Task != target || correction.View.Packet == nil {
		t.Fatal("exact task packet not acquired", correction)
	}
	snapshot := filepath.Join(dir, "inventory.json")
	before, e := os.ReadFile(snapshot)
	if e != nil {
		t.Fatal(e)
	}
	same := acquire("corrector", "targeted", &target)
	after, e := os.ReadFile(snapshot)
	if e != nil || string(before) != string(after) || same.Assignment.ID != correction.Assignment.ID {
		t.Fatal("target retry changed persisted history", e)
	}
	wrong := target
	wrong.Evidence = "wrong"
	raw, _ := json.Marshal(wrong)
	if code, _, _ := invokeWorkCLI(t, []string{"read", dir, "--worker", "corrector", "--request", "targeted", "--task", string(raw)}, ""); code == 0 {
		t.Fatal("conflicting target reuse accepted")
	}
	if code, _, _ := invokeWorkCLI(t, []string{"read", dir, "--worker", "corrector", "--request", "targeted"}, ""); code == 0 {
		t.Fatal("target mode reuse accepted")
	}
	if code, raw, _ := invokeWorkCLI(t, []string{"read", dir, "--worker", "corrector", "--request", "parse-failure", "--task", `{"Unknown":true}`}, ""); code == 0 || len(raw) != 0 {
		t.Fatal("invalid selector acknowledged success")
	}
	after, e = os.ReadFile(snapshot)
	if e != nil || string(before) != string(after) {
		t.Fatal("conflicting/invalid request changed canonical history", e)
	}
	waiting := acquire("poller", "target-wait", &target)
	if waiting.Disposition != "waiting" || waiting.Assignment != nil {
		t.Fatal("duplicate target allocated", waiting)
	}
	if code, _, stderr := invokeWorkCLI(t, []string{"release", dir, string(run), correction.Assignment.ID, "corrector"}, ""); code != 0 {
		t.Fatal(stderr)
	}
	if got := acquire("poller", "target-wait", &target); got.Disposition != "waiting" || got.Assignment != nil {
		t.Fatal("waiting request selected work after release", got)
	}
	raw, _ = json.Marshal(target)
	if code, _, _ := invokeWorkCLI(t, []string{"read", dir, "--worker", "other", "--request", "target-wait", "--task", string(raw)}, ""); code == 0 {
		t.Fatal("no-work worker conflict accepted")
	}
	replacement := acquire("corrector", "targeted-replacement", &target)
	if replacement.Assignment.ID == correction.Assignment.ID {
		t.Fatal("replacement reused fence")
	}
	r = respond(replacement, "describe", "", description)
	if !r.Receipt.Current.Pending || r.Receipt.Current.Task.Kind != "review" {
		t.Fatal("postapproval correction not submitted", r)
	}
	// Document the present admission ceiling, not a stronger independence claim:
	// only the current candidate author is excluded. Earlier authors/reviewers
	// can claim corrected work; a savant must additionally enforce its own history.
	for _, prior := range []string{"author", "reviewer"} {
		allowed := acquire(prior, "history-"+prior, &r.Receipt.Current.Task)
		if allowed.Assignment == nil || allowed.Assignment.Task != r.Receipt.Current.Task {
			t.Fatal("review-history admission changed; update the documented ceiling", prior, allowed)
		}
		if code, _, stderr := invokeWorkCLI(t, []string{"release", dir, string(run), allowed.Assignment.ID, prior}, ""); code != 0 {
			t.Fatal(stderr)
		}
	}
	review = acquire("independent-reviewer", "correction-review", &r.Receipt.Current.Task)
	r = respond(review, "approve", r.Receipt.Current.CandidateID, "controlled independent correction review")
	if r.Receipt.Current.Pending || r.Receipt.Current.ReviewedRevision != target.Revision {
		t.Fatal("correction not approved", r)
	}
	if got := acquire("corrector", "targeted-replacement", &target); got.Disposition != "completed" {
		t.Fatal("old-target retry lost receipt", got)
	}
}
