package inventory

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	dr "lsp-trace/internal/describerequest"
	tp "lsp-trace/internal/targetpacket"
)

// Supplemental mechanics fixture; the real-acquisition bridge lives in cmd/lsp-trace.
func sample(t *testing.T) Batch {
	t.Helper()
	trace := []byte(`{"observation":"controlled mechanics only"}`)
	u := SourceUnit{Version: tp.PrivateSourceVersion, ID: digest(trace), SourceDigest: digest([]byte("source file")), Body: "func f() {}", URI: "file:///controlled/f.go", ClaimCeiling: tp.PrivateSourceCeiling}
	q, err := dr.FormatMixedFolderRequest(u, []byte(`{"source":"func f() {}"}`), 0, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	return Batch{Evidence: []Evidence{{Ref: EvidenceRef(u.ID), Unit: u, Request: q, Trace: trace}}, Coverage: SourceCoverage{Run: "capture", Plan: "plan", Denominator: "frozen", PlanMembers: 1, EligibleSources: 1}}
}
func description(role string) Answer {
	return Answer{Actor: "author-process", Description: []byte(`{"verdict":"COMPLETE","target_role":"` + role + `","consumer_need":{"status":"UNRESOLVED","value":""},"provided_behavior":{"value":"returns a value","consumer_relative":false},"boundary_contribution":"bounded observation","limitations":["runtime use unknown"]}`)}
}

// Mechanics tests discover their one record before explicitly reading it.
func firstItemRead(o *Owner, run RunID) (View, error) {
	v, err := o.Read(run, Selection{})
	if err != nil || len(v.Index) == 0 {
		return v, err
	}
	return o.Read(run, Selection{Evidence: []EvidenceRef{v.Index[0].Evidence}})
}
func ready(t *testing.T, o *Owner, run RunID) View {
	t.Helper()
	end := time.After(5 * time.Second)
	for {
		v, e := o.Read(run, Selection{})
		if e != nil {
			t.Fatal(e)
		}
		if v.Status != "acquiring" {
			v, e = firstItemRead(o, run)
			if e != nil {
				t.Fatal(e)
			}
			return v
		}
		select {
		case <-end:
			t.Fatal("acquisition did not finish")
		case <-time.After(time.Millisecond):
		}
	}
}
func startSample(t *testing.T) (*Owner, RunID, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "run.json")
	b := sample(t)
	o, e := New(path, func(context.Context, Scope) (Batch, error) { return b, nil })
	if e != nil {
		t.Fatal(e)
	}
	run, e := o.Start(t.Context(), Scope{Roots: []string{"controlled"}})
	if e != nil {
		t.Fatal(e)
	}
	ready(t, o, run)
	return o, run, path
}
func TestLifecycle(t *testing.T) {
	o, run, path := startSample(t)
	v, _ := firstItemRead(o, run)
	original := v.Items[0].Evidence
	if v.Next == nil || v.Coverage.Source.Denominator != "frozen" || original.Unit.Body == "" {
		t.Fatal("P1 reader missing actual content, work or coverage")
	}
	task := *v.Next
	a := description("initial")
	if _, e := o.Submit(t.Context(), run, task.ID, task.Revision, a); e != nil {
		t.Fatal(e)
	}
	v, _ = firstItemRead(o, run)
	review := *v.Next
	c := v.Items[0].Candidate
	if c == nil || v.Items[0].Reviewed != nil || review.Kind != "review" {
		t.Fatal("P2 description published without review")
	}
	if _, e := o.Submit(t.Context(), run, review.ID, review.Revision, Answer{Actor: a.Actor, Review: &Decision{Candidate: c.ID, Approve: true, Reason: "self"}}); !errors.Is(e, ErrInvalid) {
		t.Fatal("P2 self-review admitted", e)
	}
	if _, e := o.Submit(t.Context(), run, review.ID, review.Revision, Answer{Actor: "reviewer", Review: &Decision{Candidate: "wrong", Approve: true, Reason: "wrong"}}); !errors.Is(e, ErrInvalid) {
		t.Fatal("P2 wrong candidate admitted", e)
	}
	accept := Answer{Actor: "reviewer-process", Review: &Decision{Candidate: c.ID, Approve: true, Reason: "controlled protocol check only"}}
	if _, e := o.Submit(t.Context(), run, review.ID, review.Revision, accept); e != nil {
		t.Fatal(e)
	}
	if r, e := o.Submit(t.Context(), run, review.ID, review.Revision, accept); e != nil || !r.Duplicate {
		t.Fatal("P3 duplicate", r, e)
	}
	if _, e := o.Submit(t.Context(), run, task.ID, task.Revision, description("changed retry")); !errors.Is(e, ErrStale) {
		t.Fatal("P3 conflicting old answer", e)
	}
	v, _ = firstItemRead(o, run)
	if v.Coverage.Reviewed != 1 || v.Items[0].Reviewed == nil {
		t.Fatal("P2 no publication")
	}
	correction := v.Items[0].Task
	if _, e := o.Submit(t.Context(), run, correction.ID, correction.Revision, description("correction")); e != nil {
		t.Fatal(e)
	}
	v, _ = firstItemRead(o, run)
	if v.Next.Revision != 2 || !bytes.Equal(v.Items[0].Reviewed.Description, a.Description) {
		t.Fatal("P2 correction lost reviewed predecessor")
	}
	raw, _ := json.Marshal(v.Items[0].Evidence)
	want, _ := json.Marshal(original)
	if !bytes.Equal(raw, want) {
		t.Fatal("P1 originals changed")
	}
	accept.Review.Candidate = v.Items[0].Candidate.ID
	if _, e := o.Submit(t.Context(), run, v.Next.ID, v.Next.Revision, accept); e != nil {
		t.Fatal(e)
	}
	reopened, e := Reopen(path)
	if e != nil {
		t.Fatal(e)
	}
	v, e = firstItemRead(reopened, run)
	if e != nil || v.Items[0].Reviewed.Revision != 2 {
		t.Fatal("P5 reopen", e)
	}
	if r, e := reopened.Submit(t.Context(), run, review.ID, review.Revision, Answer{Actor: "reviewer-process", Review: &Decision{Candidate: c.ID, Approve: true, Reason: "controlled protocol check only"}}); e != nil || !r.Duplicate {
		t.Fatal("P3 reopened receipt", r, e)
	}
	if e := reopened.Cancel(run); e != nil {
		t.Fatal(e)
	}
	v, _ = firstItemRead(reopened, run)
	if v.Status != "canceled" || v.Items[0].Reviewed == nil || v.Next != nil {
		t.Fatal("P4 cancel lost results")
	}
	if _, e := reopened.Submit(t.Context(), run, v.Items[0].Task.ID, v.Items[0].Task.Revision, description("after cancel")); !errors.Is(e, ErrCanceled) {
		t.Fatal("P4 canceled submit", e)
	}
	// Caller mutation must not alter the owner or persisted evidence.
	v.Items[0].Evidence.Trace[0] = '!'
	v2, _ := firstItemRead(reopened, run)
	if v2.Items[0].Evidence.Trace[0] == '!' {
		t.Fatal("P1 aliased read")
	}
}
func TestCancelAndInterruptedAcquisition(t *testing.T) {
	path := filepath.Join(t.TempDir(), "run.json")
	entered := make(chan struct{})
	exited := make(chan struct{})
	o, e := New(path, func(ctx context.Context, _ Scope) (Batch, error) {
		close(entered)
		<-ctx.Done()
		close(exited)
		return Batch{}, ctx.Err()
	})
	if e != nil {
		t.Fatal(e)
	}
	run, e := o.Start(t.Context(), Scope{Roots: []string{"controlled"}})
	if e != nil {
		t.Fatal(e)
	}
	<-entered
	t.Cleanup(func() { _ = o.Cancel(run); <-exited })
	// Copy a crash-time snapshot; reopening cannot call the uncertain adapter.
	raw, e := os.ReadFile(path)
	if e != nil {
		t.Fatal(e)
	}
	copyPath := filepath.Join(t.TempDir(), "interrupted.json")
	if e = os.WriteFile(copyPath, raw, 0600); e != nil {
		t.Fatal(e)
	}
	r, e := Reopen(copyPath)
	if e != nil {
		t.Fatal(e)
	}
	v, _ := r.Read(run, Selection{})
	if v.Status != "interrupted" || v.Next != nil {
		t.Fatal("P5 false completion", v.Status)
	}
	if e = o.Cancel(run); e != nil {
		t.Fatal(e)
	}
	select {
	case <-exited:
	case <-time.After(time.Second):
		t.Fatal("P4 acquisition not interrupted")
	}
	v, _ = o.Read(run, Selection{})
	if v.Status != "canceled" {
		t.Fatal("P4 late acquisition overwrote cancel")
	}
}
func TestSnapshotFailureAndValidation(t *testing.T) {
	o, run, path := startSample(t)
	v, _ := o.Read(run, Selection{})
	task := *v.Next
	if e := os.Rename(filepath.Dir(path), filepath.Dir(path)+"-moved"); e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { _ = os.RemoveAll(filepath.Dir(path) + "-moved") })
	if _, e := o.Submit(t.Context(), run, task.ID, task.Revision, description("not saved")); e == nil {
		t.Fatal("P5 persistence failure reported success")
	}
	v, _ = firstItemRead(o, run)
	if v.Items[0].Candidate != nil {
		t.Fatal("P5 failed save changed state")
	}
	_, _, path = startSample(t)
	raw, e := os.ReadFile(path)
	if e != nil {
		t.Fatal(e)
	}
	raw = bytes.Replace(raw, []byte("func f() {}"), []byte("func bad() {}"), 1)
	if e = os.WriteFile(path, raw, 0600); e != nil {
		t.Fatal(e)
	}
	if _, e = Reopen(path); e == nil {
		t.Fatal("P5 corrupt snapshot admitted")
	}
}
