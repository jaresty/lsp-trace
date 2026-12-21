package inventory

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

func TestConcurrentDuplicateAndRejectedCorrection(t *testing.T) {
	o, run, _ := startSample(t)
	v, _ := o.Read(run, Selection{})
	task := *v.Next
	a := description("concurrent")
	var wg sync.WaitGroup
	results := make(chan Receipt, 8)
	errs := make(chan error, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r, e := o.Submit(t.Context(), run, task.ID, task.Revision, a)
			results <- r
			errs <- e
		}()
	}
	wg.Wait()
	close(results)
	close(errs)
	for e := range errs {
		if e != nil {
			t.Fatal(e)
		}
	}
	fresh := 0
	for r := range results {
		if !r.Duplicate {
			fresh++
		}
	}
	if fresh != 1 {
		t.Fatal("accepted update duplicated", fresh)
	}
	v, _ = firstItemRead(o, run)
	task = *v.Next
	if _, e := o.Submit(t.Context(), run, task.ID, task.Revision+1, Answer{}); !errors.Is(e, ErrStale) {
		t.Fatal("stale revision", e)
	}
	reject := Answer{Actor: "separate-reviewer", Review: &Decision{Candidate: v.Items[0].Candidate.ID, Reason: "unsupported feature inference"}}
	if _, e := o.Submit(t.Context(), run, task.ID, task.Revision, reject); e != nil {
		t.Fatal(e)
	}
	v, _ = firstItemRead(o, run)
	if v.Items[0].Reviewed != nil || v.Items[0].Feedback == nil || v.Next.Revision != 2 {
		t.Fatal("rejection published or lost feedback")
	}
	if _, e := o.Read(run, Selection{Evidence: []EvidenceRef{"../not-evidence"}}); !errors.Is(e, ErrInvalid) {
		t.Fatal("unknown selection", e)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, e := o.Submit(ctx, run, v.Next.ID, v.Next.Revision, description("canceled")); !errors.Is(e, context.Canceled) {
		t.Fatal("caller cancellation", e)
	}
	if _, e := o.Submit(t.Context(), run, v.Next.ID, v.Next.Revision, Answer{Actor: "author", Description: []byte(`{"verdict":"COMPLETE"}`)}); !errors.Is(e, ErrInvalid) {
		t.Fatal("semantic validator bypassed", e)
	}
}

func TestAcquisitionFailureAndCallerCancellation(t *testing.T) {
	for _, kind := range []string{"failure", "context", "invalid-evidence"} {
		t.Run(kind, func(t *testing.T) {
			b := sample(t)
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			done := make(chan struct{})
			o, e := New(filepath.Join(t.TempDir(), "run.json"), func(ctx context.Context, _ Scope) (Batch, error) {
				defer close(done)
				switch kind {
				case "failure":
					return b, errors.New("controlled acquisition interruption")
				case "context":
					<-ctx.Done()
					return Batch{}, ctx.Err()
				default:
					b.Evidence[0].Trace = []byte(`{}`)
					return b, nil
				}
			})
			if e != nil {
				t.Fatal(e)
			}
			run, e := o.Start(ctx, Scope{Roots: []string{"controlled"}})
			if e != nil {
				t.Fatal(e)
			}
			if kind == "context" {
				cancel()
			}
			select {
			case <-done:
			case <-time.After(time.Second):
				t.Fatal("context not propagated")
			}
			v := ready(t, o, run)
			want := "failed"
			if kind == "context" {
				want = "canceled"
			}
			if v.Status != want || v.Next != nil || v.Failure == "" {
				t.Fatal("false acquisition outcome", v.Status, v.Failure)
			}
			if kind == "failure" && len(v.Items) != 1 {
				t.Fatal("partial evidence lost")
			}
			r, e := Reopen(o.path)
			if e != nil {
				t.Fatal(e)
			}
			v, e = r.Read(run, Selection{})
			if e != nil || v.Status != want {
				t.Fatal("failed reopen", e)
			}
		})
	}
}

func TestCancelPersistenceRetry(t *testing.T) {
	o, run, path := startSample(t)
	dir := filepath.Dir(path)
	moved := dir + "-moved"
	if e := os.Rename(dir, moved); e != nil {
		t.Fatal(e)
	}
	if e := o.Cancel(run); e == nil {
		t.Fatal("cancellation save failure hidden")
	}
	if e := os.Rename(moved, dir); e != nil {
		t.Fatal(e)
	}
	if e := o.Cancel(run); e != nil {
		t.Fatal(e)
	}
	r, e := Reopen(path)
	if e != nil {
		t.Fatal(e)
	}
	v, _ := r.Read(run, Selection{})
	if v.Status != "canceled" {
		t.Fatal("cancellation retry not persisted")
	}
}

func TestSnapshotSemanticValidation(t *testing.T) {
	o, run, path := startSample(t)
	v, _ := o.Read(run, Selection{})
	if _, e := o.Submit(t.Context(), run, v.Next.ID, v.Next.Revision, description("candidate")); e != nil {
		t.Fatal(e)
	}
	raw, e := os.ReadFile(path)
	if e != nil {
		t.Fatal(e)
	}
	var env envelope
	if e = json.Unmarshal(raw, &env); e != nil {
		t.Fatal(e)
	}
	// A valid outer checksum must not make an impossible task history admissible.
	env.State.Submissions[0].Revision = 99
	body, _ := json.Marshal(env.State)
	env.Digest = digest(body)
	raw, _ = json.Marshal(env)
	if e = os.WriteFile(path, raw, 0600); e != nil {
		t.Fatal(e)
	}
	if _, e = Reopen(path); e == nil {
		t.Fatal("reopen skipped transition validation")
	}
}
