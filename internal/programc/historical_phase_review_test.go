//go:build lsp_trace_historical_review

package programc

import (
	"flag"
	"lsp-trace/internal/phasereviewtest"
	"path/filepath"
	"testing"
)

var stage7ReviewBaseline = flag.String("stage7-review-baseline", "", "intentional exact full commit for historical phase write-set review; no default")

func TestHistoricalStage7CPhaseScope(t *testing.T) {
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	if err := phasereviewtest.ReviewWorktree(root, *stage7ReviewBaseline, historicalStage7CWriteSet()); err != nil {
		t.Fatalf("HISTORICAL_STAGE7C_SCOPE_UNAVAILABLE_OR_REJECTED: %v", err)
	}
	t.Logf("HISTORICAL_STAGE7C_SCOPE_ONLY baseline=%s; no behavioral qualification", *stage7ReviewBaseline)
}
