package refactoring

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestTriageReviewCorrectionHistory(t *testing.T) {
	ctx := context.Background()
	source, dir := triageFixture(t)
	j, e := StartTriage(ctx, source, dir, []int{0})
	if e != nil {
		t.Fatal(e)
	}
	reopen := func() {
		t.Helper()
		var e error
		j, e = OpenTriage(dir)
		if e != nil {
			t.Fatal(e)
		}
	}
	claim := func(actor, request string) TriageWork {
		t.Helper()
		reopen()
		w, e := j.Claim(ctx, actor, request)
		if e != nil {
			t.Fatal(e)
		}
		return w
	}
	contribute := func(w TriageWork, raw string) TriageReceipt {
		t.Helper()
		a := *w.Example
		a.Contribution = []byte(raw)
		r, e := j.Submit(ctx, a)
		if e != nil {
			t.Fatal(e)
		}
		reopen()
		return r
	}
	decide := func(w TriageWork, verdict string) TriageReceipt {
		t.Helper()
		a := *w.Example
		a.Decision, _ = json.Marshal(TriageDecision{w.Assignment.Task.Candidate, verdict, "Controlled report-content review."})
		r, e := j.Submit(ctx, a)
		if e != nil {
			t.Fatal(e)
		}
		reopen()
		return r
	}
	a := claim("author", "a1")
	payload := `{ "Disposition" : "investigate-further", "Rationale" : "Exact UTF-8 λ\\n bytes." }`
	original := *a.Example
	original.Contribution = []byte(payload)
	r := contribute(a, payload)
	candidate := r.Current.Pending
	if candidate == nil || candidate.Content.JSON != payload || candidate.Content.Bytes != len(payload) || candidate.Content.Digest != triageDigest([]byte(payload)) {
		t.Fatal("exact candidate content")
	}
	if claim("author", "self").Disposition != "blocked" {
		t.Fatal("self review must block")
	}
	review := claim("reviewer", "r1")
	oldPage, e := j.Read(ctx, review.Assignment.Task.ID, "", 1)
	if e != nil {
		t.Fatal(e)
	}
	bad := *review.Example
	bad.Decision, _ = json.Marshal(TriageDecision{triageDigest([]byte("other")), "approve", "wrong candidate"})
	if _, e = j.Submit(ctx, bad); e == nil {
		t.Fatal("wrong candidate accepted")
	}
	r = decide(review, "revise")
	if r.Current.NeedsAuthor != true || r.Current.Task.Generation != 2 || r.Current.LatestApproved != nil {
		t.Fatal("revision transition")
	}
	if _, e = j.Read(ctx, review.Assignment.Task.ID, oldPage.Replay, 1); e == nil {
		t.Fatal("history cursor did not stale")
	}
	if w := claim("author", "self"); w.Disposition != "blocked" {
		t.Fatal("blocked replay reconsidered")
	}
	a2 := claim("other-author", "a2")
	r = contribute(a2, payload)
	if r.Current.Pending.ID == candidate.ID || r.Current.Pending.Content.Digest != candidate.Content.Digest {
		t.Fatal("candidate identity must differ from content identity")
	}
	r = decide(claim("reviewer", "r2"), "approve")
	approved := r.Current.LatestApproved.ID
	if r.Current.NeedsAuthor || r.Current.Task.Generation != 3 || len(r.Current.History) != 4 {
		t.Fatal("approval transition")
	}
	if claim("worker", "settled").Disposition != "complete" {
		t.Fatal("ordinary claim reopened approval")
	}
	target := r.Current.Task
	correction, e := j.ClaimTask(ctx, "author", "correction-release", target)
	if e != nil {
		t.Fatal(e)
	}
	if claim("other", "outstanding").Disposition != "waiting" {
		t.Fatal("correction not outstanding")
	}
	if _, e = j.Release(ctx, correction.Assignment.ID, "author"); e != nil {
		t.Fatal(e)
	}
	reopen()
	if claim("other", "after-release").Disposition != "complete" {
		t.Fatal("release failed to settle approval")
	}
	correction, e = j.ClaimTask(ctx, "reviewer", "correction", target)
	if e != nil {
		t.Fatal(e)
	}
	r = contribute(correction, `{"Disposition":"insufficient-evidence","Rationale":"Corrected investigation."}`)
	if r.Current.LatestApproved.ID != approved || r.Current.Pending == nil {
		t.Fatal("pending correction erased approval")
	}
	if claim("reviewer", "self-correction").Disposition != "blocked" {
		t.Fatal("previous reviewer reviewed its own correction")
	}
	r = decide(claim("author", "r3"), "revise")
	if r.Current.LatestApproved.ID != approved {
		t.Fatal("revision erased prior approval")
	}
	a4 := claim("author", "a4")
	r = contribute(a4, payload)
	r = decide(claim("reviewer", "r4"), "approve")
	if r.Current.LatestApproved.ID == approved || len(r.Current.History) != 8 {
		t.Fatal("replacement approval/history")
	}
	if _, e = j.Claim(ctx, "reviewer", "correction"); e == nil {
		t.Fatal("target request accepted without target")
	}
	recovered, e := j.ClaimTask(ctx, "reviewer", "correction", target)
	if e != nil || recovered.Disposition != "completed" {
		t.Fatal("closed target replay", e)
	}
	retry, e := j.Submit(ctx, original)
	if e != nil || !retry.Duplicate || retry.Current.LatestApproved.ID != r.Current.LatestApproved.ID {
		t.Fatal("old exact retry after corrections", e)
	}
}

func TestTriageExactRecoveryAndHistoricalAdmission(t *testing.T) {
	ctx := context.Background()
	source, dir := triageFixture(t)
	j, e := StartTriage(ctx, source, dir, []int{0})
	if e != nil {
		t.Fatal(e)
	}
	w, e := j.Claim(ctx, "a", "a1")
	if e != nil {
		t.Fatal(e)
	}
	a := *w.Example
	a.Contribution = []byte(`{ "Disposition":"investigate-further", "Rationale":"Evidence." }`)
	wire, _ := json.Marshal(TriageAnswerExample(&a))
	decoded, e := DecodeTriageAnswer(wire)
	if e != nil {
		t.Fatal(e)
	}
	// Marshal compacts embedded raw JSON; actual acquisition preserves the nested wire span.
	a = decoded
	r, e := j.Submit(ctx, a)
	if e != nil {
		t.Fatal(e)
	}
	review, e := j.Claim(ctx, "b", "b1")
	if e != nil {
		t.Fatal(e)
	}
	decision := *review.Example
	decision.Decision, _ = json.Marshal(TriageDecision{r.Current.Pending.ID, "approve", "Reviewed."})
	if _, e = j.Submit(ctx, decision); e != nil {
		t.Fatal(e)
	}
	j, e = OpenTriage(dir)
	if e != nil {
		t.Fatal(e)
	}
	before, _ := os.ReadFile(filepath.Join(dir, "triage.json"))
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, e = j.Submit(canceled, a); e == nil {
		t.Fatal("canceled retry")
	}
	after, _ := os.ReadFile(filepath.Join(dir, "triage.json"))
	if !bytes.Equal(before, after) {
		t.Fatal("cancellation mutated snapshot")
	}
	if e = os.Remove(j.reportLocator()); e != nil {
		t.Fatal(e)
	}
	r, e = j.Submit(ctx, a)
	if e != nil || !r.Duplicate || r.Current.LatestApproved == nil || r.Current.Task.Kind != "pair-triage" {
		t.Fatal("exact recovery current", r, e)
	}
	changed := a
	changed.Contribution = append([]byte(" "), a.Contribution...)
	if _, e = j.Submit(ctx, changed); e == nil {
		t.Fatal("payload-byte conflict accepted")
	}
	correction, e := j.ClaimTask(ctx, "a", "correction", r.Current.Task)
	if e != nil {
		t.Fatal(e)
	}
	newer := *correction.Example
	newer.Contribution = a.Contribution
	if _, e = j.Submit(ctx, newer); e == nil {
		t.Fatal("new submission accepted missing report")
	}
	// Recompute all envelope/assignment digests: historical eligibility must still reject.
	s := j.state
	s.Assignments = append([]TriageAssignment(nil), s.Assignments...)
	s.Assignments[len(s.Assignments)-1].Target = nil
	s.Assignments[len(s.Assignments)-1].ID = triageAssignmentID(s.Run, s.Assignments[len(s.Assignments)-1])
	if e = j.save(ctx, s); e != nil {
		t.Fatal(e)
	}
	if _, e = OpenTriage(dir); e == nil {
		t.Fatal("forged ordinary correction eligible at settled prefix")
	}
	if e = j.save(ctx, j.state); e != nil {
		t.Fatal(e)
	}
	reopened, e := OpenTriage(dir)
	if e != nil || !reflect.DeepEqual(reopened.state, j.state) {
		t.Fatal("legitimate history failed", e)
	}
}

func TestTriageStrictPayloadSpans(t *testing.T) {
	source, dir := triageFixture(t)
	j, e := StartTriage(context.Background(), source, dir, []int{0})
	if e != nil {
		t.Fatal(e)
	}
	w, e := j.Claim(context.Background(), "a", "r")
	if e != nil {
		t.Fatal(e)
	}
	task, _ := json.Marshal(w.Assignment.Task)
	envelope := func(payload string) []byte {
		return []byte(`{"Actor":"a","Assignment":"` + w.Assignment.ID + `","Task":` + string(task) + `,"Contribution":` + payload + `}`)
	}
	payload := `{ "Disposition" : "investigate-further", "Rationale" : "λ" }`
	a, e := DecodeTriageAnswer(envelope(payload))
	if e != nil || string(a.Contribution) != payload {
		t.Fatal("exact span", e)
	}
	for _, bad := range []string{`null`, `{}`, `{"disposition":"investigate-further","Rationale":"x"}`, `{"Disposition":"investigate-further","Rationale":null}`, `{"Disposition":"investigate-further","Rationale":"x","Rationale":"y"}`, `{"Disposition":"investigate-further","Rationale":"x","Extra":1}`, string([]byte{'{', 0xff, '}'})} {
		if _, e := DecodeTriageAnswer(envelope(bad)); e == nil {
			t.Fatalf("accepted %q", bad)
		}
	}
	raw := envelope(payload)
	raw = append(raw[:len(raw)-1], []byte(`,"Decision":null}`)...)
	if _, e = DecodeTriageAnswer(raw); e == nil {
		t.Fatal("both payload keys accepted")
	}
	if _, e = j.Submit(context.Background(), a); e != nil {
		t.Fatal(e)
	}
	j, e = OpenTriage(dir)
	if e != nil || string(j.state.Answers[0].Contribution) != payload {
		t.Fatal("persistence compacted payload", e)
	}
}
