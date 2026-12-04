//go:build (darwin || linux) && lsp_trace_retained_native

package main

import (
	"os"
	"strings"
	"testing"

	is "lsp-trace/internal/inventorysuccessor"
	"lsp-trace/sessionruntime"
)

func TestRetainedQualificationClosedProjection(t *testing.T) {
	if hostedRetainedClass("private-canary", "D", "R") != "other" || hostedRetainedClass("D", "D", "R") != "D" {
		t.Fatal("family class not closed")
	}
	for _, tc := range []struct {
		data []byte
		want string
	}{
		{[]byte{is.RetainedBatchQueries, byte(sessionruntime.PrivateDiscoveryConsume)}, "execute-query-callback-entered/consume"},
		{[]byte{is.RetainedSymbolNoSelection, 0}, "unobserved"},
		{nil, "unobserved"}, {[]byte{255, 0}, "unobserved"}, {[]byte{is.RetainedBatchExecute, 255}, "unobserved"},
		{[]byte{is.RetainedBatchComplete, 1}, "unobserved"}, {[]byte{is.RetainedBatchResult, 0, 0}, "unobserved"},
		{[]byte{is.RetainedBatchInput, 0}, "input-refused"}, {[]byte{is.RetainedBatchComplete, 0}, "discovery-completion-refused"},
		{[]byte{is.RetainedBatchMaterialize, 0}, "retained-materialization-refused"}, {[]byte{is.RetainedBatchAfterQueries, 0}, "execute-after-queries-returned/refusal-unavailable"},
	} {
		f, err := os.CreateTemp(t.TempDir(), "stage")
		if err != nil {
			t.Fatal(err)
		}
		if _, err = f.WriteAt(tc.data, is.RetainedQualificationBindingBytes); err != nil {
			t.Fatal(err)
		}
		got := hostedRetainedStage(f)
		f.Close()
		if got != tc.want {
			t.Fatalf("stage %v: %q", tc.data, got)
		}
	}
	for _, tc := range []struct{ input, want string }{
		{`{"Schema":"lsp-trace.census-owner-refusal.v1","Status":"PAUSED_BUDGET_SHORTFALL","Reason":"canary"}`, "PAUSED_BUDGET_SHORTFALL"},
		{`{"Schema":"lsp-trace.census-owner-refusal.v1","Status":"canary"}`, "unobserved"},
		{`{"Schema":"lsp-trace.census-owner-refusal.v1","Status":"REFUSED_OR_UNCERTAIN"}` + strings.Repeat(" ", 4096), "unobserved"},
		{"canary", "unobserved"},
	} {
		var s hostedRefusalStatus
		n, e := s.Write([]byte(tc.input))
		if n != len(tc.input) || e != nil || s.label() != tc.want {
			t.Fatal("unsafe or incomplete refusal projection")
		}
	}
}
