package censuscontinuation

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Bounded diagnostic of the explicitly selected public retained fixture. It does
// not alter public error redaction or any validator.
func TestPublicHandoffFixtureSemanticDiagnostic(t *testing.T) {
	ctx := context.Background()
	store := NewMemoryStore()
	dir := filepath.Join("..", "..", "cmd", "lsp-trace", "testdata", "experimental-handoff-root", "continuations", "objects", "sha256")
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(dir, entry.Name()))
		if err != nil {
			t.Fatal(err)
		}
		if err = store.PutAt(ctx, "sha256:"+entry.Name(), raw); err != nil {
			t.Fatal(err)
		}
	}
	pinRaw, err := os.ReadFile(filepath.Join(dir, "..", "..", "..", "pins.json"))
	if err != nil {
		t.Fatal(err)
	}
	var pins struct {
		Checkpoint string `json:"checkpoint_selector"`
	}
	if err = json.Unmarshal(pinRaw, &pins); err != nil {
		t.Fatal(err)
	}
	raw, err := store.Get(ctx, pins.Checkpoint)
	if err != nil {
		t.Fatal(err)
	}
	cp, err := ParseCheckpoint(raw)
	if err != nil {
		t.Fatal(err)
	}
	verified := newVerificationStore(store)
	for _, ref := range cp.Artifacts() {
		if err := verified.bind(ref); err != nil {
			t.Fatal(err)
		}
		if _, err := verified.parseArtifact(ctx, ref); err != nil {
			t.Fatalf("artifact kind=%s id=%s: %v", ref.Kind, ref.ID, err)
		}
	}
	state := pipelineState{checkpoint: cp, artifacts: cp.Artifacts(), contractID: cp.ContractID(), profileID: cp.ProfileID()}
	if err := loadState(ctx, verified, &state); err != nil {
		program, e := ReconstructProgramC(state.handoff, state.contract.ProgramCSeed())
		if e != nil {
			t.Fatal(e)
		}
		current, e := NewProgramCWitness(program)
		if e != nil {
			t.Fatal(e)
		}
		for _, ref := range cp.Artifacts() {
			if ref.Kind == "program_c" {
				prior, e := verified.parseArtifact(ctx, ref)
				if e != nil {
					t.Fatal(e)
				}
				t.Logf("algorithm retained=%q current=%q", prior.(ProgramCWitness).Outcome.Algorithm, current.Outcome.Algorithm)
			}
		}
		t.Fatalf("reconstruction %s: %v", strings.TrimPrefix(cp.ID(), "sha256:"), err)
	}
}
