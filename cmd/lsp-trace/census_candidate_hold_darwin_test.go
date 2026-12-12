//go:build darwin && lsp_trace_controlled_describe_fixture

package main

import (
	"os"
	"testing"
)

const candidateHoldFixture = "CENSUS_TEST_SINGLE_CANDIDATE_HOLD"

func hundredConfirmedFixture() bool { return os.Getenv("CENSUS_TEST_CONFIRMED_100") == "1" }

func TestHundredConfirmedPartitionOversizeReply(t *testing.T) {
	t.Setenv("CENSUS_TEST_OVERSIZE_OUTGOING", "1")
	t.Setenv("CENSUS_TEST_CONFIRMED_100", "1")
	runPartitionGroupFixture(t)
}

func TestHundredConfirmedPartitionReceipt(t *testing.T) {
	t.Setenv("CENSUS_TEST_CONFIRMED_100", "1")
	runPartitionGroupFixture(t)
}

func candidateFixtureCount() int {
	if hundredConfirmedFixture() {
		return 100
	}
	if os.Getenv("CENSUS_TEST_DENSE_COUNT") == "1" {
		return 129
	}
	return 35
}

func TestDensePartitionGroupReceipt(t *testing.T) {
	t.Setenv("CENSUS_TEST_DENSE_COUNT", "1")
	runPartitionGroupFixture(t)
}

func TestDensePartitionIncompleteSave(t *testing.T) {
	t.Setenv("CENSUS_TEST_DENSE_COUNT", "1")
	t.Setenv("PARTITION_GROUP_INCOMPLETE_SAVE", "1")
	runPartitionGroupFixture(t)
}

func TestPartitionGroupAdmission(t *testing.T) {
	t.Setenv("CENSUS_TEST_DENSE_COUNT", "1")
	t.Setenv("CENSUS_TEST_EXPLICIT_TIMEOUT", "1")
	runPartitionGroupFixture(t)
}

func TestPartitionGroupReceipt(t *testing.T) { runPartitionGroupFixture(t) }
func TestPartitionGroupStalledPrepare(t *testing.T) {
	t.Setenv("PARTITION_GROUP_STALL_PREPARE", "1")
	runPartitionGroupFixture(t)
}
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
