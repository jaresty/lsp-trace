//go:build darwin || linux

package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	ai "lsp-trace/internal/applicationinventory"
	sc "lsp-trace/internal/inventorysuccessor/sourcecontinuation"
	"strings"
	"testing"
)

type semanticIOFake struct {
	t              ai.DurableTask
	raw            []byte
	corrupt        string
	calls, submits int
	answer         []byte
	failure        error
}

func (f *semanticIOFake) Task(_ context.Context, r, id string) (ai.DurableTask, error) {
	if r != f.t.RunID || id != f.t.TaskID {
		return ai.DurableTask{}, errors.New("stale")
	}
	return f.t, nil
}
func (f *semanticIOFake) Read(_ context.Context, r, id, a string, o, n int) (sc.DurableDescribePageV1, error) {
	f.calls++
	p := sc.DurableDescribePageV1{RunID: r, TaskID: id, ArtifactID: a, Offset: o, Total: len(f.raw), Data: append([]byte(nil), f.raw[o:min(o+n, len(f.raw))]...)}
	switch f.corrupt {
	case "task":
		p.TaskID = "other"
	case "offset":
		p.Offset++
	case "total":
		p.Total++
	case "empty":
		p.Data = nil
	case "digest":
		p.Data[0] = 'x'
	}
	return p, nil
}
func (f *semanticIOFake) Submit(_ context.Context, r, id, role string, b []byte) (ai.DurableTask, error) {
	f.submits++
	f.answer = b
	if r != f.t.RunID || id != f.t.TaskID || role != f.t.Role {
		panic("identity")
	}
	return ai.DurableTask{TaskID: "successor", Status: "PENDING"}, f.failure
}
func semanticFixture() *semanticIOFake {
	raw := []byte(`{"body":"` + strings.Repeat("x", 70000) + `"}`)
	return &semanticIOFake{raw: raw, t: ai.DurableTask{RunID: "run", TaskID: "exact", Status: "PENDING", Phase: "Describe", Role: "interpreter", InputSHA256: fmt.Sprintf("sha256:%x", sha256.Sum256(raw)), Artifacts: []sc.DurableDescribeArtifactV1{{ID: "input", Bytes: len(raw)}}}}
}
func TestSemanticPacket(t *testing.T) {
	for _, mode := range []string{"", "task", "offset", "total", "empty", "digest"} {
		t.Run(mode, func(t *testing.T) {
			f := semanticFixture()
			f.corrupt = mode
			b, e := censusSemanticPacket(context.Background(), f, "run", "exact")
			if mode == "" {
				if e != nil || string(b) != string(f.raw) || f.calls != 3 {
					t.Fatal(e, f.calls)
				}
			} else if e == nil || b != nil {
				t.Fatal("accepted corrupt pages")
			}
		})
	}
	f := semanticFixture()
	if _, e := censusSemanticPacket(context.Background(), f, "run", "stale"); e == nil || f.calls != 0 {
		t.Fatal("read stale task")
	}
}
func TestSemanticAnswer(t *testing.T) {
	semantic := []byte(`{"verdict":"COMPLETE","target_role":"Returns a fixed integer.","consumer_need":{"status":"UNRESOLVED","value":""},"provided_behavior":{"value":"Returns 41.","consumer_relative":false},"boundary_contribution":"Exposes a constant.","limitations":["No consumer established."]}`)
	for _, header := range []string{"", "route exact"} {
		f := semanticFixture()
		f.t.Contract.RouteHeader = header
		next, e := censusSemanticAnswer(context.Background(), f, "run", "exact", func() ([]byte, error) { return semantic, nil })
		if e != nil || next.TaskID != "successor" || f.submits != 1 {
			t.Fatal(e)
		}
		raw := strings.TrimPrefix(string(f.answer), header+"\n")
		var v struct{ Status, Text string }
		if json.Unmarshal([]byte(raw), &v) != nil || v.Status != "COMPLETE" || !json.Valid([]byte(v.Text)) {
			t.Fatal(raw)
		}
	}
	f := semanticFixture()
	if _, e := censusSemanticAnswer(context.Background(), f, "run", "stale", func() ([]byte, error) { t.Fatal("read stale input"); return nil, nil }); e == nil || f.submits != 0 {
		t.Fatal("stale accepted")
	}
	if _, e := censusSemanticAnswer(context.Background(), f, "run", "exact", func() ([]byte, error) { return []byte(`{}`), nil }); e == nil || f.submits != 0 {
		t.Fatal("malformed accepted")
	}
	f.failure = errors.New("uncertain")
	if _, e := censusSemanticAnswer(context.Background(), f, "run", "exact", func() ([]byte, error) { return semantic, nil }); e == nil || f.submits != 1 {
		t.Fatal("retried uncertain submit")
	}
}
func TestSemanticDecisionAndCancellation(t *testing.T) {
	for _, phase := range []string{"GroupDecision", "Reviewer"} {
		f := semanticFixture()
		f.t.Phase = phase
		f.t.Role = "reviewer"
		raw := []byte(`{"predecessor":"exact-revision","actor":"main","reason":"Unresolved membership","affected":[],"groups":[]}`)
		if _, e := censusSemanticAnswer(context.Background(), f, "run", "exact", func() ([]byte, error) { return raw, nil }); e != nil || string(f.answer) != string(raw) || f.submits != 1 {
			t.Fatal(phase, e)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	f := semanticFixture()
	if b, e := censusSemanticPacket(ctx, f, "run", "exact"); e == nil || b != nil || f.calls != 0 {
		t.Fatal("read after cancellation")
	}
	f.t.Phase = "Reviewer"
	if _, e := censusSemanticAnswer(ctx, f, "run", "exact", func() ([]byte, error) { return []byte(`{}`), nil }); e == nil || f.submits != 0 {
		t.Fatal("submitted after cancellation")
	}
}

func TestSemanticOperations(t *testing.T) {
	f := semanticFixture()
	f.t.Contract.Operations = map[string][]string{"read": {"lsp-trace", "census", "durable", "read", "run", "exact", "input", "0", "32768", "--store", "/private/store"}, "submit": {"lsp-trace", "census", "durable", "submit", "run", "exact", "interpreter", "--store", "/private/store"}}
	v := censusAdvertiseSemanticIO(f.t)
	for _, op := range []string{"packet", "answer"} {
		a := v.Contract.Operations[op]
		if strings.Join(a, " ") != "lsp-trace census durable "+op+" run exact --store /private/store" {
			t.Fatal(a)
		}
	}
}
