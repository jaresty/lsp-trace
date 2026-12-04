package main

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Pin the old file before the producer runs. In-place truncation changes what
// this reader sees; publishing a completed replacement leaves it untouched.
func TestSchedulingMarkerReplacesFile(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "scheduled")
	if err := os.WriteFile(marker, []byte("prior"), 0600); err != nil {
		t.Fatal(err)
	}
	prior, err := os.Open(marker)
	if err != nil {
		t.Fatal(err)
	}
	defer prior.Close()
	t.Setenv("LSP_TRACE_FAKE_LSP_SCHEDULED", marker)
	if code := run(strings.NewReader(""), io.Discard, io.Discard); code != 0 {
		t.Fatalf("exit %d", code)
	}
	old, err := io.ReadAll(prior)
	if err != nil || string(old) != "prior" {
		t.Fatalf("pinned reader: %q, %v", old, err)
	}
	published, err := os.ReadFile(marker)
	if err != nil || string(published) != "scheduled\n" {
		t.Fatalf("published: %q, %v", published, err)
	}
}
