package census

import (
	"context"
	"lsp-trace/internal/acquisition/provider"
	"lsp-trace/internal/capturegit"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestCaptureRequiredClosure(t *testing.T) {
	d, view := exactOccurrenceFixture(t)
	oracle := exactOccurrenceOracle(t, view)
	ctx := context.Background()
	required := make([]CaptureRequiredOccurrence, len(oracle))
	for i, row := range oracle {
		required[i] = CaptureRequiredOccurrence{row.Occurrence, false}
	}
	scope := capturegit.NewReadScope(ctx)
	defer scope.Close()
	got, _, err := ReadCaptureOccurrenceReferenceForInventoryRequiredSet(ctx, *view.Manifest.Evidence, d, required[0], required, scope)
	if err != nil || !reflect.DeepEqual(got, oracle[0]) {
		t.Fatal("first closure mismatch", err)
	}
	for _, want := range oracle {
		got, _, err := ReadCaptureOccurrenceReferenceForInventoryRead(ctx, *view.Manifest.Evidence, d, want.Occurrence, false, scope)
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Fatal("warm full provenance/multiplicity/conflict mismatch", err)
		}
	}
	if len(oracle[0].Supporting) != 7 || len(oracle[0].Conflicts) != 1 || scope.Stats().Bindings != 2 {
		t.Fatal("closure or bindings collapsed")
	}
	if scope.Err() != nil {
		t.Fatal("borrowed scope closed")
	}
	t.Log("ASSERT P2 complete closure multiplicity and conflicts on hits")
}
func TestCaptureRequiredUnrelated(t *testing.T) {
	d, view := exactOccurrenceFixture(t)
	oracle := exactOccurrenceOracle(t, view)
	var a, b CaptureSymbol
	for _, row := range oracle {
		if row.Path == "x.go" && a.Source == nil {
			a = row
		}
		if row.Path == "y.go" && b.Source == nil {
			b = row
		}
	}
	path := filepath.Join(b.Repository.CommonDir, "objects", b.Source.Blob[:2], b.Source.Blob[2:])
	saved, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := os.WriteFile(path, saved, 0600); err != nil {
			t.Error(err)
		}
	}()
	scope := capturegit.NewReadScope(context.Background())
	defer scope.Close()
	first := CaptureRequiredOccurrence{a.Occurrence, false}
	got, _, err := ReadCaptureOccurrenceReferenceForInventoryRequiredSet(context.Background(), *view.Manifest.Evidence, d, first, []CaptureRequiredOccurrence{first, first}, scope)
	if err != nil || !reflect.DeepEqual(got, a) || scope.Stats().Bindings != 1 || scope.Stats().Misses != 1 {
		t.Fatal("unrelated binding acquired or occurrences collapsed", err, scope.Stats())
	}
	t.Log("ASSERT P2 no unrelated source acquisition")
}
func TestCaptureRequiredSupport(t *testing.T) {
	responses := symbolResponses()
	responses[symbolOutgoing] = `[{"to":` + strings.ReplaceAll(symbolWire("main", 1, 5, 9, true), "$URI", "$OTHER") + `,"fromRanges":[]}]`
	d, m, _ := captureSymbolFixtureConfigured(t, symbolBody, relationCaps, true, responses, map[string]string{"y.go": symbolBody}, func(s *provider.Scope, p *provider.CapturePlan) {
		s.Roots = []string{"x.go"}
		p.ExplorationRoots = []string{"."}
		p.DownDepth = 2
	})
	ctx := context.Background()
	view, err := InspectCapture(ctx, m, d)
	if err != nil {
		t.Fatal(err)
	}
	var a, b CaptureSymbol
	for _, row := range exactOccurrenceOracle(t, view) {
		if row.Path == "x.go" && a.Source == nil {
			a = row
		}
		if row.Path == "y.go" && b.Source == nil {
			b = row
		}
	}
	if b.Source == nil {
		t.Fatal("missing support fixture")
	}
	scope := capturegit.NewReadScope(ctx)
	defer scope.Close()
	first := CaptureRequiredOccurrence{a.Occurrence, false}
	support := CaptureRequiredOccurrence{b.Occurrence, true}
	if _, _, err := ReadCaptureOccurrenceReferenceForInventoryRequiredSet(ctx, *view.Manifest.Evidence, d, first, []CaptureRequiredOccurrence{first, support}, scope); err != nil {
		t.Fatal(err)
	}
	for _, warm := range []bool{false, true} {
		sc := scope
		if !warm {
			sc = capturegit.NewReadScope(ctx)
			defer sc.Close()
		}
		wrong := CaptureRequiredOccurrence{b.Occurrence, false}
		before := sc.Stats()
		if _, _, err := ReadCaptureOccurrenceReferenceForInventoryRequiredSet(ctx, *view.Manifest.Evidence, d, wrong, []CaptureRequiredOccurrence{wrong}, sc); err == nil {
			t.Fatal("support promoted to selected")
		}
		if sc.Stats() != before {
			t.Fatal("invalid membership acquired bytes")
		}
	}
	got, _, err := ReadCaptureOccurrenceReferenceForInventoryRequiredSet(ctx, *view.Manifest.Evidence, d, support, []CaptureRequiredOccurrence{support}, scope)
	if err != nil || !reflect.DeepEqual(got, b) {
		t.Fatal("support hit provenance", err)
	}
	t.Log("ASSERT P2 support membership before preload and on hits")
}
