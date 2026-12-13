package main

import (
	"errors"
	"lsp-trace/internal/censusacquisition"
	"lsp-trace/sessionruntime"
	"testing"
)

func TestIncompleteFolderPrepareMultiple(t *testing.T) {
	for _, tc := range []struct {
		outcome, reason string
		want            bool
	}{
		{"QUERIED_NOT_CONFIRMED", "MULTIPLE", true},
		{"QUERIED_NOT_CONFIRMED", "RESULT_MISMATCH", false},
		{"CONFIRMED", "MULTIPLE", false},
	} {
		t.Run(tc.outcome+"_"+tc.reason, func(t *testing.T) {
			d := censusacquisition.Discovery{EnumerationSymbols: []censusacquisition.EnumerationSymbol{{PrepareOutcome: tc.outcome, PrepareReason: tc.reason}}}
			if got := errors.Is(incompleteFolderDiscoveryError(d), sessionruntime.ErrFolderPrepareMultiple); got != tc.want {
				t.Fatalf("multiple=%t want %t", got, tc.want)
			}
		})
	}
}
