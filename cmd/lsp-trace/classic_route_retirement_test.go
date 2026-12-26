package main

import (
	"strings"
	"testing"
)

func TestClassicManagedCLIProducerRetirement(t *testing.T) {
	for _, route := range [][2]string{{"slice", "v2"}, {"incoming", "v2"}, {"incoming", "v3"}} {
		var out, diag strings.Builder
		code := runAcquisitionVersion(route[0], route[1], nil, &out, &diag)
		if code != 1 || out.Len() != 0 || !strings.Contains(diag.String(), "classic acquisition producer retired") {
			t.Errorf("%v: missing early retirement: code=%d out=%q diag=%q", route, code, out.String(), diag.String())
		}
	}
	var out, diag strings.Builder
	code := runAcquisitionVersion("slice", "v3", nil, &out, &diag)
	if code != 1 || !strings.Contains(diag.String(), "--artifact-store") || strings.Contains(diag.String(), "retired") {
		t.Fatal("native slice preflight no longer viable", code, diag.String())
	}
}
