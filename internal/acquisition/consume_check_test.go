package acquisition

import "testing"

func TestOfflineDeliveryChecks(t *testing.T) {
	for _, x := range []struct {
		name   string
		status ResolutionStatus
		why    string
		want   string
	}{
		{"missing", Missing, "", "target_selection"}, {"target_budget_unspecified", ResolutionBlocked, "", "target_not_admitted"}, {"target_evidence", ResolutionBlocked, "EVIDENCE_BYTES", "target_evidence_bytes"}} {
		t.Run(x.name, func(t *testing.T) {
			r := Result{Request: Request{folderGroupWidth: 1, RequiredTargets: []Target{{}}}, Targets: []TargetResult{{Resolution: Resolution{Status: x.status, Reason: x.why}}}}
			check, e := r.FolderDeliveryCheckPrivate()
			if e == nil || check != x.want || r.CheckFolderDeliveryPrivate().Error() != e.Error() {
				t.Fatal(check)
			}
		})
	}
	for _, x := range []struct{ reason, want string }{{"EVIDENCE_BYTES", "exchange_evidence_bytes"}, {"other", "exchange_outcome"}} {
		r := Result{Request: Request{folderGroupWidth: 1, RequiredTargets: []Target{{}}}, Requests: []RequestRecord{{Outcome: "CAPTURE_INCOMPLETE", Reason: x.reason}}}
		if check, e := r.FolderDeliveryCheckPrivate(); e == nil || check != x.want {
			t.Fatal(check)
		}
	}
}
