//go:build darwin || linux

package applicationinventory

import (
	"context"
	"strings"
	"testing"
)

func TestTaskContractObservationalAccounting(t *testing.T) {
	s, head := chunkFixture(t, []byte("input"), false)
	for _, records := range []bool{false, true} {
		for _, phase := range []string{"Describe", "GroupDecision", "Reviewer", "Published"} {
			name := phase + "/legacy-semantic"
			if records {
				name = phase + "/records"
			}
			t.Run(name, func(t *testing.T) {
				h := head
				h.Phase = phase
				if records {
					h.Schema = discoveryInventoryHeadVersion
					h.RecordsVersion = RecordsVersionV1
				}
				task, err := s.taskFromHead(context.Background(), h, "")
				if err != nil {
					t.Fatal(err)
				}
				c := task.Contract
				if c.RunByteLimit != 0 || c.StepByteLimit != 0 || c.RunPacketLimit != 0 || c.StepPacketLimit != 0 {
					t.Fatal("observational contract advertises credits")
				}
				for _, absent := range []string{"existing slice", "Admission is staged", "unspent future bounds", "protected forward attempt", "cannot steal that tail", "can refuse", "ceiling (at most", "RunPacketLimit is 64"} {
					if strings.Contains(c.Rules, absent) {
						t.Errorf("stale pricing rule: %q", absent)
					}
				}
				for _, present := range []string{"observational, not admission limits", "Used", "Work", "Packets", "no credit-based refusals", "caller cancellation", "checked CAS", "current_task", "exact_task", "page limit 1..32768", "UNCERTAIN_SPENT", "never resubmit the predecessor", "Authority 0", "Accepted false", "completeness UNKNOWN", "Record completion is not publication or independent review"} {
					if !strings.Contains(c.Rules, present) {
						t.Errorf("missing observational or safety rule: %q", present)
					}
				}
				if len(c.Operations["current_task"]) != 5 || len(c.Operations["exact_task"]) != 6 {
					t.Fatal("recovery operations changed")
				}
				_, submit := c.Operations["submit"]
				if submit != (phase != "Published") {
					t.Fatal("terminal submission contract changed")
				}
				if records && len(c.Operations["work"]) != 5 {
					t.Fatal("record work operation absent")
				}
			})
		}
	}
}

func TestTaskContractNonsemanticAccounting(t *testing.T) {
	c := taskContract(DurableTask{Phase: "Describe"})
	if c.RunPacketLimit != 64 || !strings.Contains(c.Rules, "Admission is staged") || strings.Contains(c.Rules, "no credit-based refusals") {
		t.Fatal("nonsemantic contract silently migrated")
	}
	h := durableInventoryHead{Phase: "Describe", OrdinaryReader: &ordinaryReader{}}
	if h.observationalSemantic() {
		t.Fatal("ordinary reader misclassified")
	}
}
