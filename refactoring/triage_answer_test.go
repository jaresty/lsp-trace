package refactoring

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func checkTriageAnswerBindings(t *testing.T) {
	ctx := context.Background()
	source, dir := triageFixture(t)
	job, e := StartTriage(ctx, source, dir, []int{0})
	if e != nil {
		t.Fatal(e)
	}
	work, e := job.Claim(ctx, "actor", "request")
	if e != nil {
		t.Fatal(e)
	}
	answer := *work.Example
	answer.Contribution = []byte(`{"Disposition":"insufficient-evidence","Rationale":"Insufficient reported evidence."}`)
	changes := map[string]func(*TriageAnswer){
		"actor":         func(a *TriageAnswer) { a.Actor = "other" },
		"assignment":    func(a *TriageAnswer) { a.Assignment = "other" },
		"task":          func(a *TriageAnswer) { a.Task.ID = "other" },
		"revision":      func(a *TriageAnswer) { a.Task.Revision = "other" },
		"pair":          func(a *TriageAnswer) { a.Task.Pair++ },
		"report digest": func(a *TriageAnswer) { a.Task.Report.ID = strings.Repeat("a", 64) },
		"report length": func(a *TriageAnswer) { a.Task.Report.Bytes++ },
		"endpoint":      func(a *TriageAnswer) { a.Task.Left = "other" },
		"kind":          func(a *TriageAnswer) { a.Task.Kind = "approve" },
		"disposition":   func(a *TriageAnswer) { a.Contribution = []byte(`{"Disposition":"approved","Rationale":"x"}`) },
		"blank": func(a *TriageAnswer) {
			a.Contribution = []byte(`{"Disposition":"investigate-further","Rationale":"  "}`)
		},
		"utf8": func(a *TriageAnswer) { a.Contribution = []byte{0xff} },
	}
	for name, change := range changes {
		t.Run(name, func(t *testing.T) {
			a := answer
			change(&a)
			if _, e := job.Submit(ctx, a); e == nil {
				t.Fatal("invalid binding accepted")
			}
			if len(job.state.Answers) != 0 || job.state.Assignments[0].Disposition != "active" {
				t.Fatal("failed answer changed snapshot")
			}
		})
	}
	raw, e := json.Marshal(TriageAnswerExample(&answer))
	if e != nil {
		t.Fatal(e)
	}
	for name, changed := range map[string][]byte{
		"unknown":      append([]byte(`{"Unknown":true,`), raw[1:]...),
		"duplicate":    append([]byte(`{"Actor":"actor",`), raw[1:]...),
		"case":         []byte(strings.Replace(string(raw), `"Actor":`, `"actor":`, 1)),
		"missing pair": []byte(strings.Replace(string(raw), `"Pair":0,`, "", 1)),
		"null pair":    []byte(strings.Replace(string(raw), `"Pair":0`, `"Pair":null`, 1)),
		"trailing":     append(append([]byte(nil), raw...), []byte(" {}")...),
	} {
		t.Run(name, func(t *testing.T) {
			if _, e := DecodeTriageAnswer(changed); e == nil {
				t.Fatal("invalid response shape accepted")
			}
		})
	}
	if receipt, e := job.Submit(ctx, answer); e != nil || !receipt.Accepted {
		t.Fatal(receipt, e)
	}
}
