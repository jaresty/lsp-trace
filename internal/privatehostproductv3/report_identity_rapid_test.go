//go:build darwin || linux

package privatehostproductv3

import (
	"fmt"
	"testing"

	"pgregory.net/rapid"
)

// Model an ordinary report before its first completed target. No production
// constructor, digest parser, store, or rejection sampling supplies the oracle.
func drawReportIdentity(t *rapid.T) (Config, Report) {
	app := rapid.StringMatching(`[a-z]{1,12}`).Draw(t, "application")
	requested := rapid.IntRange(1, 64).Draw(t, "requested")
	c := Config{Application: app, Requested: requested, MaxCalls: 8, MaxTotalBytes: 1024}
	checkpoint := "sha256:" + rapid.StringMatching(`[0-9a-f]{64}`).Draw(t, "checkpoint")
	tip := "sha256:" + rapid.StringMatching(`[0-9a-f]{64}`).Draw(t, "tip")
	r := Report{
		Schema: "private-host-product-report.v3.1", Profile: "PRIVATE_EXISTING_HOST_PAGED_INVENTORY_V3_1",
		Application: app, Requested: requested, Pending: requested, Status: "PROVISIONAL",
		FeatureIdentity: "UNRESOLVED", SourceCompleteness: "UNKNOWN", AbsenceInference: "PROHIBITED",
		CheckpointSHA256: checkpoint, LedgerTip: tip,
		LedgerGeneration: rapid.Uint64Range(1, ^uint64(0)).Draw(t, "generation"),
		Resume:           fmt.Sprintf("%s:0:%s", app, checkpoint),
		Spend: Spend{Excluded: []string{
			"original source enumeration/acquisition/session",
			"caller bootstrap verification budget (separate)",
			"model inference billing/tokens/host orchestration",
			"application-store/report IO not fully reserved",
		}},
	}
	return c, r
}

func TestRapidOrdinaryReportIdentity(t *testing.T) {
	for _, rule := range []string{"ledger_generation", "ledger_hex", "ledger_length", "ledger_prefix", "profile"} {
		t.Run(rule, func(t *testing.T) {
			rapid.Check(t, func(t *rapid.T) {
				c, r := drawReportIdentity(t)
				if !validReportValues(r, c) {
					t.Fatal("constructed valid identity rejected")
				}
				switch rule {
				case "ledger_generation":
					r.LedgerGeneration = 0
				case "ledger_hex":
					i := rapid.IntRange(7, 70).Draw(t, "nonhex byte")
					r.LedgerTip = r.LedgerTip[:i] + "g" + r.LedgerTip[i+1:]
				case "ledger_length":
					r.LedgerTip = r.LedgerTip[:70]
				case "ledger_prefix":
					r.LedgerTip = "x" + r.LedgerTip[1:]
				case "profile":
					r.Profile = "foreign-" + c.Application
				}
				if validReportValues(r, c) {
					t.Fatalf("accepted single violation: %s", rule)
				}
			})
		})
	}
}
