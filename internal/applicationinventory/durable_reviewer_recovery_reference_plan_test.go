//go:build darwin || linux

package applicationinventory

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReviewerRecoveryLargeArtifactDelivery(t *testing.T) {
	s, q, h := reviewerRecoveryBodyFixture(t, strings.Repeat("authored source line\n", 53000))
	ctx := context.Background()
	if q.Corrected.Bytes < 2<<20 || q.Corrected.Bytes > 8<<20 {
		t.Fatal("P2 fixture catalog size", q.Corrected.Bytes)
	}
	task, e := s.RecoverReviewerPublication(ctx, q)
	if e != nil {
		t.Fatal("P2 admissible artifacts could not publish", e)
	}
	report, e := s.Result(ctx, task.RunID, task.TaskID)
	if e != nil || report.ReviewerRecovery == nil {
		t.Fatal("P2 readback", e)
	}
	_, plan, e := s.loadRecovery(q.Binding.RunID)
	if e != nil {
		t.Fatal(e)
	}
	total := 0
	for _, a := range plan.Artifacts[:3] {
		if len(a.Bytes) < 2<<20 {
			t.Fatal("P2 catalog too small", len(a.Bytes))
		}
		total += len(a.Bytes)
	}
	// The former base64 embedding, even without duplicate Report/Manifest, exceeds 8 MiB.
	embedded, _ := json.Marshal(plan.Artifacts)
	if len(embedded) <= 8<<20 {
		t.Fatal("P2 old aggregate representation not exercised", len(embedded))
	}
	raw, e := os.ReadFile(filepath.Join(s.Directory, recoveryName(h.RunID, "plan")))
	if e != nil || len(raw) > 128<<10 {
		t.Fatal("P2 plan embeds payloads", len(raw), e)
	}
	if task.PreviousTaskID != h.TaskID || task.Sequence != h.Sequence+1 {
		t.Fatal("P4 successor")
	}
	t.Logf("P2 published/read back catalogs=%d embedded=%d frozen-control=%d", total, len(embedded), len(raw))
}
