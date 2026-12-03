package main

import (
	"bytes"
	"reflect"
	"testing"
)

// Exercise the default public argv and follow only the operation it advertises.
func TestPublicCallerDefaultBudgetStatusOnly(t *testing.T) {
	t.Setenv("HOME", censusF11ProtectedHome(t))
	t.Setenv(censusCallerFDEnv, "")
	t.Setenv(censusDurableCallerEnv, "")
	t.Setenv(censusDurableStoreEnv, "")
	source, parent := censusF11Source(t, 17)
	var out, diag bytes.Buffer
	if code := runCensusWithDependencies([]string{source, "--publication-root", parent}, &out, &diag, productionCensusRunnerDependencies()); code != 0 {
		t.Fatal(code, diag.String())
	}
	var start censusOwnerView
	censusF11Decode(t, out.Bytes(), &start)
	b := start.NextOperationBudget
	if start.Capability != "PAUSED_BUDGET_SHORTFALL" || start.Limit != 64<<20 || start.Used > start.Limit || b == nil || b.Operation != "acquire-retain" || b.Currency != "H_LOGICAL_BYTES" || b.Remaining != start.Limit-start.Used || b.Required <= b.Remaining || b.Shortfall != b.Required-b.Remaining {
		t.Fatal("default acquire shortfall", start)
	}
	status := start.Operations["status"]
	if start.Admissions != 0 || start.Acquisition != nil || start.Enumeration == nil || start.Enumeration.Counts.Selected != 17 || start.Enumeration.Counts.NotSource != 1 || len(start.Operations) != 1 || !reflect.DeepEqual(status, censusOwnerArgv(start.Store, "status", start.RunID)) {
		t.Fatal("expected metadata and only status", start)
	}
	out.Reset()
	diag.Reset()
	if code := runCensusOwnerOperationWithFactory(status[3:], nil, &out, &diag, nil); code != 0 {
		t.Fatal(code, diag.String())
	}
	var reopened censusOwnerView
	censusF11Decode(t, out.Bytes(), &reopened)
	if !reflect.DeepEqual(reopened, start) {
		t.Fatal("status changed default pause", reopened)
	}
}
