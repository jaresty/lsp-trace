package refactoring

import (
	"context"
	"encoding/json"
	"lsp-trace/census"
	"lsp-trace/internal/readablejson"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func triageFixture(t *testing.T) (string, string) {
	t.Helper()
	root := t.TempDir()
	symbols := []Symbol{{ID: "one"}, {ID: "two"}, {ID: "three"}}
	report := Report{Census: census.Reference{ID: strings.Repeat("a", 64), Bytes: 1}, CensusStatus: "completed", CandidateSelection: CandidateSelection, Version: Version, Policy: Policy, Qualification: Qualification, Authority: 0, Accepted: false, Completeness: "UNKNOWN", Absence: "PROHIBITED", SourceCeiling: "ANALYZED_VERSION_UNVERIFIED", Direction: "outgoing", Scope: "ALL_ELIGIBLE_PAIRS", PositionEncoding: "utf-16", PairCount: 2}
	for _, s := range symbols {
		report.Candidates = append(report.Candidates, Candidate{Symbol: s, State: "UNASSESSED", Limitations: []string{strings.Repeat("uncertain evidence 🎯\r\n", 1500)}})
	}
	report.Pairs = []Pair{{Left: symbols[0], Right: symbols[1], LeftState: "UNASSESSED", RightState: "UNASSESSED", State: "UNASSESSED"}, {Left: symbols[1], Right: symbols[2], LeftState: "UNASSESSED", RightState: "UNASSESSED", State: "UNASSESSED"}}
	report.EligibleCount = len(report.Candidates)
	sealReport(&report)
	raw, e := json.Marshal(report)
	if e != nil {
		t.Fatal(e)
	}
	path := filepath.Join(root, "report.json")
	if e = os.WriteFile(path, raw, 0600); e != nil {
		t.Fatal(e)
	}
	return path, filepath.Join(root, "job")
}
func TestPairTriageRecovery(t *testing.T) {
	ctx := context.Background()
	source, dir := triageFixture(t)
	job, e := StartTriage(ctx, source, dir, []int{0, 1})
	if e != nil {
		t.Fatal(e)
	}
	reopen := func() *TriageJob {
		t.Helper()
		j, e := OpenTriage(dir)
		if e != nil {
			t.Fatal(e)
		}
		return j
	}
	a, e := job.Claim(ctx, "A", "request-a")
	if e != nil || a.Disposition != "active" {
		t.Fatal(a, e)
	}
	replay, e := reopen().Claim(ctx, "A", "request-a")
	if e != nil || !reflect.DeepEqual(a, replay) {
		t.Fatal("claim replay", e)
	}
	if _, e = reopen().Claim(ctx, "B", "request-a"); e == nil {
		t.Fatal("request identity conflict accepted")
	}
	page, e := reopen().Read(ctx, a.Assignment.Task.ID, "", 1)
	if e != nil || page.Next == "" {
		t.Fatal("first reading", e)
	}
	var content []byte
	current := page
	for {
		for _, part := range current.Parts {
			if part.Offset != len(content) || part.Bytes != len([]byte(part.Text)) || part.Digest != triageDigest([]byte(part.Text)) || part.Bytes > 16384 || strings.Count(part.Text, "\n") > 1000 {
				t.Fatal("inexact reading part")
			}
			content = append(content, []byte(part.Text)...)
		}
		if current.End {
			break
		}
		current, e = reopen().Read(ctx, a.Assignment.Task.ID, current.Next, 2)
		if e != nil {
			t.Fatal(e)
		}
	}
	if len(content) != page.Bytes || triageDigest(content) != page.Digest {
		t.Fatal("reading concatenation identity")
	}
	restored, e := readablejson.Restore(ctx, content)
	if e != nil {
		t.Fatal("irreversible presentation", e)
	}
	var projection struct {
		Pair struct {
			Path  string
			Value Pair
		}
		Candidates []struct {
			Path  string
			Value Candidate
		}
	}
	if e = json.Unmarshal(restored, &projection); e != nil || projection.Pair.Path != "/Pairs/0" || projection.Pair.Value.Left.ID != "one" || len(projection.Candidates) != 2 || !strings.Contains(projection.Candidates[0].Value.Limitations[0], "🎯\r\n") {
		t.Fatal("selected records changed", e)
	}
	b, e := reopen().Claim(ctx, "B", "request-b")
	if e != nil || b.Assignment.Task == a.Assignment.Task {
		t.Fatal("active task reallocated", e)
	}
	replayPage, e := reopen().Read(ctx, a.Assignment.Task.ID, page.Replay, 1)
	if e != nil || !reflect.DeepEqual(page, replayPage) {
		t.Fatal("unrelated claim invalidated reading", e)
	}
	next, e := reopen().Read(ctx, a.Assignment.Task.ID, page.Next, 1)
	if e != nil || next.Offset != 1 {
		t.Fatal("resume", e)
	}
	if _, e = reopen().Read(ctx, b.Assignment.Task.ID, page.Next, 1); e == nil {
		t.Fatal("cross-task cursor accepted")
	}
	if _, e = reopen().Release(ctx, b.Assignment.ID, "B"); e != nil {
		t.Fatal(e)
	}
	answer := *a.Example
	answer.Contribution = []byte(`{"Disposition":"insufficient-evidence","Rationale":"The reported evidence is insufficient."}`)
	// Discard the initial acknowledgement, reopen and retry exactly.
	if receipt, e := reopen().Submit(ctx, answer); e != nil || !receipt.Accepted || receipt.Duplicate {
		t.Fatal(receipt, e)
	}
	receipt, e := reopen().Submit(ctx, answer)
	if e != nil || !receipt.Accepted || !receipt.Duplicate {
		t.Fatal("lost acknowledgement recovery", receipt, e)
	}
	changed := answer
	changed.Contribution = []byte(`{"Disposition":"insufficient-evidence","Rationale":"different"}`)
	if _, e = reopen().Submit(ctx, changed); e == nil {
		t.Fatal("changed answer retry accepted")
	}
	completed, e := reopen().Claim(ctx, "A", "request-a")
	if e != nil || completed.Disposition != "completed" {
		t.Fatal("completed request allocated work", e)
	}
	more, e := reopen().Claim(ctx, "A", "request-more")
	if e != nil || more.Assignment.Task != b.Assignment.Task {
		t.Fatal("new request did not obtain next task", e)
	}
	if _, e = reopen().Read(ctx, a.Assignment.Task.ID, page.Replay, 1); e == nil {
		t.Fatal("response did not invalidate history-bound reading")
	}
	reportPath := filepath.Join(dir, triagePrefix+job.state.Report.ID+".json")
	raw, e := os.ReadFile(reportPath)
	if e != nil {
		t.Fatal(e)
	}
	raw[len(raw)/2] ^= 1
	if e = os.WriteFile(reportPath, raw, 0600); e != nil {
		t.Fatal(e)
	}
	if _, e = reopen().Read(ctx, a.Assignment.Task.ID, page.Replay, 1); e == nil {
		t.Fatal("corrupt original accepted")
	}
}
func TestPairTriageAdmission(t *testing.T) {
	t.Run("repair-regressions", checkTriageRepair)
	t.Run("answers", checkTriageAnswerBindings)
	t.Run("selected-consistency", checkTriageSelectedConsistency)
	ctx := context.Background()
	for _, indices := range [][]int{{}, {0, 0}, {-1}, {2}} {
		source, dir := triageFixture(t)
		if _, e := StartTriage(ctx, source, dir, indices); e == nil {
			t.Fatalf("invalid selectors accepted: %v", indices)
		}
	}
	for _, mutation := range []string{"duplicate", "policy", "authority", "ambiguous", "contradiction", "unknown"} {
		t.Run(mutation, func(t *testing.T) {
			source, dir := triageFixture(t)
			raw, e := os.ReadFile(source)
			if e != nil {
				t.Fatal(e)
			}
			var r Report
			if e = json.Unmarshal(raw, &r); e != nil {
				t.Fatal(e)
			}
			switch mutation {
			case "policy":
				r.Policy = "other"
			case "authority":
				r.Authority = 1
			case "ambiguous":
				r.Candidates = append(r.Candidates, r.Candidates[0])
			case "contradiction":
				r.Pairs[0].LeftState = "OBSERVED_EMPTY"
			}
			r.EligibleCount = len(r.Candidates)
			sealReport(&r)
			raw, e = json.Marshal(r)
			if e != nil {
				t.Fatal(e)
			}
			if mutation == "duplicate" {
				raw = append([]byte(`{"Version":"duplicate",`), raw[1:]...)
			}
			if mutation == "unknown" {
				raw = append([]byte(`{"Unexpected":true,`), raw[1:]...)
			}
			if e = os.WriteFile(source, raw, 0600); e != nil {
				t.Fatal(e)
			}
			if _, e = StartTriage(ctx, source, dir, []int{0}); e == nil {
				t.Fatal("invalid report admitted")
			}
		})
	}
	source, dir := triageFixture(t)
	job, e := StartTriage(ctx, source, dir, []int{0, 1})
	if e != nil {
		t.Fatal(e)
	}
	if _, e = StartTriage(ctx, source, dir, []int{0}); e == nil {
		t.Fatal("overwritten job")
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, e = job.Claim(canceled, "a", "canceled"); e == nil {
		t.Fatal("canceled claim accepted")
	}
	if len(job.state.Assignments) != 0 {
		t.Fatal("failed claim changed state")
	}
	// A snapshot replacement failure cannot return a successful claim.
	if e = os.Remove(filepath.Join(dir, "triage.json")); e != nil {
		t.Fatal(e)
	}
	if e = os.Mkdir(filepath.Join(dir, "triage.json"), 0700); e != nil {
		t.Fatal(e)
	}
	if _, e = job.Claim(ctx, "a", "failure"); e == nil {
		t.Fatal("save failure accepted")
	}
	if len(job.state.Assignments) != 0 {
		t.Fatal("failed save changed owner")
	}
}
