package refactoring

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"lsp-trace/internal/readablejson"
)

// These guards assert desired behavior, unlike the immutable reviewer probes.
// They run under the existing native TestPairTriageAdmission root.
func checkTriageRepair(t *testing.T) {
	t.Run("candidate-coherence", checkTriageRepairCandidates)
	t.Run("endpoint-identity", checkTriageRepairIDs)
	t.Run("persisted-bindings", checkTriageRepairBindings)
}

func repairReport(t *testing.T) (Report, string, string) {
	t.Helper()
	source, dir := triageFixture(t)
	raw, e := os.ReadFile(source)
	if e != nil {
		t.Fatal(e)
	}
	var report Report
	if e = json.Unmarshal(raw, &report); e != nil {
		t.Fatal(e)
	}
	neighbors := []Symbol{{ID: "neighbor-one"}, {ID: "neighbor-two"}}
	for i := 0; i < 2; i++ {
		report.Candidates[i].State = "OBSERVED_NONEMPTY"
		report.Candidates[i].Neighbors = append([]Symbol(nil), neighbors...)
		report.Candidates[i].ObservedNeighborCount = 2
	}
	shared, union, score := 2, 2, 1.0
	p := &report.Pairs[0]
	p.LeftState = "OBSERVED_NONEMPTY"
	p.RightState = "OBSERVED_NONEMPTY"
	p.State = "ADMITTED"
	p.Admitted = true
	p.Shared = neighbors
	p.SharedCount = &shared
	p.UnionCount = &union
	p.Score = &score
	return report, source, dir
}
func repairSaveReport(t *testing.T, source string, report Report) {
	t.Helper()
	sealReport(&report)
	raw, e := json.Marshal(report)
	if e != nil {
		t.Fatal(e)
	}
	if e = os.WriteFile(source, raw, 0600); e != nil {
		t.Fatal(e)
	}
}
func repairUnassessed(report *Report, state string, neighbors bool) {
	for i := 0; i < 2; i++ {
		report.Candidates[i].State = state
		if !neighbors {
			report.Candidates[i].Neighbors = nil
			report.Candidates[i].ObservedNeighborCount = 0
		}
	}
	p := &report.Pairs[0]
	p.LeftState = state
	p.RightState = state
	p.State = "UNASSESSED"
	p.Admitted = false
	p.Shared = nil
	p.SharedCount = nil
	p.UnionCount = nil
	p.Score = nil
}
func repairEmpty(report *Report, state string) {
	repairUnassessed(report, state, false)
	zero := 0
	report.Pairs[0].State = "OBSERVED_EMPTY_UNION"
	report.Pairs[0].SharedCount = &zero
	report.Pairs[0].UnionCount = &zero
}
func repairRejectBeforeCreation(t *testing.T, report Report, source, dir, assertion string) {
	t.Helper()
	repairSaveReport(t, source, report)
	if _, e := StartTriage(context.Background(), source, dir, []int{0}); e == nil {
		t.Fatal(assertion)
	}
	if _, e := os.Stat(dir); !os.IsNotExist(e) {
		t.Fatalf("invalid input created a job directory: %v", e)
	}
}

func checkTriageRepairCandidates(t *testing.T) {
	for _, side := range []int{0, 1} {
		for _, name := range []string{"count-too-large", "negative-count", "empty-with-neighbors", "nonempty-without-neighbors", "unknown-count", "unknown-duplicate-neighbor"} {
			t.Run([]string{"left/", "right/"}[side]+name, func(t *testing.T) {
				r, source, dir := repairReport(t)
				switch name {
				case "count-too-large":
					r.Candidates[side].ObservedNeighborCount = 99
				case "negative-count":
					r.Candidates[side].ObservedNeighborCount = -1
				case "empty-with-neighbors":
					r.Candidates[side].State = "OBSERVED_EMPTY"
					if side == 0 {
						r.Pairs[0].LeftState = "OBSERVED_EMPTY"
					} else {
						r.Pairs[0].RightState = "OBSERVED_EMPTY"
					}
				case "nonempty-without-neighbors":
					repairEmpty(&r, "OBSERVED_NONEMPTY")
				case "unknown-count":
					repairUnassessed(&r, "PARTIAL", true)
					r.Candidates[side].ObservedNeighborCount = 99
				case "unknown-duplicate-neighbor":
					repairUnassessed(&r, "PARTIAL", true)
					r.Candidates[side].Neighbors = append(r.Candidates[side].Neighbors, r.Candidates[side].Neighbors[0])
					r.Candidates[side].ObservedNeighborCount = 3
				}
				repairRejectBeforeCreation(t, r, source, dir, "P1: contradictory selected candidate admitted")
			})
		}
	}
	for _, name := range []string{"observed-nonempty", "observed-empty", "absent", "unavailable", "partial", "contradictory", "failed"} {
		t.Run("valid/"+name, func(t *testing.T) {
			r, source, dir := repairReport(t)
			switch name {
			case "observed-empty":
				repairEmpty(&r, "OBSERVED_EMPTY")
			case "absent":
				repairUnassessed(&r, "ABSENT", false)
			case "unavailable":
				repairUnassessed(&r, "UNAVAILABLE", false)
			case "partial":
				repairUnassessed(&r, "PARTIAL", true)
			case "contradictory":
				repairUnassessed(&r, "CONTRADICTORY", true)
			case "failed":
				repairUnassessed(&r, "FAILED", true)
			}
			repairSaveReport(t, source, r)
			if name == "unavailable" {
				// Optional report fields may explicitly be null. This is not a binding zero.
				raw, e := os.ReadFile(source)
				if e != nil {
					t.Fatal(e)
				}
				var fields map[string]json.RawMessage
				if e = json.Unmarshal(raw, &fields); e != nil {
					t.Fatal(e)
				}
				var pairs []map[string]json.RawMessage
				if e = json.Unmarshal(fields["Pairs"], &pairs); e != nil {
					t.Fatal(e)
				}
				pairs[0]["Score"] = json.RawMessage("null")
				fields["Pairs"], e = json.Marshal(pairs)
				if e != nil {
					t.Fatal(e)
				}
				raw, e = json.Marshal(fields)
				if e != nil {
					t.Fatal(e)
				}
				if e = os.WriteFile(source, raw, 0600); e != nil {
					t.Fatal(e)
				}
			}
			if _, e := StartTriage(context.Background(), source, dir, []int{0}); e != nil {
				t.Fatal("valid candidate rejected", e)
			}
			job, e := OpenTriage(dir)
			if e != nil {
				t.Fatal("initial null histories rejected", e)
			}
			work, e := job.Claim(context.Background(), "worker", "request")
			if e != nil {
				t.Fatal(e)
			}
			page, e := job.Read(context.Background(), work.Assignment.Task.ID, "", 1000)
			if e != nil || !page.End {
				t.Fatal("complete selected reading", e)
			}
			var text []byte
			for _, part := range page.Parts {
				text = append(text, []byte(part.Text)...)
			}
			restored, e := readablejson.Restore(context.Background(), text)
			if e != nil {
				t.Fatal(e)
			}
			var projection struct {
				Candidates []struct{ Value Candidate }
				Pair       struct{ Value map[string]json.RawMessage }
			}
			if e = json.Unmarshal(restored, &projection); e != nil || len(projection.Candidates) != 2 {
				t.Fatal(e)
			}
			for i, c := range projection.Candidates {
				if c.Value.State != r.Candidates[i].State || c.Value.ObservedNeighborCount != r.Candidates[i].ObservedNeighborCount {
					t.Fatal("candidate state/count was rewritten")
				}
			}
			if name == "unavailable" && !bytes.Equal(projection.Pair.Value["Score"], []byte("null")) {
				t.Fatal("optional null score was lost")
			}
			answer := *work.Example
			answer.Contribution = []byte(`{"Disposition":"insufficient-evidence","Rationale":"Structural repair control only."}`)
			if _, e = job.Submit(context.Background(), answer); e != nil {
				t.Fatal(e)
			}
			job, e = OpenTriage(dir)
			if e != nil {
				t.Fatal(e)
			}
			receipt, e := job.Submit(context.Background(), answer)
			if e != nil || !receipt.Accepted || !receipt.Duplicate {
				t.Fatal("valid response retry failed", e)
			}
		})
	}
}

func checkTriageRepairIDs(t *testing.T) {
	for _, side := range []int{0, 1} {
		for _, id := range []string{"", " ", "\t\r\n", "\u00a0", "\u2003", " \u00a0\t "} {
			t.Run([]string{"left/", "right/"}[side]+"blank="+id, func(t *testing.T) {
				r, source, dir := repairReport(t)
				r.Candidates[side].Symbol.ID = id
				if side == 0 {
					r.Pairs[0].Left.ID = id
				} else {
					r.Pairs[0].Right.ID = id
				}
				repairRejectBeforeCreation(t, r, source, dir, "P2: invalid endpoint ID admitted before publication")
			})
		}
	}
	for _, id := range []string{"ordinary", "node Ω", " padded identity "} {
		t.Run("valid/"+id, func(t *testing.T) {
			r, source, dir := repairReport(t)
			r.Candidates[0].Symbol.ID = id
			r.Pairs[0].Left.ID = id
			repairSaveReport(t, source, r)
			if _, e := StartTriage(context.Background(), source, dir, []int{0}); e != nil {
				t.Fatal(e)
			}
			job, e := OpenTriage(dir)
			if e != nil {
				t.Fatal("admitted identity cannot reopen", e)
			}
			work, e := job.Claim(context.Background(), "worker", "request")
			if e != nil || work.Assignment.Task.Left != id {
				t.Fatal("identity changed", e)
			}
			if _, e = job.Read(context.Background(), work.Assignment.Task.ID, "", 1); e != nil {
				t.Fatal(e)
			}
		})
	}
}

// Replace one binding occurrence, retaining the original Digest verbatim.
func repairSnapshotField(t *testing.T, raw []byte, collection string, index int, field, value string) []byte {
	t.Helper()
	var envelope, state map[string]json.RawMessage
	if e := json.Unmarshal(raw, &envelope); e != nil {
		t.Fatal(e)
	}
	if e := json.Unmarshal(envelope["State"], &state); e != nil {
		t.Fatal(e)
	}
	var rows []map[string]json.RawMessage
	if e := json.Unmarshal(state[collection], &rows); e != nil {
		t.Fatal(e)
	}
	var task map[string]json.RawMessage
	if collection == "Tasks" {
		task = rows[index]
	} else {
		if e := json.Unmarshal(rows[index]["Task"], &task); e != nil {
			t.Fatal(e)
		}
	}
	target := task
	key := field
	if field == "Report.ID" || field == "Report.Bytes" {
		key = field[len("Report."):]
		target = nil
		if e := json.Unmarshal(task["Report"], &target); e != nil {
			t.Fatal(e)
		}
	}
	if _, ok := target[key]; !ok {
		t.Fatal("fixture lacks binding", field)
	}
	if value == "missing" {
		delete(target, key)
	} else {
		target[key] = json.RawMessage(value)
	}
	if key != field {
		task["Report"], _ = json.Marshal(target)
	}
	if collection == "Tasks" {
		rows[index] = task
	} else {
		rows[index]["Task"], _ = json.Marshal(task)
	}
	state[collection], _ = json.Marshal(rows)
	envelope["State"], _ = json.Marshal(state)
	changed, e := json.Marshal(envelope)
	if e != nil {
		t.Fatal(e)
	}
	if bytes.Equal(changed, raw) {
		t.Fatal("mutation did not change snapshot")
	}
	return changed
}

func checkTriageRepairBindings(t *testing.T) {
	ctx := context.Background()
	r, source, dir := repairReport(t)
	repairSaveReport(t, source, r)
	job, e := StartTriage(ctx, source, dir, []int{0})
	if e != nil {
		t.Fatal(e)
	}
	// Null and empty history arrays are both legitimate emitted representations.
	for _, empty := range []bool{false, true} {
		s := job.state
		if empty {
			s.Assignments = []TriageAssignment{}
			s.Answers = []TriageAnswer{}
		}
		if e = job.save(ctx, s); e != nil {
			t.Fatal(e)
		}
		job, e = OpenTriage(dir)
		if e != nil {
			t.Fatal("valid optional histories rejected", e)
		}
	}
	work, e := job.Claim(ctx, "worker", "request")
	if e != nil {
		t.Fatal(e)
	}
	waiting, e := job.Claim(ctx, "other", "waiting")
	if e != nil || waiting.Disposition != "waiting" {
		t.Fatal("waiting control", e)
	}
	answer := *work.Example
	answer.Contribution = []byte(`{"Disposition":"insufficient-evidence","Rationale":"Lost acknowledgement repair control."}`)
	if _, e = job.Submit(ctx, answer); e != nil {
		t.Fatal(e)
	} // Deliberately discard acknowledgement.
	review, e := job.Claim(ctx, "other", "review")
	if e != nil {
		t.Fatal(e)
	}
	decision := *review.Example
	decision.Decision, _ = json.Marshal(TriageDecision{review.Assignment.Task.Candidate, "approve", "Report-content review only."})
	if _, e = job.Submit(ctx, decision); e != nil {
		t.Fatal(e)
	}
	complete, e := job.Claim(ctx, "other", "complete")
	if e != nil || complete.Disposition != "complete" {
		t.Fatal("complete control", e)
	}
	path := filepath.Join(dir, "triage.json")
	original, e := os.ReadFile(path)
	if e != nil {
		t.Fatal(e)
	}
	retry := func() {
		t.Helper()
		opened, e := OpenTriage(dir)
		if e != nil {
			t.Fatal("valid pair zero cannot reopen", e)
		}
		receipt, e := opened.Submit(ctx, answer)
		if e != nil || !receipt.Accepted || !receipt.Duplicate {
			t.Fatal("valid pair-zero duplicate retry failed", e)
		}
	}
	retry()
	reject := func(t *testing.T, changed []byte) {
		t.Helper()
		defer func() {
			if e := os.WriteFile(path, original, 0600); e != nil {
				t.Fatal(e)
			}
		}()
		var old, new map[string]json.RawMessage
		if e := json.Unmarshal(original, &old); e != nil {
			t.Fatal(e)
		}
		if e := json.Unmarshal(changed, &new); e != nil {
			t.Fatal(e)
		}
		if !bytes.Equal(old["Digest"], new["Digest"]) {
			t.Fatal("test changed stored digest")
		}
		if e := os.WriteFile(path, changed, 0600); e != nil {
			t.Fatal(e)
		}
		if _, e := OpenTriage(dir); e == nil {
			t.Fatal("P3: invalid persisted binding normalized into an admitted snapshot")
		}
	}
	for _, collection := range []string{"Tasks", "Assignments", "Answers"} {
		for _, value := range []string{"null", "missing", "-1", "9223372036854775808", "0.5", `"0"`} {
			t.Run(collection+"/Pair/"+value, func(t *testing.T) { reject(t, repairSnapshotField(t, original, collection, 0, "Pair", value)) })
		}
	}
	// Resolve the actual persisted no-work records by their returned identities.
	// Review assignments may be inserted between waiting and complete outcomes.
	var persisted triageEnvelope
	if e := json.Unmarshal(original, &persisted); e != nil {
		t.Fatal(e)
	}
	if persisted.Digest != triageIdentity(persisted.State) {
		t.Fatal("control snapshot has an invalid state digest")
	}
	for _, control := range []struct {
		outcome string
		work    TriageWork
	}{{"waiting", waiting}, {"complete", complete}} {
		t.Run(control.outcome, func(t *testing.T) {
			index, matches := -1, 0
			for i, assignment := range persisted.State.Assignments {
				if assignment.ID == control.work.Assignment.ID {
					index, matches = i, matches+1
				}
			}
			if matches != 1 {
				t.Fatalf("expected one persisted %s assignment %q, got %d", control.outcome, control.work.Assignment.ID, matches)
			}
			assignment := persisted.State.Assignments[index]
			if assignment.Outcome != control.outcome || assignment.Disposition != control.outcome || assignment.Task != (TriageTask{}) {
				t.Fatalf("%s control is not the expected no-work outcome with a full zero Task: %+v", control.outcome, assignment)
			}
			t.Run("explicit-zero", func(t *testing.T) {
				if _, e := OpenTriage(dir); e != nil {
					t.Fatal("explicit zero-valued no-work Task rejected", e)
				}
			})
			// Missing/null zero bindings must normalize to the original typed state.
			// Otherwise ordinary digest rejection could mask a missing schema guard.
			for _, field := range []string{"ID", "Revision", "Kind", "Report", "Pair", "Left", "Right", "Report.ID", "Report.Bytes", "Generation", "Candidate"} {
				for _, value := range []string{"missing", "null"} {
					t.Run(field+"/"+value, func(t *testing.T) {
						changed := repairSnapshotField(t, original, "Assignments", index, field, value)
						var normalized triageEnvelope
						if e := json.Unmarshal(changed, &normalized); e != nil {
							t.Fatal("zero-binding mutation failed typed decoding", e)
						}
						if normalized.Digest != triageIdentity(normalized.State) {
							t.Fatal("zero-binding mutation changed the typed-state digest; schema guard would be masked")
						}
						reject(t, changed)
					})
				}
			}
		})
	}
	retry()
}
