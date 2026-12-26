package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestInspectRelationshipQuestion(t *testing.T) {
	f := offlineRelationshipFixture(t)
	before, err := os.ReadFile(f.path)
	if err != nil {
		t.Fatal(err)
	}
	var out, diagnostic bytes.Buffer
	code := runInspect([]string{filepath.Dir(f.path), "callers", "B"}, &out, &diagnostic)
	if code != 0 {
		t.Fatalf("P1 question dispatch: code=%d stderr=%s", code, &diagnostic)
	}
	for _, want := range []string{"Callers of B", "Retained graph relations", "Provider-reported observations", "UNKNOWN", "current checkout correspondence not checked", "A", "sites:"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("P2 missing %q: %s", want, &out)
		}
	}
	if strings.Contains(out.String(), "ReferenceGlobalDependencies") {
		t.Error("P4 default leaked global metadata")
	}
	after, err := os.ReadFile(f.path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, after) {
		t.Error("P6 snapshot changed")
	}
}
