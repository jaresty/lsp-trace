package structure

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"lsp-trace/census"
	"lsp-trace/internal/capturegit"
)

func TestCaptureInventoryReadBridge(t *testing.T) {
	deps, ref, _, _ := projectionFixture(t, projectionOptions{})
	ctx := context.Background()
	expected, err := DeriveCapture(ctx, ref, deps, CaptureRequest{})
	if err != nil {
		t.Fatal(err)
	}
	scope := capturegit.NewReadScope(ctx)
	defer scope.Close()
	got, err := DeriveCaptureForInventoryRead(ctx, ref, deps, CaptureRequest{}, scope)
	if err != nil || !reflect.DeepEqual(expected, got) {
		t.Fatal("P2 shared derivation differs", err)
	}
	inspection, err := census.InspectCaptureReference(ctx, ref, deps)
	if err != nil {
		t.Fatal(err)
	}
	repository, source := inspection.Invocation.GitBefore.Repository, inspection.Invocation.Sources[0].Git
	object := filepath.Join(repository.CommonDir, "objects", source.Blob[:2], source.Blob[2:])
	raw, err := os.ReadFile(object)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Remove(object); err != nil {
		t.Fatal(err)
	}
	defer os.WriteFile(object, raw, 0600)
	if err = RevalidateCaptureForInventoryRead(ctx, expected, deps, scope); err != nil {
		t.Fatal("P1 verified lifetime", err)
	}
	if err = RevalidateCapture(context.WithValue(ctx, struct{}{}, scope), expected, deps); err == nil {
		t.Fatal("P2 ordinary structure reused scope")
	}
	scope.Close()
	if _, err = DeriveCaptureForInventoryRead(ctx, ref, deps, CaptureRequest{}, scope); err == nil {
		t.Fatal("P4 closed bridge")
	}
}
