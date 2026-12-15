//go:build darwin && !lsp_trace_retained_go_fixture

package main

import (
	ai "lsp-trace/internal/applicationinventory"
	"slices"
	"testing"
)

func TestCensusEnvironmentAllowlist(t *testing.T) {
	t.Setenv("CENSUS_TEST_TOOL_PATH", "/test/bin")
	t.Setenv("CENSUS_UNDECLARED", "private")
	r := &ai.OrdinaryProviderRoute{Name: "test", Environment: []string{"PATH=${CENSUS_TEST_TOOL_PATH}"}}
	b := ai.InventoryNativeBatchV1{Provider: r}
	env, e := configuredCensusEnvironment(b, nil)
	if e != nil || !slices.Equal(env, []string{"PATH=/test/bin"}) {
		t.Fatal("did not isolate declared environment", e)
	}
	r.Environment = nil
	env, e = configuredCensusEnvironment(b, nil)
	if e != nil || env == nil || len(env) != 0 {
		t.Fatal("empty declarations must give non-nil empty environment")
	}
	r.Environment = []string{"PATH=${CENSUS_TEST_TOOL_PATH}", "PATH"}
	if _, e = configuredCensusEnvironment(b, nil); e == nil {
		t.Fatal("duplicate accepted")
	}
}
