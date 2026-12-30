package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"lsp-trace/refactoring"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestPairTriageCLIChild(t *testing.T) {
	if os.Getenv("LSP_PAIR_TRIAGE_CHILD") != "1" {
		return
	}
	for i, a := range os.Args {
		if a == "--" {
			os.Exit(runRefactor(context.Background(), os.Args[i+1:], os.Stdout, os.Stderr))
		}
	}
	os.Exit(2)
}
func TestPairTriageCLI(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "input.json")
	dir := filepath.Join(root, "job")
	symbols := []refactoring.Symbol{{ID: "a"}, {ID: "b"}, {ID: "c"}}
	report := refactoring.Report{Version: refactoring.Version, Policy: refactoring.Policy, Qualification: refactoring.Qualification, Completeness: "UNKNOWN", Absence: "PROHIBITED", SourceCeiling: "ANALYZED_VERSION_UNVERIFIED", Direction: "outgoing", Scope: "ALL_ELIGIBLE_PAIRS", PositionEncoding: "utf-16", PairCount: 2}
	for _, s := range symbols {
		report.Candidates = append(report.Candidates, refactoring.Candidate{Symbol: s, State: "UNASSESSED", Limitations: []string{strings.Repeat("unknown\r\n", 5000)}})
	}
	for i := 0; i < 2; i++ {
		report.Pairs = append(report.Pairs, refactoring.Pair{Left: symbols[i], Right: symbols[i+1], LeftState: "UNASSESSED", RightState: "UNASSESSED", State: "UNASSESSED"})
	}
	raw, e := json.Marshal(report)
	if e != nil {
		t.Fatal(e)
	}
	if e = os.WriteFile(source, raw, 0600); e != nil {
		t.Fatal(e)
	}
	binary, e := os.Executable()
	if e != nil {
		t.Fatal(e)
	}
	command := func(ok bool, args ...string) []byte {
		t.Helper()
		cmd := exec.Command(binary, append([]string{"-test.run=^TestPairTriageCLIChild$", "--", "work"}, args...)...)
		cmd.Env = append(os.Environ(), "LSP_PAIR_TRIAGE_CHILD=1")
		var stdout, stderr bytes.Buffer
		cmd.Stdout = &stdout
		cmd.Stderr = &stderr
		e := cmd.Run()
		if (e == nil) != ok {
			t.Fatalf("%v: %v %s %s", args, e, stdout.String(), stderr.String())
		}
		return stdout.Bytes()
	}
	command(true, "start", source, dir, "--pair", "0", "--pair", "1")
	var a, b, replay refactoring.TriageWork
	if e = json.Unmarshal(command(true, "claim", dir, "--worker", "A", "--request", "A1"), &a); e != nil {
		t.Fatal(e)
	}
	if a.Reading == nil || a.Example == nil || a.Reading.Next == "" {
		t.Fatal("claim missing reading/answer handoff")
	}
	if e = json.Unmarshal(command(true, "claim", dir, "--worker", "A", "--request", "A1"), &replay); e != nil {
		t.Fatal(e)
	}
	if !reflect.DeepEqual(a, replay) {
		t.Fatal("fresh-process claim replay differs")
	}
	command(false, "claim", dir, "--worker", "B", "--request", "A1")
	if e = json.Unmarshal(command(true, "claim", dir, "--worker", "B", "--request", "B1"), &b); e != nil {
		t.Fatal(e)
	}
	if a.Assignment.Task == b.Assignment.Task {
		t.Fatal("competing worker got active task")
	}
	command(true, "read", dir, "--task", a.Assignment.Task.ID, "--after", a.Reading.Next)
	var page refactoring.TriagePage
	if e = json.Unmarshal(command(true, "read", dir, "--task", a.Assignment.Task.ID, "--after", a.Reading.Replay), &page); e != nil || !reflect.DeepEqual(page, *a.Reading) {
		t.Fatal("replay after unrelated claim", e)
	}
	command(true, "release", dir, "--assignment", b.Assignment.ID, "--worker", "B")
	answer := *a.Example
	answer.Disposition = "investigate-further"
	answer.Rationale = "Reported evidence needs investigation."
	raw, e = json.Marshal(answer)
	if e != nil {
		t.Fatal(e)
	}
	answerPath := filepath.Join(root, "answer.json")
	if e = os.WriteFile(answerPath, raw, 0600); e != nil {
		t.Fatal(e)
	}
	// Persist successfully, then fail acknowledgement delivery.
	var stderr bytes.Buffer
	if code := runRefactor(context.Background(), []string{"work", "submit", dir, answerPath}, triageFailWriter{}, &stderr); code != 1 {
		t.Fatal("output failure was hidden", code)
	}
	var receipt refactoring.TriageReceipt
	if e = json.Unmarshal(command(true, "submit", dir, answerPath), &receipt); e != nil || !receipt.Accepted || !receipt.Duplicate {
		t.Fatal("lost acknowledgement retry", receipt, e)
	}
	var more refactoring.TriageWork
	if e = json.Unmarshal(command(true, "claim", dir, "--worker", "A", "--request", "A2"), &more); e != nil {
		t.Fatal(e)
	}
	if more.Assignment.Task != b.Assignment.Task {
		t.Fatal("new request failed to obtain second task")
	}
	_, release, e := inventoryAdmit(filepath.Join(dir, "triage.json"))
	if e != nil {
		t.Fatal(e)
	}
	command(false, "claim", dir, "--worker", "C", "--request", "C1")
	if e = release(); e != nil {
		t.Fatal(e)
	}
	command(true, "release", dir, "--assignment", more.Assignment.ID, "--worker", "A")
	files, e := filepath.Glob(filepath.Join(dir, "triage-report-*.json"))
	if e != nil || len(files) != 1 {
		t.Fatal(files, e)
	}
	original, e := os.ReadFile(files[0])
	if e != nil {
		t.Fatal(e)
	}
	if e = os.Remove(files[0]); e != nil {
		t.Fatal(e)
	}
	var failed refactoring.TriageWork
	if e = json.Unmarshal(command(false, "claim", dir, "--worker", "C", "--request", "C1"), &failed); e != nil || failed.Assignment.ID == "" || failed.PostAssignmentError == "" {
		t.Fatal("postclaim failure lost claim", failed, e)
	}
	if e = os.WriteFile(files[0], original, 0600); e != nil {
		t.Fatal(e)
	}
	var recovered refactoring.TriageWork
	if e = json.Unmarshal(command(true, "claim", dir, "--worker", "C", "--request", "C1"), &recovered); e != nil || recovered.Assignment.ID != failed.Assignment.ID || recovered.Reading == nil {
		t.Fatal("postclaim recovery", e)
	}
	for _, args := range [][]string{{"claim", dir, "--worker", "A", "--request", "x", "--size", "0"}, {"read", dir, "--task", a.Assignment.Task.ID, "--size", "1", "--size", "2"}, {"claim", dir, "--worker", "A", "--request", "x", "--unknown", "x"}} {
		command(false, args...)
	}
}

type triageFailWriter struct{}

func (triageFailWriter) Write([]byte) (int, error) {
	return 0, errors.New("deliberate acknowledgement loss")
}
