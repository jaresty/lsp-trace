//go:build darwin || linux

package applicationinventory

import (
	"context"
	"encoding/json"
	"os"
	"testing"
)

func TestReviewerRecoveryV3Sequence19To21(t *testing.T) {
	s, q, original := reviewerRecoveryFixture(t, 8)
	if q.Binding.ProposalSequence != 19 || original.Sequence != 20 {
		t.Fatal("P4 fixture did not establish original 19 -> 20", q.Binding.ProposalSequence, original.Sequence)
	}
	task, e := s.RecoverReviewerPublication(context.Background(), q)
	if e != nil {
		t.Fatal(e)
	}
	if task.Sequence != 21 || task.PreviousTaskID != original.TaskID {
		t.Fatal("P4 changed original successor lineage")
	}
	r, e := s.Result(context.Background(), task.RunID, task.TaskID)
	if e != nil {
		t.Fatal(e)
	}
	raw, e := os.ReadFile(r.InventoryPath)
	if e != nil {
		t.Fatal(e)
	}
	var inv discoveryInventory
	if e = json.Unmarshal(raw, &inv); e != nil || len(inv.DecisionSteps) != 2 || inv.DecisionSteps[0].Sequence != 19 || inv.DecisionSteps[0].TaskID != q.Binding.ProposalTaskID || inv.DecisionSteps[1].Sequence != 20 || inv.DecisionSteps[1].TaskID != original.TaskID {
		t.Fatal("P4 portable decision lineage changed", e)
	}
	t.Log("P4 original 19 -> 20 -> 21 lineage and exact portable decision identities preserved")
}
