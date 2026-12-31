package refactoring

import (
	"context"
	"encoding/json"
	"testing"

	"lsp-trace/internal/publication"
)

func TestTriageHistoricalPrefixAndVersion(t *testing.T) {
	ctx := context.Background()
	source, dir := triageFixture(t)
	j, e := StartTriage(ctx, source, dir, []int{0})
	if e != nil {
		t.Fatal(e)
	}
	released, e := j.Claim(ctx, "a", "release")
	if e != nil {
		t.Fatal(e)
	}
	if _, e = j.Release(ctx, released.Assignment.ID, "a"); e != nil {
		t.Fatal(e)
	}
	author, e := j.Claim(ctx, "a", "a")
	if e != nil {
		t.Fatal(e)
	}
	answer := *author.Example
	answer.Contribution = []byte(`{"Disposition":"investigate-further","Rationale":"Evidence."}`)
	if _, e = j.Submit(ctx, answer); e != nil {
		t.Fatal(e)
	}
	blocked, e := j.Claim(ctx, "a", "blocked")
	if e != nil || blocked.Disposition != "blocked" {
		t.Fatal(e)
	}
	review, e := j.Claim(ctx, "b", "b")
	if e != nil {
		t.Fatal(e)
	}
	decision := *review.Example
	decision.Decision, _ = json.Marshal(TriageDecision{review.Assignment.Task.Candidate, "approve", "Reviewed."})
	if _, e = j.Submit(ctx, decision); e != nil {
		t.Fatal(e)
	}
	if _, e = j.Claim(ctx, "c", "complete"); e != nil {
		t.Fatal(e)
	}
	original, _ := json.Marshal(j.state)
	changes := map[string]func(*triageSnapshot){
		"older-version": func(s *triageSnapshot) { s.Version = "lsp-trace.pair-triage.v2" },
		"review-before-candidate": func(s *triageSnapshot) {
			s.Assignments[3].At = 0
			s.Assignments[3].ID = triageAssignmentID(s.Run, s.Assignments[3])
			s.Answers[1].Assignment = s.Assignments[3].ID
		},
		"self-review-history": func(s *triageSnapshot) {
			s.Assignments[3].Worker = "a"
			s.Assignments[3].ID = triageAssignmentID(s.Run, s.Assignments[3])
			s.Answers[1].Actor = "a"
			s.Answers[1].Assignment = s.Assignments[3].ID
		},
		"false-complete": func(s *triageSnapshot) {
			a := &s.Assignments[2]
			a.Outcome = "complete"
			a.Disposition = "complete"
			a.ID = triageAssignmentID(s.Run, *a)
		},
		"overlapping-release-boundary": func(s *triageSnapshot) { s.Assignments[0].ReleasedAfter = 2 },
		"missing-release-boundary":     func(s *triageSnapshot) { s.Assignments[0].ReleasedAfter = 0 },
		"decision-byte-corruption": func(s *triageSnapshot) {
			s.Answers[1].Decision = []byte(`{"Candidate":null,"Disposition":"approve","Rationale":"x"}`)
		},
		"duplicate-pair-index": func(s *triageSnapshot) {
			t := triageTask(s.Report, 0, Pair{Left: Symbol{ID: "other-left"}, Right: Symbol{ID: "other-right"}})
			s.Tasks = append(s.Tasks, t)
			s.Run = triageIdentity(struct {
				Version string
				Report  publication.StoredObject
				Tasks   []TriageTask
			}{TriageVersion, s.Report, s.Tasks})
		},
	}
	for name, change := range changes {
		t.Run(name, func(t *testing.T) {
			var s triageSnapshot
			if e := json.Unmarshal(original, &s); e != nil {
				t.Fatal(e)
			}
			change(&s)
			if e := j.save(ctx, s); e != nil {
				t.Fatal(e)
			}
			if _, e := OpenTriage(dir); e == nil {
				t.Fatal("accepted false history with recomputed envelope")
			}
		})
	}
	if e := j.save(ctx, j.state); e != nil {
		t.Fatal(e)
	}
	if _, e := OpenTriage(dir); e != nil {
		t.Fatal("valid history", e)
	}
}
