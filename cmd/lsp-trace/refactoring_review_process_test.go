package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"lsp-trace/refactoring"
)

// Uses an ordinary built CLI when TRIAGE_REVIEW_BINARY is supplied. The only
// provider is the existing controlled stdio peer, not live gopls or a service.
func TestTriageReviewNativeLifecycle(t *testing.T) {
	binary := os.Getenv("TRIAGE_REVIEW_BINARY")
	if binary == "" {
		t.Fatal("required prerequisite: TRIAGE_REVIEW_BINARY; run python scripts/check_native_contracts.py")
	}
	scope, capture, _ := captureCLISetup(t)
	if e := os.WriteFile(filepath.Join(scope, "x.go"), []byte("package p\nfunc F() {}\nfunc G() {}\n"), 0600); e != nil {
		t.Fatal(e)
	}
	captureFixtureGit(t, scope, "add", "x.go")
	captureFixtureGit(t, scope, "commit", "-qm", "two selected functions")
	t.Setenv("CAPTURE_SYMBOL_RESULT", `[{"name":"F","kind":12,"range":{"start":{"line":1,"character":0},"end":{"line":1,"character":11}},"selectionRange":{"start":{"line":1,"character":5},"end":{"line":1,"character":6}}},{"name":"G","kind":12,"range":{"start":{"line":2,"character":0},"end":{"line":2,"character":11}},"selectionRange":{"start":{"line":2,"character":5},"end":{"line":2,"character":6}}}]`)
	root := t.TempDir()
	sequence := 0
	command := func(ok bool, argv ...string) []byte {
		t.Helper()
		sequence++
		cmd := exec.Command(binary, argv...)
		cmd.Env = os.Environ()
		var out, stderr bytes.Buffer
		cmd.Stdout = &out
		cmd.Stderr = &stderr
		e := cmd.Run()
		if logdir := os.Getenv("TRIAGE_REVIEW_LOG_DIR"); logdir != "" {
			raw, _ := json.MarshalIndent(struct {
				Args                  []string
				Stdout, Stderr, Error string
			}{argv, out.String(), stderr.String(), fmt.Sprint(e)}, "", "  ")
			if err := os.WriteFile(filepath.Join(logdir, fmt.Sprintf("native-%03d.json", sequence)), raw, 0600); err != nil {
				t.Fatal(err)
			}
		}
		if (e == nil) != ok {
			t.Fatalf("native phase %d %v: %v\n%s", sequence, argv, e, stderr.String())
		}
		return out.Bytes()
	}
	action := func(argv []string) []byte {
		t.Helper()
		if len(argv) == 0 || argv[0] != binary {
			t.Fatalf("unbound action %v", argv)
		}
		return command(true, argv[1:]...)
	}
	command(true, "census", "capture", scope, capture)
	report := command(true, "refactor", capture, "--direction", "outgoing")
	reportPath := filepath.Join(root, "report.json")
	if e := os.WriteFile(reportPath, report, 0600); e != nil {
		t.Fatal(e)
	}
	dir := filepath.Join(root, "job")
	command(true, "refactor", "work", "start", reportPath, dir, "--pair", "0")
	type work struct {
		refactoring.TriageWork
		Actions           map[string][]string
		SubmissionExample json.RawMessage
	}
	decodeWork := func(raw []byte) work {
		t.Helper()
		var w work
		if e := json.Unmarshal(raw, &w); e != nil {
			t.Fatal(e)
		}
		return w
	}
	claim := func(actor, request string) work {
		return decodeWork(command(true, "refactor", "work", "claim", dir, "--worker", actor, "--request", request))
	}
	targetClaim := func(actor, request string, task refactoring.TriageTask) work {
		return decodeWork(command(true, "refactor", "work", "claim", dir, "--worker", actor, "--request", request, "--task", task.ID, "--revision", task.Revision, "--kind", task.Kind))
	}
	saved := map[string]string{}
	submit := func(w work, verdict string) refactoring.TriageReceipt {
		t.Helper()
		if w.Example == nil {
			t.Fatal("missing stage example")
		}
		// Preserve the binding envelope while inserting a deliberately spaced exact JSON payload.
		task, _ := json.Marshal(w.Assignment.Task)
		actor, _ := json.Marshal(w.Assignment.Worker)
		assignment, _ := json.Marshal(w.Assignment.ID)
		key := "Contribution"
		payload := fmt.Sprintf(`{ "Disposition" : %q, "Rationale" : "Controlled report-content qualification λ." }`, verdict)
		if w.Assignment.Task.Kind == "pair-review" {
			key = "Decision"
			payload = fmt.Sprintf(`{ "Candidate" : %q, "Disposition" : %q, "Rationale" : "Independent actor label, not authenticated independence." }`, w.Assignment.Task.Candidate, verdict)
		}
		raw := []byte(fmt.Sprintf(`{"Actor":%s,"Assignment":%s,"Task":%s,%q:%s}`, actor, assignment, task, key, payload))
		file := filepath.Join(root, fmt.Sprintf("answer-%d.json", sequence))
		if e := os.WriteFile(file, raw, 0600); e != nil {
			t.Fatal(e)
		}
		saved[w.Assignment.ID] = file
		args := append([]string(nil), w.Actions["Submit"]...)
		if len(args) == 0 {
			t.Fatal("missing native submit action")
		}
		args[len(args)-1] = file
		var r refactoring.TriageReceipt
		if e := json.Unmarshal(action(args), &r); e != nil || !r.Accepted {
			t.Fatal("receipt", e)
		}
		h := r.Current.History[len(r.Current.History)-1]
		if h.Content.JSON != payload || h.Content.Bytes != len([]byte(payload)) || h.Content.Digest != fmt.Sprintf("%x", sha256.Sum256([]byte(payload))) {
			t.Fatal("native history exact payload digest/length")
		}
		if key == "Contribution" {
			c := r.Current.Pending
			if c == nil || c.Content.JSON != payload || c.Content.Bytes != len([]byte(payload)) {
				t.Fatal("native exact payload")
			}
		}
		return r
	}
	a := claim("author", "a1")
	action(a.Actions["ReplayClaim"])
	action(a.Actions["ReplayRead"])
	// Follow all returned reading continuations; do not infer complete reading from first page.
	page := *a.Reading
	for page.Next != "" {
		var p triageReadPresentation
		if e := json.Unmarshal(command(true, "refactor", "work", "read", dir, "--task", page.Task.ID, "--revision", page.Task.Revision, "--kind", page.Task.Kind, "--after", page.Next), &p); e != nil {
			t.Fatal(e)
		}
		page = p.TriagePage
	}
	r := submit(a, "investigate-further")
	if claim("author", "self").Disposition != "blocked" {
		t.Fatal("native self-review")
	}
	review := claim("reviewer", "r1")
	submit(review, "revise")
	corrected := claim("author", "a2")
	submit(corrected, "investigate-further")
	r = submit(claim("reviewer", "r2"), "approve")
	oldApproved := r.Current.LatestApproved.ID
	correction := targetClaim("author", "correction", r.Current.Task)
	action(correction.Actions["ReplayClaim"])
	r = submit(correction, "insufficient-evidence")
	if r.Current.LatestApproved.ID != oldApproved {
		t.Fatal("pending lost approval")
	}
	pending := claim("reviewer", "r3")
	var view refactoring.TriagePage
	if e := json.Unmarshal(action(pending.Actions["ReplayRead"]), &view); e != nil || view.Current.LatestApprovedCandidate != oldApproved {
		t.Fatal("readonly old approval while pending", e)
	}
	// Frozen report remains reviewable when fresh source verification is unavailable.
	if len(view.Occurrences) == 0 {
		t.Fatal("no source tokens")
	}
	command(true, "refactor", "read", view.ReportLocator, "--occurrence", view.Occurrences[0])
	objectRaw, e := exec.Command("git", "-C", scope, "rev-parse", "HEAD:x.go").Output()
	if e != nil {
		t.Fatal(e)
	}
	objectID := strings.TrimSpace(string(objectRaw))
	if len(objectID) < 3 {
		t.Fatal("missing fixture source blob identity")
	}
	objectPath := filepath.Join(scope, ".git", "objects", objectID[:2], objectID[2:])
	if e := os.Rename(objectPath, filepath.Join(scope, "unavailable-source-blob")); e != nil {
		t.Fatal(e)
	}
	t.Logf("removed exact committed fixture source blob %s; report-content review remains eligible", objectID)
	command(false, "refactor", "read", view.ReportLocator, "--occurrence", view.Occurrences[0])
	action(pending.Actions["ReplayRead"])
	r = submit(pending, "approve")
	if r.Current.LatestApproved.ID == oldApproved || len(r.Current.History) != 6 {
		t.Fatal("native replacement history")
	}
	// Closed claim replay and exact old answer recover current state, not original state.
	action(a.Actions["ReplayClaim"])
	if e := os.Remove(view.ReportLocator); e != nil {
		t.Fatal(e)
	}
	var retry refactoring.TriageReceipt
	if e := json.Unmarshal(command(true, "refactor", "work", "submit", dir, saved[a.Assignment.ID]), &retry); e != nil || !retry.Duplicate || retry.Current.LatestApproved.ID != r.Current.LatestApproved.ID {
		t.Fatal("missing report exact recovery", e)
	}
	// A new correction claim persists before missing-report presentation failure.
	task := r.Current.Task
	failed := decodeWork(command(false, "refactor", "work", "claim", dir, "--worker", "author", "--request", "missing-report-new", "--task", task.ID, "--revision", task.Revision, "--kind", task.Kind))
	bad := refactoring.TriageAnswer{Actor: "author", Assignment: failed.Assignment.ID, Task: task, Contribution: []byte(`{"Disposition":"investigate-further","Rationale":"New submission must validate report."}`)}
	raw, _ := json.Marshal(refactoring.TriageAnswerExample(&bad))
	file := filepath.Join(root, "missing.json")
	if e := os.WriteFile(file, raw, 0600); e != nil {
		t.Fatal(e)
	}
	command(false, "refactor", "work", "submit", dir, file)
	action(failed.Actions["Release"])
	t.Logf("native phases=%d: capture, report12, author/revise/correct/approve/targeted-correct/review, source-unavailable distinction, missing-report exact retry and refusal", sequence)
}
