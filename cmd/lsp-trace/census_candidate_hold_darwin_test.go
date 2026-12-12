//go:build darwin && lsp_trace_controlled_describe_fixture

package main

import (
	"testing"
)

const candidateHoldFixture = "CENSUS_TEST_SINGLE_CANDIDATE_HOLD"

func candidateFixtureCount() int { return 35 }

func TestPartitionGroupAdmission(t *testing.T) {
	if !freshPartitionRecovery(censusCLIOptions{}, true) || freshPartitionRecovery(censusCLIOptions{}, false) {
		t.Fatal("expected live indexed start only")
	}
	for _, o := range []censusCLIOptions{{SemanticFlagsExplicit: true}, {TimeoutExplicit: true}, {AcquisitionBytesExplicit: true}, {AcquisitionQueriesExplicit: true}, {AcquisitionBatchesExplicit: true}, {CompletionPacketLimit: 1}, {CompletionByteLimit: 1}, {ConfigPath: "configured"}, {Profile: "configured"}, {Server: "configured"}, {ScopeJobBudgetPath: "configured"}} {
		if freshPartitionRecovery(o, true) {
			t.Fatalf("configured route opted in: %+v", o)
		}
	}
}

func TestPartitionGroupReceipt(t *testing.T) { runPartitionGroupFixture(t) }
func TestPartitionGroupShutdownTimeout(t *testing.T) {
	t.Setenv("PARTITION_GROUP_DROP_ACK", "1")
	runPartitionGroupFixture(t)
}
func TestPartitionGroupInterrupted(t *testing.T) {
	t.Setenv("PARTITION_GROUP_INTERRUPT", "1")
	runPartitionGroupFixture(t)
}
func runPartitionGroupFixture(t *testing.T) {
	t.Helper()
	t.Setenv(candidateHoldFixture, "1")
	t.Setenv("CENSUS_TEST_B17", "1")
	t.Setenv("CENSUS_PARTITION_GROUP_TEST", "1")
	runMixedRelationshipFixture(t, "process")
}
