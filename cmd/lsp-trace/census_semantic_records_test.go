//go:build darwin || linux

package main

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	ai "lsp-trace/internal/applicationinventory"
)

type semanticRecordFake struct {
	calls   int
	binding ai.RecordBinding
	answer  []byte
}

func (f *semanticRecordFake) SubmitRecord(ctx context.Context, task string, binding ai.RecordBinding, answer []byte) (ai.DurableTask, error) {
	f.calls++
	if task != "exact" {
		return ai.DurableTask{}, errors.New("stale")
	}
	f.binding = binding
	f.answer = answer
	return ai.DurableTask{TaskID: "next", Status: "PENDING"}, nil
}
func TestSemanticRecordEnvelope(t *testing.T) {
	binding := ai.RecordBinding{Version: ai.RecordsVersionV1, RunID: strings.Repeat("a", 64), Index: 1, LeadID: "fixture", SHA256: "sha256:" + strings.Repeat("b", 64), Bytes: 12345}
	semantic := json.RawMessage(`{"verdict":"COMPLETE","target_role":"Synthetic fixture","consumer_need":{"status":"UNRESOLVED","value":""},"provided_behavior":{"value":"Authored fixture only","consumer_relative":false},"boundary_contribution":"Parser test","limitations":[]}`)
	raw, _ := json.Marshal(struct {
		Binding ai.RecordBinding
		Answer  json.RawMessage
	}{binding, semantic})
	f := &semanticRecordFake{}
	out, e := censusRecordAnswer(context.Background(), f, binding.RunID, "exact", raw)
	if e != nil || f.calls != 1 || out.Binding != binding || f.binding != binding || out.Task.TaskID != "next" {
		t.Fatal("binding relay", e)
	}
	var adapter struct{ Status, Text string }
	if json.Unmarshal(f.answer, &adapter) != nil || adapter.Status != "COMPLETE" || !json.Valid([]byte(adapter.Text)) {
		t.Fatal("native adapter not used")
	}
	for _, invalid := range [][]byte{append(append([]byte(nil), raw...), []byte(`{}`)...), []byte(`{"Binding":{},"Answer":{},"Unknown":true}`), []byte(`{"Binding":{},"Answer":{}}`)} {
		before := f.calls
		if _, e = censusRecordAnswer(context.Background(), f, binding.RunID, "exact", invalid); e == nil || f.calls != before {
			t.Fatal("invalid envelope submitted")
		}
	}
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	before := f.calls
	if _, e = censusRecordAnswer(canceled, f, binding.RunID, "exact", raw); !errors.Is(e, context.Canceled) || f.calls != before {
		t.Fatal("cancellation not preserved", e)
	}
}
func TestSemanticRecordInputEOFAndCancellation(t *testing.T) {
	// Whitespace is legal JSON framing, not a reason to impose a total transport cap.
	input := strings.Repeat(" ", 128<<10) + `{"Binding":{},"Answer":{}}`
	raw, e := readCensusDurableInputBound(context.Background(), strings.NewReader(input), 0)
	if e != nil || string(raw) != input {
		t.Fatal("internal transport ceiling", e)
	}
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	if _, e = readCensusDurableInputBound(canceled, strings.NewReader(input), 0); e == nil {
		t.Fatal("canceled input read")
	}
}
