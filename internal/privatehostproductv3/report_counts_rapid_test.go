//go:build darwin || linux

package privatehostproductv3

import (
	"crypto/sha256"
	"fmt"
	"math"
	"testing"

	"pgregory.net/rapid"
)

// Construct the partition from its parts. Only pending can be large: the
// caller bounds completed <= 4 and pending <= MaxInt-completed-gaps.
func ordinaryCountReport(c Config, r Report, completed, gaps, pending int) (Config, Report) {
	c.Requested = completed + gaps + pending
	r.Requested, r.Completed, r.Gaps, r.Pending = c.Requested, completed, gaps, pending
	r.Resume = fmt.Sprintf("%s:%d:%s", c.Application, completed, r.CheckpointSHA256)
	r.Spend.Calls = 2 * completed
	for i := 0; i < completed; i++ {
		input := fmt.Sprintf("input/%d", i)
		digest := sha256.Sum256([]byte(input))
		v := Candidate{ID: fmt.Sprintf("candidate-%x", digest[:8]), InputID: input, Target: input, Status: "PROVISIONAL", Revision: 1, InventoryStateDelta: "ADD_PROVISIONAL_CANDIDATE", WorkingLabel: "label", Explanation: "explanation", RejectionCondition: "reject", Quote: "x", QuoteEnd: 1, Alternatives: []string{"alternative"}, Gaps: []string{"gap"}}
		for _, family := range []string{"V3_RETAINED_PREPARED_OBSERVATION", "V3_RETAINED_ASSESSMENT", "V3_DERIVED_CANONICAL", "SOURCE_SPECIFIC_NODE_ID", "OWN_AST_BODY", "ORIGINAL_RAW_BATCH_SEEDS", "ORIGINAL_RAW_CAPTURE_ORIGIN", "ORIGINAL_RAW_SOURCE_ARTIFACT", "ORIGINAL_RAW_MANIFEST_INPUT"} {
			v.EvidenceRefs = append(v.EvidenceRefs, r.CheckpointSHA256)
			v.Evidence = append(v.Evidence, EvidenceReference{Family: family, Ref: r.CheckpointSHA256, InputID: input})
		}
		r.Candidates = append(r.Candidates, v)
		r.Unassigned = append(r.Unassigned, v.ID)
	}
	if gaps == 1 {
		r.Status = "FAILED"
		r.Failure = &Failure{Phase: "HOST_SEMANTIC_EXCHANGE", Class: "FAILED", Resource: "target", ExactOriginalError: "UNKNOWN"}
		r.FirstFailure = r.Failure
		r.TargetGaps = []TargetGap{{Target: "failed-target", Phase: r.Failure.Phase, Class: r.Failure.Class}}
	}
	return c, r
}

func TestRapidOrdinaryReportCounts(t *testing.T) {
	for _, rule := range []string{"candidate_count", "unassigned_count", "pending"} {
		t.Run(rule, func(t *testing.T) {
			rapid.Check(t, func(t *rapid.T) {
				c, base := drawReportIdentity(t)
				n := rapid.IntRange(1, 4).Draw(t, "completed")
				g := rapid.IntRange(0, 1).Draw(t, "gaps")
				p := rapid.IntRange(0, 64).Draw(t, "pending")
				// Exact exhaustion, one remaining, and signed-int ceiling do not
				// depend on the random seed. No allocation scales with Requested.
				for _, parts := range [][3]int{{n, g, p}, {1, 0, 0}, {1, 1, 1}, {1, 1, math.MaxInt - 2}, {0, 0, math.MaxInt}} {
					cc, r := ordinaryCountReport(c, base, parts[0], parts[1], parts[2])
					if !validReportValues(r, cc) {
						t.Fatalf("valid partition rejected: %v", parts)
					}
					switch rule {
					case "candidate_count":
						if r.Completed == 0 {
							continue
						}
						r.Candidates = r.Candidates[:r.Completed-1]
					case "unassigned_count":
						r.Unassigned = append(r.Unassigned, "trailing-id")
					case "pending":
						if r.Pending == math.MaxInt {
							r.Pending--
						} else {
							r.Pending++
						}
					}
					if validReportValues(r, cc) {
						t.Fatalf("accepted %s violation: partition %v", rule, parts)
					}
				}
			})
		})
	}
}
