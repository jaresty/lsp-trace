package main

import (
	"bytes"
	"strings"
	"testing"
)

// Shipped custom dispatchers, not flag registration strings or /tmp reports.
// The historical test name is retained; assertions govern canonical source census.
func TestCensusPreparationShippedHelp(t *testing.T) {
	var out, stderr bytes.Buffer
	if code := runCensusWithDependencies([]string{"--help"}, &out, &stderr, censusRunnerDependencies{}); code != 0 {
		t.Fatal(code, stderr.String())
	}
	for _, want := range []string{"census SCOPE DIRECTORY", "default_profile", "inventory read DIRECTORY", "returned Run", "exact task IDs/revisions/evidence/kind", "common source-reference owner", "No preparation.json", "No timeout/request-timeout", "not native wire-frame evidence"} {
		if !strings.Contains(out.String(), want) {
			t.Fatalf("census help missing %q", want)
		}
	}
	out.Reset()
	stderr.Reset()
	if code := runInventory(t.Context(), []string{"--help"}, strings.NewReader(""), &out, &stderr); code != 0 {
		t.Fatal(code, stderr.String())
	}
	for _, want := range []string{"inventory.json only", "Metadata reopen admits the parent/reference shape, not semantic replay", "source content is checked when selected", "actual task ID/revision/evidence", "host flags before the subcommand", "no separate --artifact-store is accepted", "No preparation-start/import", "Actor strings do not establish independent review"} {
		if !strings.Contains(out.String(), want) {
			t.Fatalf("inventory help missing %q", want)
		}
	}
	if strings.Contains(out.String(), "source-start") || strings.Contains(out.String(), "retained-start") || strings.Contains(out.String(), "[--artifact-store") || strings.Contains(out.String(), "Metadata reopens defer semantic/content validation.") {
		t.Fatal("obsolete origin-wide help survived")
	}
}
