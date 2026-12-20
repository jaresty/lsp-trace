//go:build darwin || linux

package applicationinventory

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReviewerRecoveryV3IntentVersionGuard(t *testing.T) {
	s, q, _ := reviewerRecoveryFixture(t)
	ctx := context.Background()
	if _, e := s.RecoverReviewerPublication(ctx, q); e != nil {
		t.Fatal(e)
	}
	i, e := s.recoveryIntent(ctx, q.Binding.RunID)
	if e != nil {
		t.Fatal(e)
	}
	i.Version = "lsp-trace.reviewer-publication-recovery.v2"
	raw, _ := json.Marshal(i)
	if e = os.WriteFile(filepath.Join(s.Directory, recoveryName(q.Binding.RunID, "intent")), raw, 0600); e != nil {
		t.Fatal(e)
	}
	if _, e = s.recoveryIntent(ctx, q.Binding.RunID); e == nil {
		t.Fatal("P3 version-only incompatible intent was reinterpreted")
	}
	t.Log("P3 canonical otherwise-valid incompatible intent refused by version guard")
}
func TestReviewerRecoveryV3NoHistoricalScan(t *testing.T) {
	s, q, _ := reviewerRecoveryFixture(t)
	ctx := context.Background()
	task, e := s.RecoverReviewerPublication(ctx, q)
	if e != nil {
		t.Fatal(e)
	}
	var first int
	for n := 2; n <= 35; n++ {
		reads := 0
		c := context.WithValue(ctx, recoveryObservationKey{}, func(stage string) {
			if strings.HasPrefix(stage, "control:") {
				reads++
			}
		})
		if _, e = s.Result(c, task.RunID, task.TaskID); e != nil {
			t.Fatal(e)
		}
		if n == 2 {
			first = reads
		} else if reads != first {
			t.Fatal("P2 metadata reads grow with attempts", n, first, reads)
		}
	}
	t.Log("P2 fixed metadata read count beyond former operation quota", first)
}
func TestReviewerRecoveryV3MissingTipNotZero(t *testing.T) {
	s, q, _ := reviewerRecoveryFixture(t)
	ctx := context.Background()
	task, e := s.RecoverReviewerPublication(ctx, q)
	if e != nil {
		t.Fatal(e)
	}
	if e = os.Remove(filepath.Join(s.Directory, recoveryName(q.Binding.RunID, "ledger-tip"))); e != nil {
		t.Fatal(e)
	}
	if _, e = s.RecoverReviewerPublication(ctx, q); !errors.Is(e, ErrReviewerRecoveryAccounting) {
		t.Fatal("P2 missing accounting reset or misclassified", e)
	}
	if _, e = s.Result(ctx, task.RunID, task.TaskID); e == nil {
		t.Fatal("P2 result claimed known accounting after tip loss")
	}
	t.Log("P2 missing tip refuses instead of resetting observations")
}
func TestReviewerRecoveryV3HighLogicalValidation(t *testing.T) {
	s, q, h := reviewerRecoveryFixture(t)
	ctx := context.Background()
	_, raw, e := s.recoveryHead(ctx, q.Binding.RunID)
	if e != nil {
		t.Fatal(e)
	}
	b, e := recoveryBudget(ctx)
	if e != nil {
		t.Fatal(e)
	}
	if e = b.Reserve(ctx, 2<<30); e != nil {
		t.Fatal("P1 logical work cap", e)
	}
	if _, _, _, e = s.validateReviewerRecovery(ctx, q, h, raw, b); e != nil {
		t.Fatal("P1 complete validator after high logical work", e)
	}
	used, _ := b.Usage()
	if used <= 2<<30 {
		t.Fatal("P1 validation work not observed")
	}
	t.Log("P1 full fixture validation continues beyond 64 MiB logical work without heavyweight allocation")
}
