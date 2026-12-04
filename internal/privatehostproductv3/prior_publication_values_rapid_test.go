//go:build darwin || linux

package privatehostproductv3

import (
	"bytes"
	"fmt"
	"testing"

	"pgregory.net/rapid"
)

// The value validator can distinguish a stale resume token or a status with
// the wrong failure shape. It cannot authenticate labels, config digests or
// reservation observations. TestPopulatedPriorPublication covers those store history joins.
func TestRapidPriorPublicationValues(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		c, r := drawReportIdentity(t)
		c, r = ordinaryCountReport(c, r, 1, 0, rapid.IntRange(1, 19).Draw(t, "pending"))
		r.Status = "PAUSED_BUDGET"
		r.Failure = &Failure{Phase: "HOST_SEMANTIC_EXCHANGE", Class: r.Status, Resource: "target", ExactOriginalError: "UNKNOWN"}
		r.FirstFailure = r.Failure
		if !validReportValues(r, c) {
			t.Fatal("invalid positive control")
		}
		original := human(r)
		forged := r
		forged.Candidates = append([]Candidate(nil), r.Candidates...)
		label := fmt.Sprintf("fabricated owner %d", rapid.Uint32().Draw(t, "suffix"))
		forged.Candidates[0].WorkingLabel = label
		if !validReportValues(forged, c) || !bytes.Equal(human(forged), bytes.Replace(original, []byte(" | label: "), []byte(" | "+label+": "), 1)) {
			t.Fatal("label value/render control")
		}
		forged = r
		forged.Spend.PolicyReservation.Work = rapid.Uint64().Draw(t, "work")
		if !validReportValues(forged, c) || !bytes.Equal(original, human(forged)) {
			t.Fatal("reservation value/render control")
		}
		forged = r
		forged.ConfigSHA256 = "sha256:" + rapid.StringMatching(`[0-9a-f]{64}`).Draw(t, "config")
		if !validReportValues(forged, c) || !bytes.Equal(original, human(forged)) {
			t.Fatal("config value/render control")
		}
		// Change one hex digit so the digest is always well formed and different.
		forged = r
		last := byte('a')
		if r.CheckpointSHA256[70] == last {
			last = 'b'
		}
		forged.CheckpointSHA256 = r.CheckpointSHA256[:70] + string(last)
		if validReportValues(forged, c) || !bytes.Equal(human(forged), bytes.Replace(original, []byte("Checkpoint: `"+r.CheckpointSHA256+"`"), []byte("Checkpoint: `"+forged.CheckpointSHA256+"`"), 1)) {
			t.Fatal("checkpoint/render must track resume")
		}
		forged.Resume = fmt.Sprintf("%s:%d:%s", c.Application, forged.Completed, forged.CheckpointSHA256)
		if !validReportValues(forged, c) {
			t.Fatal("coherent checkpoint rejected by value validator")
		}
		forged = r
		forged.Status = "PROVISIONAL"
		if validReportValues(forged, c) || !bytes.Equal(human(forged), bytes.Replace(original, []byte("inventory — PAUSED_BUDGET"), []byte("inventory — PROVISIONAL"), 1)) {
			t.Fatal("provisional status cannot retain failure")
		}
		forged.Failure = nil
		forged.FirstFailure = nil
		if !validReportValues(forged, c) {
			t.Fatal("coherent provisional value rejected")
		}
	})
}
