package main

import (
	"context"
	"lsp-trace/internal/operation"
	"strings"
	"testing"
)

func TestTraceRequiresHostStoreBeforePreparation(t *testing.T) {
	r := &fakeRuntime{}
	a := &fakeAcquirer{}
	_, failure := (&traceExecutor{runtime: r, acquisition: a}).Execute(context.Background(), operation.Request{Name: traceOperation, Input: []byte(`{"session_id":"s","generation":1,"uri":"file:///w/a.go","line":1,"character":2}`)})
	if failure == nil || failure.Code != operation.FailureInvalidInput || !strings.Contains(failure.Error(), "host-configured artifact store") || len(r.preparations) != 0 || len(r.methods) != 0 || len(a.requests) != 0 {
		t.Fatalf("store preflight: failure=%v preparations=%d methods=%v acquisitions=%d", failure, len(r.preparations), r.methods, len(a.requests))
	}
}
