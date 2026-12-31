package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"lsp-trace/refactoring"
)

func TestTriageHandoffPresentation(t *testing.T) {
	binary, err := os.Executable()
	if err != nil || !filepath.IsAbs(binary) {
		t.Fatalf("actual absolute executable: %q, %v", binary, err)
	}
	ctx := context.Background()
	root := t.TempDir()
	dir := filepath.Join(root, "job with spaces")
	source := filepath.Join(root, "report.json")
	report := triageCLIReport(t, "", strings.Repeat("retained header\n", 3000))
	t.Setenv("PATH", "")
	raw, _ := json.Marshal(report)
	if err := os.WriteFile(source, raw, 0600); err != nil {
		t.Fatal(err)
	}
	call := func(want int, args ...string) []byte {
		t.Helper()
		var out, stderr bytes.Buffer
		if code := runRefactorWork(ctx, args, &out, &stderr); code != want {
			t.Fatalf("code=%d want=%d: %s", code, want, stderr.String())
		}
		return out.Bytes()
	}
	call(0, "start", source, dir, "--pair", "0")
	type envelope struct {
		refactoring.TriageWork
		Guidance string
		Actions  map[string][]string
	}
	decode := func(raw []byte) envelope {
		t.Helper()
		var e envelope
		if err := json.Unmarshal(raw, &e); err != nil {
			t.Fatal(err)
		}
		for name, argv := range e.Actions {
			if len(argv) == 0 || argv[0] != binary {
				t.Errorf("%s is not bound to actual executable %q: %q", name, binary, argv)
			}
		}
		return e
	}
	claim := []string{"claim", dir, "--worker", "worker with spaces", "--request", "request with spaces"}
	active := decode(call(0, claim...))
	check := func(t *testing.T, actions map[string][]string, key string, want ...string) {
		t.Helper()
		if !reflect.DeepEqual(actions[key], want) {
			t.Errorf("%s argv: got %q want %q", key, actions[key], want)
		}
	}
	t.Run("active", func(t *testing.T) {
		check(t, active.Actions, "ReplayClaim", append([]string{binary, "refactor", "work"}, claim...)...)
		check(t, active.Actions, "ReadNext", binary, "refactor", "work", "read", dir, "--task", active.Assignment.Task.ID, "--revision", active.Assignment.Task.Revision, "--kind", active.Assignment.Task.Kind, "--after", active.Reading.Next, "--size", "1")
		check(t, active.Actions, "Release", binary, "refactor", "work", "release", dir, "--assignment", active.Assignment.ID, "--worker", "worker with spaces")
		check(t, active.Actions, "Submit", binary, "refactor", "work", "submit", dir, "<ANSWER_JSON_PATH>")
		if active.Actions["MoreWork"] != nil || !strings.Contains(string(active.Example.Contribution), "REPLACE") {
			t.Error("active handoff guesses disposition or invites another claim")
		}
		for _, s := range []string{"Unread", "selected pair", "endpoint", "release", "identical answer", "NEW request"} {
			if !strings.Contains(active.Guidance, s) {
				t.Errorf("missing guidance %q", s)
			}
		}
	})
	t.Run("read", func(t *testing.T) {
		var page struct {
			refactoring.TriagePage
			Guidance string
			Actions  map[string][]string
		}
		if err := json.Unmarshal(call(0, "read", dir, "--task", active.Assignment.Task.ID, "--revision", active.Assignment.Task.Revision, "--kind", active.Assignment.Task.Kind, "--after", active.Reading.Next), &page); err != nil {
			t.Fatal(err)
		}
		check(t, page.Actions, "ReplayRead", binary, "refactor", "work", "read", dir, "--task", page.Task.ID, "--revision", page.Task.Revision, "--kind", page.Task.Kind, "--after", page.Replay, "--size", "1")
		if page.Next != "" {
			check(t, page.Actions, "ReadNext", binary, "refactor", "work", "read", dir, "--task", page.Task.ID, "--revision", page.Task.Revision, "--kind", page.Task.Kind, "--after", page.Next, "--size", "1")
		}
		if page.Actions["Submit"] != nil || page.Actions["Release"] != nil {
			t.Error("unowned read offers mutation")
		}
		var end struct {
			refactoring.TriagePage
			Actions map[string][]string
		}
		if err := json.Unmarshal(call(0, "read", dir, "--task", active.Assignment.Task.ID, "--revision", active.Assignment.Task.Revision, "--kind", active.Assignment.Task.Kind, "--size", "1000"), &end); err != nil {
			t.Fatal(err)
		}
		if !end.End || end.Actions["ReadNext"] != nil {
			t.Error("end page offers next")
		}
	})
	call(0, "release", dir, "--assignment", active.Assignment.ID, "--worker", "worker with spaces")
	t.Run("nonactive", func(t *testing.T) {
		released := decode(call(0, claim...))
		check(t, released.Actions, "MoreWork", binary, "refactor", "work", "claim", dir, "--worker", "worker with spaces", "--request", "<NEW_REQUEST_ID>")
		for _, key := range []string{"Submit", "Release", "ReadNext"} {
			if released.Actions[key] != nil {
				t.Errorf("released handoff offers %s", key)
			}
		}
		if released.Example != nil || released.Disposition != "released" {
			t.Error("incorrect released state")
		}
	})
	// Removing only this disposable job's report causes presentation failure after claim commit.
	files, err := filepath.Glob(filepath.Join(dir, "triage-report-*.json"))
	if err != nil || len(files) != 1 {
		t.Fatal(files, err)
	}
	retained, err := os.ReadFile(files[0])
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Remove(files[0]); err != nil {
		t.Fatal(err)
	}
	failed := decode(call(1, "claim", dir, "--worker", "worker with spaces", "--request", "new request"))
	t.Run("postassignmenterror", func(t *testing.T) {
		if failed.PostAssignmentError == "" || failed.Assignment.ID == "" {
			t.Fatal("missing committed assignment")
		}
		check(t, failed.Actions, "ReplayClaim", binary, "refactor", "work", "claim", dir, "--worker", "worker with spaces", "--request", "new request")
		check(t, failed.Actions, "ReadStart", binary, "refactor", "work", "read", dir, "--task", failed.Assignment.Task.ID, "--revision", failed.Assignment.Task.Revision, "--kind", failed.Assignment.Task.Kind, "--size", "1")
		if failed.Actions["Submit"] != nil || failed.Actions["MoreWork"] != nil || failed.Actions["Release"] == nil {
			t.Error("misleading postassignment actions")
		}
	})
	if err = os.WriteFile(files[0], retained, 0600); err != nil {
		t.Fatal(err)
	}
	recovered := decode(call(0, "claim", dir, "--worker", "worker with spaces", "--request", "new request"))
	if recovered.Assignment.ID != failed.Assignment.ID {
		t.Fatal("presentation recovery duplicated assignment")
	}
}

func TestTriageOrdinaryHelp(t *testing.T) {
	var out, stderr bytes.Buffer
	if runContext(context.Background(), []string{"--help"}, &out, &stderr) != 0 || !strings.Contains(out.String(), "refactor work --help") {
		t.Error("global help lacks work route")
	}
	if !strings.Contains(out.String(), refactoringUsage) || !strings.Contains(out.String(), refactoringReadUsage) || strings.Contains(out.String(), "refactor CENSUS_DIRECTORY --direction outgoing|incoming [--structure STRUCTURE_DIRECTORY]") {
		t.Error("P1 top-level refactor help must contain current analysis/read synopses and no obsolete synopsis")
	} else {
		t.Log("P1 top-level refactor help matches current analysis/read synopses")
	}
	out.Reset()
	if runRefactorWork(context.Background(), []string{"--help"}, &out, &stderr) != 0 {
		t.Fatal("help failed")
	}
	for _, s := range []string{"selected pair", "endpoint", "Unread", "NEW request", "identical answer", "release", "investigate-further", "insufficient-evidence", "authority=0"} {
		if !strings.Contains(out.String(), s) {
			t.Errorf("help missing %q", s)
		}
	}
}
