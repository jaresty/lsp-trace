package refactoring

import "lsp-trace/internal/workcoordination"

// selectTriage is shared by acquisition and historical-prefix validation.
// No current-state cache or independent eligibility authority is persisted.
func selectTriage(s triageSnapshot, worker string, target *TriageTask) (TriageTask, string, error) {
	states, e := replayTriage(s)
	if e != nil {
		return TriageTask{}, "", e
	}
	j := TriageJob{state: s}
	claims := j.claims()
	outcome := "complete"
	foundTarget := target == nil
	for _, st := range states {
		if target != nil {
			if *target != st.Task {
				continue
			}
			foundTarget = true
		} else if st.Pending == nil && !st.NeedsAuthor && !workcoordination.Claimed(claims, st.Task) {
			continue
		}
		if st.Pending != nil && st.Pending.Author == worker {
			if outcome != "waiting" {
				outcome = "blocked"
			}
			continue
		}
		if workcoordination.Claimed(claims, st.Task) {
			outcome = "waiting"
			continue
		}
		return st.Task, "assignment", nil
	}
	if !foundTarget {
		return TriageTask{}, "", ErrTriage
	}
	return TriageTask{}, outcome, nil
}
