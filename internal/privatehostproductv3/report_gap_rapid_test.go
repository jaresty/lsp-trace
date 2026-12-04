//go:build darwin || linux

package privatehostproductv3

import (
	"testing"

	"pgregory.net/rapid"
)

func TestRapidOrdinaryReportGapStatus(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		c, base := drawReportIdentity(t)
		n := rapid.IntRange(0, 4).Draw(t, "completed")
		p := rapid.IntRange(1, 64).Draw(t, "pending")
		for _, parts := range [][2]int{{0, 1}, {1, 19}, {n, p}} {
			for _, status := range []string{"FAILED", "PAUSED_BUDGET", "CANCELLED"} {
				cc, r := ordinaryCountReport(c, base, parts[0], 0, parts[1])
				r.Status = status
				r.Failure = &Failure{Phase: "HOST_SEMANTIC_EXCHANGE", Class: status, Resource: "target", ExactOriginalError: "UNKNOWN"}
				r.FirstFailure = r.Failure
				if !validReportValues(r, cc) {
					t.Fatalf("rejected no-gap control: status=%s parts=%v", status, parts)
				}
				// Move one pending target into the gap partition. Its phase and
				// class agree with the failure, isolating the status decision.
				r.Pending--
				r.Gaps++
				r.TargetGaps = []TargetGap{{Target: "target", Phase: r.Failure.Phase, Class: status}}
				if got := validReportValues(r, cc); got != (status == "FAILED") {
					t.Fatalf("one gap: status=%s accepted=%t parts=%v", status, got, parts)
				}
				if status == "FAILED" {
					r.TargetGaps[0].Class = "PAUSED_BUDGET"
					if validReportValues(r, cc) {
						t.Fatalf("accepted mismatched gap class: parts=%v", parts)
					}
				}
			}
		}
	})
}
