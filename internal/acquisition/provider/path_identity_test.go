package provider

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAcquireDistinctFilesWithEqualBytes(t *testing.T) {
	p := &peer{}
	client, scope := fixture(t, p)
	raw, err := os.ReadFile(filepath.Join(scope.Workspace, "main.go"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(scope.Workspace, "other.go"), raw, 0600); err != nil {
		t.Fatal(err)
	}
	got, err := Acquire(context.Background(), client, scope)
	if err != nil || len(got.Sources) != 2 || len(got.Discovery.Targets) != 4 {
		t.Fatalf("distinct equal-content files merged: sources=%d targets=%d err=%v", len(got.Sources), len(got.Discovery.Targets), err)
	}
}

func TestAcquireRejectsFilesystemAlias(t *testing.T) {
	p := &peer{}
	client, scope := fixture(t, p)
	if err := os.Link(filepath.Join(scope.Workspace, "main.go"), filepath.Join(scope.Workspace, "alias.go")); err != nil {
		t.Skipf("hard links unavailable: %v", err)
	}
	got, err := Acquire(context.Background(), client, scope)
	if err == nil || !strings.Contains(err.Error(), "same filesystem file") {
		t.Fatalf("filesystem alias admitted: %v", err)
	}
	if len(got.Observations) != 0 || len(got.Sources) != 0 {
		t.Fatal("alias rejection occurred after acquisition")
	}
}
