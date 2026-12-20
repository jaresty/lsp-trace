//go:build darwin || linux

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	ai "lsp-trace/internal/applicationinventory"
	"lsp-trace/internal/censusresult"
	cat "lsp-trace/internal/provisionalfeaturecatalog"
	"lsp-trace/internal/publication"
)

func cliRecoveryRequest() ai.ReviewerRecoveryRequest {
	answer := []byte("{\n\t\"fixture\":\"first\\nsecond\\rthird\\tfourth\"}\n")
	return ai.ReviewerRecoveryRequest{Binding: ai.ReviewerRecoveryBinding{Version: ai.ReviewerRecoveryVersion, RunID: strings.Repeat("a", 64), SpentTaskID: strings.Repeat("b", 64)}, RecoveryID: strings.Repeat("c", 64), Reason: "authored fixture", Quiescence: ai.ReviewerRecoveryQuiescence, Answer: answer, AnswerSHA256: cat.NativeDigestV3(answer), Corrected: publication.StoredObject{ID: strings.Repeat("d", 64), Bytes: 1}}
}
func TestCensusRecoveryInput(t *testing.T) {
	q := cliRecoveryRequest()
	raw, _ := json.Marshal(q)
	got, e := censusReadRecoveryRequest(context.Background(), bytes.NewReader(raw), q.Binding.RunID, q.Binding.SpentTaskID)
	if e != nil || !bytes.Equal(got.Answer, q.Answer) {
		t.Fatal("P1 exact answer bytes", e)
	}
	for _, kind := range []string{"unknown", "duplicate", "trailing", "oversize", "wrong-run", "wrong-task", "cancelled", "noncanonical"} {
		t.Run(kind, func(t *testing.T) {
			input := raw
			run, task := q.Binding.RunID, q.Binding.SpentTaskID
			ctx := context.Background()
			switch kind {
			case "unknown":
				input = append([]byte(`{"DO_NOT_LEAK":1,`), raw[1:]...)
			case "duplicate":
				input = append([]byte(`{"Reason":"extra",`), raw[1:]...)
			case "trailing":
				input = append(append([]byte(nil), raw...), []byte(" {}")...)
			case "oversize":
				input = bytes.Repeat([]byte("x"), (128<<10)+1)
			case "wrong-run":
				run = strings.Repeat("e", 64)
			case "wrong-task":
				task = strings.Repeat("e", 64)
			case "cancelled":
				var cancel context.CancelFunc
				ctx, cancel = context.WithCancel(ctx)
				cancel()
			case "noncanonical":
				var object any
				json.Unmarshal(raw, &object)
				input, _ = json.Marshal(object)
			}
			got, e := censusReadRecoveryRequest(ctx, bytes.NewReader(input), run, task)
			if e == nil || got.Answer != nil {
				t.Fatal("P1 input accepted", kind)
			}
		})
	}
}
func TestCensusRecoveryNoEOF(t *testing.T) {
	q := cliRecoveryRequest()
	raw, _ := json.Marshal(q)
	read, write, e := os.Pipe()
	if e != nil {
		t.Fatal(e)
	}
	defer read.Close()
	defer write.Close()
	if _, e = write.Write(raw); e != nil {
		t.Fatal(e)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	var out, diag bytes.Buffer
	code := runCensusDurableContext(ctx, []string{"recover-review", q.Binding.RunID, q.Binding.SpentTaskID, "--store", t.TempDir()}, read, &out, &diag)
	d, e := censusresult.DecodeReviewerRecoveryDiagnostic(diag.Bytes())
	if code == 0 || out.Len() != 0 || e != nil || d.Cause != "DEADLINE" || d.Reason != censusresult.RunUnavailable {
		t.Fatal("P1 missing EOF reached store", code, diag.String(), e)
	}
}
func TestCensusRecoveryArgumentAdmission(t *testing.T) {
	q := cliRecoveryRequest()
	raw, _ := json.Marshal(q)
	store := t.TempDir()
	t.Setenv(censusDurableStoreEnv, store)
	for _, args := range [][]string{
		{"recovery-binding", q.Binding.RunID, q.Binding.SpentTaskID},
		{"recover-review", q.Binding.RunID, q.Binding.SpentTaskID},
		{"recovery-binding", q.Binding.RunID, q.Binding.SpentTaskID, "--publication-root", store},
		{"recovery-binding", q.Binding.RunID, q.Binding.SpentTaskID, "--store", store, "--publication-root", store},
		{"recovery-binding", q.Binding.RunID, q.Binding.SpentTaskID, "--store", store, "extra"},
		{"recovery-binding", q.Binding.RunID, q.Binding.SpentTaskID, "--store", store, "--store", store},
		{"recovery-binding", "wrong", q.Binding.SpentTaskID, "--store", store},
		{"recovery-binding", q.Binding.RunID, "wrong", "--store", store},
	} {
		var out, diag bytes.Buffer
		code := runCensusDurable(args, bytes.NewReader(raw), &out, &diag)
		d, e := censusresult.DecodeReviewerRecoveryDiagnostic(diag.Bytes())
		if code == 0 || out.Len() != 0 || e != nil || d.Cause != "INPUT" || d.Retry {
			t.Fatal("P1 argument admission", args[0], code, diag.String(), e)
		}
	}
}
func TestCensusRecoveryDecoration(t *testing.T) {
	for _, schema := range []string{"lsp-trace.durable-inventory-task.v1", "lsp-trace.durable-inventory-task.v2", "lsp-trace.durable-inventory-task.v3", "lsp-trace.durable-inventory-task.v10"} {
		for _, status := range []string{"PUBLISHED", "UNCERTAIN_SPENT"} {
			for name, decorate := range map[string]func(ai.DurableTask) ai.DurableTask{
				"owner":    func(t ai.DurableTask) ai.DurableTask { return censusOwnerTask(t, "/private/fixture") },
				"parent":   func(t ai.DurableTask) ai.DurableTask { return censusTaskStoreContext(t, "/private") },
				"semantic": censusAdvertiseSemanticIO, "reading": censusAdvertiseReading,
			} {
				t.Run(schema+status+name, func(t *testing.T) {
					task := ai.DurableTask{Schema: schema, Status: status, Phase: "Published", RunID: strings.Repeat("a", 64), TaskID: strings.Repeat("b", 64), ReviewerRecovery: &ai.ReviewerRecoveryStatus{Version: ai.ReviewerRecoveryVersion, SpentTaskID: strings.Repeat("c", 64)}}
					task.Contract.Operations = map[string][]string{"task": {"task"}, "current_task": {"task"}, "result": {"result"}, "read": {"bad"}, "submit": {"bad"}, "packet": {"bad"}, "answer": {"bad"}, "record_packet": {"bad"}, "aggregate_view": {"bad"}}
					task = decorate(task)
					for name := range task.Contract.Operations {
						if name != "task" && name != "current_task" && name != "exact_task" && !(name == "result" && status == "PUBLISHED") {
							t.Fatal("P3 forbidden recovery operation", name)
						}
					}
					if len(task.Contract.Operations["current_task"]) == 0 || status == "PUBLISHED" && len(task.Contract.Operations["result"]) == 0 {
						t.Fatal("P3 observation missing")
					}
				})
			}
		}
	}
}
func TestCensusRecoveryDiagnostics(t *testing.T) {
	for _, tc := range []struct {
		err   error
		cause string
	}{{ai.ErrReviewerRecoveryBinding, "BINDING"}, {ai.ErrReviewerRecoveryUnsupported, "UNSUPPORTED"}, {ai.ErrReviewerRecoveryOutput, "OUTPUT"}, {ai.ErrReviewerRecoveryBudget, "BUDGET"}, {context.Canceled, "CANCELED"}, {context.DeadlineExceeded, "DEADLINE"}, {cat.ErrObservationOverflowV3, "OVERFLOW"}, {ai.ErrReviewerRecoveryAccounting, "ACCOUNTING"}, {publication.ErrBoundFileBusy, "BUSY"}, {ai.ErrReviewerRecoveryUnconfirmed, "UNCONFIRMED"}, {errors.New("DO_NOT_LEAK /private/path answer"), "UNCONFIRMED"}} {
		var out bytes.Buffer
		writeCensusRecoveryFailure(&out, "recover-review", censusresult.OperationUnconfirmed, strings.Repeat("a", 64), errors.Join(tc.err, errors.New("DO_NOT_LEAK /private/path")))
		d, e := censusresult.DecodeReviewerRecoveryDiagnostic(out.Bytes())
		if e != nil || d.Cause != tc.cause || d.Action != "OBSERVE_CURRENT_TASK" || d.Retry || strings.Contains(out.String(), "DO_NOT_LEAK") || strings.Contains(out.String(), "/private") {
			t.Fatal("P4 diagnostic", out.String(), e)
		}
	}
}

func TestCensusRecoveryInputWithoutDeadline(t *testing.T) {
	q := cliRecoveryRequest()
	raw, _ := json.Marshal(q)
	r, w, e := os.Pipe()
	if e != nil {
		t.Fatal(e)
	}
	defer r.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		_, e := w.Write(raw)
		if ce := w.Close(); e == nil {
			e = ce
		}
		done <- e
	}()
	got, e := censusReadRecoveryRequest(ctx, r, q.Binding.RunID, q.Binding.SpentTaskID)
	if e != nil || !bytes.Equal(got.Answer, q.Answer) {
		t.Fatal("P5 deadline-free input refused", e)
	}
	if e = <-done; e != nil {
		t.Fatal(e)
	}
	r2, w2, e := os.Pipe()
	if e != nil {
		t.Fatal(e)
	}
	defer r2.Close()
	defer w2.Close()
	ctx2, cancel2 := context.WithCancel(context.Background())
	readDone := make(chan error, 1)
	go func() {
		_, e := censusReadRecoveryRequest(ctx2, r2, q.Binding.RunID, q.Binding.SpentTaskID)
		readDone <- e
	}()
	cancel2()
	select {
	case e = <-readDone:
		if !errors.Is(e, context.Canceled) {
			t.Fatal("P5 cancellation cause", e)
		}
	case <-time.After(time.Second):
		t.Fatal("P5 cancellation failed to interrupt input")
	}
	t.Log("P5 no artificial input deadline; cancellation interrupts owned descriptor")
}
