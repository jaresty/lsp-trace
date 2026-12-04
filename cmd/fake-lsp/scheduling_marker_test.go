package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSchedulingMarkerInitialPublication(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "scheduled")
	if err := publishSchedulingMarker(marker); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(marker)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "scheduled\n" {
		t.Fatalf("published marker = %q, want %q", got, "scheduled\n")
	}
}
