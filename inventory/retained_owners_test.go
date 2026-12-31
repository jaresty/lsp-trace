package inventory

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"lsp-trace/census"
	"lsp-trace/internal/acquisition/provider"
	"lsp-trace/internal/publication"
	"lsp-trace/internal/sourceobject"
	"lsp-trace/refactoring"
	"lsp-trace/structure"
)

func TestRetainedOwnersLegacyBoundary(t *testing.T) {
	_, d, record := sourceBatch(t)
	deps := census.Dependencies{Artifacts: d.Artifacts, Objects: d.Objects}
	path := filepath.Join(t.TempDir(), "census.json")
	m, err := census.Capture(context.Background(), path, deps, func(context.Context) (provider.Record, error) { return record, nil })
	if err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(path)
	raw, err := publication.ReadObjectExactContext(context.Background(), d.Artifacts, census.ArtifactPrefix, *m.Evidence)
	if err != nil {
		t.Fatal(err)
	}
	var artifact map[string]json.RawMessage
	_ = json.Unmarshal(raw, &artifact)
	for _, field := range []string{"Batch", "Projection", "Tasks", "Structure", "Partition", "Format"} {
		if _, ok := artifact[field]; ok {
			t.Fatal("census owns inventory/structure metadata", field)
		}
	}
	t.Setenv("PATH", "")
	if _, err := structure.Derive(context.Background(), *m.Evidence, deps); err != nil {
		t.Fatal(err)
	}
	// Legacy census evidence remains readable by its legacy structure owner,
	// but cannot be admitted to the capture-backed refactoring owner.
	for _, direction := range []string{"outgoing", "incoming"} {
		if _, err := refactoring.Analyze(context.Background(), *m.Evidence, direction, nil, deps); err == nil {
			t.Fatal("refactoring admitted legacy census", direction)
		}
	}
	for i := 0; i < 2; i++ {
		if _, _, err := StartRetained(context.Background(), filepath.Join(t.TempDir(), "inventory.json"), *m.Evidence, nil, d); err == nil {
			t.Fatal("legacy carrier admitted to capture inventory")
		}
	}
	after, _ := os.ReadFile(path)
	if string(before) != string(after) {
		t.Fatal("independent consumers mutated census")
	}
}
func TestCensusPartialDiagnosticRetention(t *testing.T) {
	_, d, record := sourceBatch(t)
	record.Failure = "controlled partial provider observation"
	if err := record.Validate(); err != nil {
		t.Fatal("partial fixture invalid", err)
	}
	deps := census.Dependencies{Artifacts: d.Artifacts, Objects: d.Objects}
	for _, cancelWork := range []bool{false, true} {
		ctx, cancel := context.WithCancel(context.Background())
		path := filepath.Join(t.TempDir(), "census.json")
		m, err := census.Capture(ctx, path, deps, func(context.Context) (provider.Record, error) {
			if cancelWork {
				cancel()
			}
			return record, errors.New("partial callback")
		})
		cancel()
		if err == nil || m.Evidence == nil || m.Status == "ready" {
			t.Fatal("partial diagnostics lost/promoted", m, err)
		}
		if _, err = census.Read(context.Background(), path, deps); err != nil {
			t.Fatal(err)
		}
		_, e, err := census.Open(context.Background(), *m.Evidence, deps)
		if err != nil || e.Failure() == "" {
			t.Fatal("partial diagnostic replay", err)
		}
		if _, err = structure.Derive(context.Background(), *m.Evidence, deps); err == nil {
			t.Fatal("partial census derived structure")
		}
		if _, _, err = StartRetained(context.Background(), filepath.Join(t.TempDir(), "inventory.json"), *m.Evidence, nil, d); err == nil {
			t.Fatal("partial census started inventory")
		}
		if _, err := refactoring.Analyze(context.Background(), *m.Evidence, "outgoing", nil, deps); err == nil {
			t.Fatal("refactoring admitted partial legacy census")
		}
	}
}

// All structural/refactoring reads resolve protocol dependencies, but never fetch
// a source body merely because it appears in the candidate universe.
type denySourceBodies struct {
	Objects census.Objects
	denied  map[sourceobject.Identity]bool
}

func (d denySourceBodies) Publish(raw []byte) (sourceobject.Identity, error) {
	return d.Objects.Publish(raw)
}
func (d denySourceBodies) Get(id sourceobject.Identity) (sourceobject.Object, error) {
	if d.denied[id] {
		return sourceobject.Object{}, errors.New("unselected source body requested")
	}
	return d.Objects.Get(id)
}
func TestIndependentOwnersSelectedOnlySources(t *testing.T) {
	b, d, _ := legacyOwnerBatch(t)
	cd := census.Dependencies{Artifacts: d.Artifacts, Objects: d.Objects}
	retained, err := census.Admit(context.Background(), b.Reference.Acquisition, cd)
	if err != nil {
		t.Fatal(err)
	}
	global, err := provider.GlobalReferenceObjects(retained)
	if err != nil {
		t.Fatal(err)
	}
	globals := map[sourceobject.Identity]bool{}
	for _, id := range global {
		globals[id] = true
	}
	denied := map[sourceobject.Identity]bool{}
	for _, s := range retained.Sources {
		if !globals[s.Object] {
			denied[s.Object] = true
		}
	}
	if len(denied) == 0 {
		t.Fatal("fixture has no source-only object")
	}
	cd.Objects = denySourceBodies{d.Objects, denied}
	s, err := structure.Derive(context.Background(), b.Reference.Acquisition, cd)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = structure.Open(context.Background(), s, cd); err != nil {
		t.Fatal(err)
	}
	if _, err = refactoring.Analyze(context.Background(), b.Reference.Acquisition, "outgoing", nil, cd); err == nil {
		t.Fatal("refactoring admitted legacy source evidence")
	}
}
