//go:build lsp_trace_historical_review

package programcrepresentative

import (
	"flag"
	"lsp-trace/internal/phasereviewtest"
	"path/filepath"
	"testing"
)

var stage7ReviewBaseline = flag.String("stage7-review-baseline", "", "intentional exact full commit for historical phase write-set review; no default")

func TestHistoricalStage7APhaseScope(t *testing.T) {
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	if err := phasereviewtest.ReviewWorktree(root, *stage7ReviewBaseline, historicalStage7AWriteSet()); err != nil {
		t.Fatalf("HISTORICAL_STAGE7A_SCOPE_UNAVAILABLE_OR_REJECTED: %v", err)
	}
	t.Logf("HISTORICAL_STAGE7A_SCOPE_ONLY baseline=%s; no behavioral qualification", *stage7ReviewBaseline)
}

func TestHistoricalStage7BPhaseScope(t *testing.T) {
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	if err := phasereviewtest.ReviewWorktree(root, *stage7ReviewBaseline, historicalStage7BWriteSet()); err != nil {
		t.Fatalf("HISTORICAL_STAGE7B_SCOPE_UNAVAILABLE_OR_REJECTED: %v", err)
	}
	t.Logf("HISTORICAL_STAGE7B_SCOPE_ONLY baseline=%s; no behavioral qualification", *stage7ReviewBaseline)
}
