package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"

	"lsp-trace/census"
	"lsp-trace/internal/sourceobject"
	"lsp-trace/refactoring"
)

// Presentation-only variations start from real capture analysis; added long text
// is test report content, never claimed to pass fresh source revalidation.
func triageCLIReport(t *testing.T, candidateText, headerText string) refactoring.Report {
	t.Helper()
	d, ref, _, _ := projectionFixture(t, projectionOptions{})
	r, err := refactoring.Analyze(context.Background(), ref, "incoming", nil, d)
	if err != nil {
		t.Fatal(err)
	}
	if candidateText != "" {
		for i := range r.Candidates {
			r.Candidates[i].Limitations = append(r.Candidates[i].Limitations, candidateText)
		}
	}
	if headerText != "" {
		r.Limitations = append(r.Limitations, headerText)
	}
	r.Revision = sourceobject.Identity{}
	raw, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(raw)
	r.Revision = sourceobject.Identity{Digest: fmt.Sprintf("sha256:%x", sum), ByteLength: uint64(len(raw))}
	return r
}

func TestRefactorCaptureCLIChild(t *testing.T) {
	if os.Getenv("REFACTOR_CAPTURE_CHILD") != "1" {
		return
	}
	for i, arg := range os.Args {
		if arg == "--" {
			os.Exit(runContext(context.Background(), os.Args[i+1:], os.Stdout, os.Stderr))
		}
	}
	os.Exit(2)
}
func TestRefactorCaptureCLIProcesses(t *testing.T) {
	d, _, workspace, manifest := projectionFixture(t, projectionOptions{supportOnly: true})
	fixtureConfig(t, "artifact_store = "+strconv.Quote(d.Artifacts.Path())+"\n")
	binary := os.Getenv("REFACTOR_CAPTURE_BINARY")
	prefix := []string{}
	if binary == "" {
		var err error
		binary, err = os.Executable()
		if err != nil {
			t.Fatal(err)
		}
		prefix = []string{"-test.run=^TestRefactorCaptureCLIChild$", "--"}
	}
	sequence := 0
	command := func(ok bool, args ...string) []byte {
		t.Helper()
		sequence++
		cmd := exec.Command(binary, append(append([]string{}, prefix...), args...)...)
		cmd.Env = append(os.Environ(), "REFACTOR_CAPTURE_CHILD=1")
		var out, stderr bytes.Buffer
		cmd.Stdout = &out
		cmd.Stderr = &stderr
		err := cmd.Run()
		if dir := os.Getenv("REFACTOR_CAPTURE_LOG_DIR"); dir != "" {
			raw, _ := json.MarshalIndent(struct {
				Args                  []string
				Stdout, Stderr, Error string
			}{args, out.String(), stderr.String(), fmt.Sprint(err)}, "", "  ")
			if e := os.WriteFile(filepath.Join(dir, fmt.Sprintf("refactor-cli-%02d.json", sequence)), raw, 0600); e != nil {
				t.Fatal(e)
			}
		}
		if ok && err != nil || !ok && err == nil {
			t.Fatalf("P4 command %v: %v\n%s\n%s", args, err, stderr.String(), out.String())
		}
		return append([]byte{}, out.Bytes()...)
	}
	raw := command(true, "refactor", filepath.Dir(manifest), "--direction", "outgoing")
	r, err := refactoring.DecodeReport(raw)
	if err != nil {
		t.Fatal("P3 CLI report", err)
	}
	if r.CandidateSelection != refactoring.CandidateSelection || r.CensusStatus != "completed" {
		t.Fatal("P2 selection/status")
	}
	report := filepath.Join(t.TempDir(), "report.json")
	if err := os.WriteFile(report, raw, 0600); err != nil {
		t.Fatal(err)
	}
	projected, err := census.ProjectCaptureReference(context.Background(), r.Census, d)
	if err != nil {
		t.Fatal(err)
	}
	unreported := ""
	for _, occurrence := range projected.Symbols.Occurrences {
		if occurrence.Name == "f" && occurrence.SourceResolution == "verified-support-source" {
			unreported = occurrence.Occurrence
			break
		}
	}
	if unreported == "" {
		t.Fatal("P4 fixture lacks unreported support occurrence")
	}
	selected, support := "", ""
	for _, c := range r.Candidates {
		if c.Symbol.SupportSource && !c.Symbol.SelectedSource {
			t.Fatal("P2 support candidate")
		}
		if len(c.Symbol.Occurrences) > 0 {
			selected = c.Symbol.Occurrences[0].Occurrence
		}
		for _, n := range c.Neighbors {
			if n.SupportSource {
				support = n.Occurrences[0].Occurrence
			}
		}
	}
	if selected == "" || support == "" {
		t.Fatal("P4 fixture missing reported selected/support")
	}
	command(false, "refactor", filepath.Dir(manifest), "--direction", "outgoing", "--structure", "old")
	if err := os.Remove(manifest); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(manifest, []byte(`{"Version":"foreign"}`), 0600); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"x.go", "y.go"} {
		if err := os.Remove(filepath.Join(workspace, name)); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct{ token, role string }{{selected, "VERIFIED_SELECTED_SOURCE_ONLY"}, {support, "VERIFIED_SUPPORT_SOURCE_ONLY"}} {
		pageRaw := command(true, "refactor", "read", report, "--occurrence", tc.token, "--size", "1")
		var page census.CaptureReadingPage
		if json.Unmarshal(pageRaw, &page) != nil || page.SourceVerification != tc.role || page.Source == nil || len(page.Parts) == 0 {
			t.Fatal("P4 source metadata", string(pageRaw))
		}
		replayRaw := command(true, "refactor", "read", report, "--occurrence", tc.token, "--after", page.Replay, "--size", "2")
		var replay census.CaptureReadingPage
		if json.Unmarshal(replayRaw, &replay) != nil || replay.Revision != page.Revision {
			t.Fatal("P4 replay")
		}
		other := selected
		if other == tc.token {
			other = support
		}
		command(false, "refactor", "read", report, "--occurrence", other, "--after", page.Replay)
	}
	command(false, "refactor", "read", report, "--occurrence", "foreign")
	command(false, "refactor", "read", report, "--occurrence", unreported)
	command(false, "refactor", "read", report, "--occurrence", selected, "--size", "0")
	command(false, "refactor", "read", report, "--occurrence", selected, "--occurrence", support)
	bad := filepath.Join(t.TempDir(), "bad.json")
	r.Revision.ByteLength++
	badRaw, _ := json.Marshal(r)
	if err := os.WriteFile(bad, badRaw, 0600); err != nil {
		t.Fatal(err)
	}
	command(false, "refactor", "read", bad, "--occurrence", selected)
	if err := os.Rename(filepath.Join(workspace, ".git"), filepath.Join(workspace, "unavailable-git")); err != nil {
		t.Fatal(err)
	}
	command(false, "refactor", "read", report, "--occurrence", selected)
}
