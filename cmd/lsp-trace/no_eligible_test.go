package main

import (
	"bytes"
	"context"
	"lsp-trace/census"
	"lsp-trace/structure"
	"os"
	"path/filepath"
	"strconv"
	"testing"
)

func TestNoEligibleInventoryPreservesCensusStructure(t *testing.T) {
	deps, ref, workspace, path := projectionFixture(t, projectionOptions{noPlan: true})
	fixtureConfig(t, "artifact_store = "+strconv.Quote(deps.Artifacts.Path())+"\n")
	// Local Git is retained; source files may disappear without changing evidence.
	for _, name := range []string{"x.go", "y.go"} {
		if err := os.Remove(filepath.Join(workspace, name)); err != nil {
			t.Fatal(err)
		}
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	derived, err := structure.DeriveCapture(context.Background(), ref, deps, structure.CaptureRequest{})
	if err != nil || len(derived.Roots) != 0 || derived.Numerical != nil || derived.Disposition != "INSUFFICIENT" {
		t.Fatal("capture insufficiency lost", derived.Disposition, err)
	}
	var out, stderr bytes.Buffer
	destination := filepath.Join(t.TempDir(), "inventory")
	if code := runContext(context.Background(), []string{"inventory", "start", filepath.Dir(path), destination}, &out, &stderr); code != 1 {
		t.Fatalf("no-eligible inventory should be explicitly not ready: %d %s %s", code, out.String(), stderr.String())
	}
	if !bytes.Contains(out.Bytes(), []byte("INSUFFICIENT")) {
		t.Fatal("no-eligible qualification lost", out.String(), stderr.String())
	}
	after, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("failed inventory changed capture", err)
	}
	if _, err = census.InspectCaptureReference(context.Background(), ref, deps); err != nil {
		t.Fatal("capture no longer valid", err)
	}
}
