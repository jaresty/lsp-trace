package census

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"lsp-trace/internal/acquisition/provider"
	"lsp-trace/internal/capturegit"
	"lsp-trace/internal/sourceposition"
)

func TestCaptureReadScopeAmbiguity(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Fatal("P2 ambiguous internal scopes silently fell back")
		}
	}()
	captureReadScope([]*capturegit.ReadScope{nil, nil})
}

func TestCaptureInventoryReadScope(t *testing.T) {
	d, manifest, _ := captureSymbolFixture(t, symbolBody, relationCaps, true, symbolResponses())
	ctx := context.Background()
	view, err := InspectCapture(ctx, manifest, d)
	if err != nil {
		t.Fatal(err)
	}
	ref := *view.Manifest.Evidence
	ordinary, err := ProjectCaptureReference(ctx, ref, d)
	if err != nil {
		t.Fatal(err)
	}
	scope := capturegit.NewReadScope(ctx)
	defer scope.Close()
	scoped, err := ProjectCaptureReferenceForInventoryRead(ctx, ref, d, scope)
	if err != nil || !reflect.DeepEqual(ordinary, scoped) {
		t.Fatal("P2 exact bridge algorithm", err)
	}
	repository := view.Invocation.GitBefore.Repository
	src := view.Invocation.Sources[0].Git
	object := filepath.Join(repository.CommonDir, "objects", src.Blob[:2], src.Blob[2:])
	raw, err := os.ReadFile(object)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Remove(object); err != nil {
		t.Fatal(err)
	}
	defer os.WriteFile(object, raw, 0600)
	again, err := ProjectCaptureReferenceForInventoryRead(ctx, ref, d, scope)
	if err != nil || !reflect.DeepEqual(scoped, again) {
		t.Fatal("P1 same operation lost verified bytes", err)
	}
	inherited := context.WithValue(ctx, struct{}{}, scope)
	fresh, err := ProjectCaptureReference(inherited, ref, d)
	if err == nil && reflect.DeepEqual(fresh, ordinary) {
		t.Fatal("P2 ordinary projection reused inherited capability")
	}
	// Artifact identity is still re-opened, even with all source bytes cached.
	bad := ref
	bad.Bytes++
	if _, err = ProjectCaptureReferenceForInventoryRead(ctx, bad, d, scope); err == nil {
		t.Fatal("P3 artifact freshness")
	}
}
func TestCaptureReadScopeMembershipAndRanges(t *testing.T) {
	d, manifest, _ := sourceFixture(t, []byte("A😀B\r\nsecond\n"), false)
	ctx := context.Background()
	view, err := InspectCapture(ctx, manifest, d)
	if err != nil {
		t.Fatal(err)
	}
	scope := capturegit.NewReadScope(ctx)
	defer scope.Close()
	request := CaptureSourceRequest{Path: "x.go", Encoding: "utf-16", Range: sourceposition.Range{Start: sourceposition.Position{Character: 1}, End: sourceposition.Position{Character: 3}}}
	if got, e := readCaptureSourceScopeView(ctx, view, request, false, scope); e != nil || got.Text != "😀" {
		t.Fatal(got, e)
	}
	for _, mode := range []string{"membership", "encoding", "range", "utf8-midunit"} {
		t.Run(mode, func(t *testing.T) {
			v, q := view, request
			switch mode {
			case "membership":
				inv := *view.Invocation
				inv.Sources = nil
				v.Invocation = &inv
			case "encoding":
				q.Encoding = "unknown"
			case "range":
				q.Range.End.Line = 999
			case "utf8-midunit":
				q.Encoding = "utf-8"
				q.Range.End.Character = 2
			}
			before := scope.Stats()
			if _, e := readCaptureSourceScopeView(ctx, v, q, false, scope); e == nil {
				t.Fatal("P3 cached source bypassed", mode)
			}
			if mode == "membership" && scope.Stats().Requests != before.Requests {
				t.Fatal("P3 membership checked after lookup")
			}
		})
	}
}
func TestCaptureReadScopeSupportMembership(t *testing.T) {
	d, manifest, _ := sourceFixture(t, []byte("package p\n"), false)
	ctx := context.Background()
	view, err := InspectCapture(ctx, manifest, d)
	if err != nil {
		t.Fatal(err)
	}
	scope := capturegit.NewReadScope(ctx)
	defer scope.Close()
	request := CaptureSourceRequest{Path: "x.go", Encoding: "utf-8"}
	if _, err := readCaptureSourceScopeView(ctx, view, request, false, scope); err != nil {
		t.Fatal(err)
	}
	// This private-view counterfactual changes only membership after a hit is
	// available; public bridges still perform full retained replay beforehand.
	invocation, state := *view.Invocation, *view.State
	state.SupportSources = []provider.CaptureSupportSource{{Source: invocation.Sources[0]}}
	invocation.Sources = nil
	view.Invocation, view.State = &invocation, &state
	before := scope.Stats().Requests
	if _, err := readCaptureSourceScopeView(ctx, view, request, false, scope); err == nil || scope.Stats().Requests != before {
		t.Fatal("P3 support promoted to selected")
	}
	if _, err := readCaptureSourceScopeView(ctx, view, request, true, scope); err != nil {
		t.Fatal("P3 explicit support rejected", err)
	}
	state.SupportSources = nil
	before = scope.Stats().Requests
	if _, err := readCaptureSourceScopeView(ctx, view, request, true, scope); err == nil || scope.Stats().Requests != before {
		t.Fatal("P3 removed support reused cached bytes")
	}
}

func TestCaptureReadScopeInvalidUTF8(t *testing.T) {
	d, manifest, _ := sourceFixture(t, []byte{'A', '\n', 0xff}, false)
	ctx := context.Background()
	view, err := InspectCapture(ctx, manifest, d)
	if err != nil {
		t.Fatal(err)
	}
	scope := capturegit.NewReadScope(ctx)
	defer scope.Close()
	request := CaptureSourceRequest{Path: "x.go", Encoding: "utf-8"}
	for i := 0; i < 2; i++ {
		_, err := readCaptureSourceScopeView(ctx, view, request, false, scope)
		if !errors.Is(err, sourceposition.ErrInvalidUTF8) {
			t.Fatal("P3 UTF8 on hit/miss", err)
		}
	}
	if scope.Stats().Hits != 1 {
		t.Fatal("P3 UTF8 guard did not exercise hit")
	}
}
