package censuscontinuation

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// Opt-in producer regeneration, never part of ordinary test execution. The
// controlled source is synthetic; no provider or durable CLI workflow is run.
func TestRegeneratePublicHandoffFixture(t *testing.T) {
	if os.Getenv("LSP_TRACE_REGENERATE_PUBLIC_HANDOFF") != "1" {
		t.Skip("explicit fixture regeneration only")
	}
	ctx := context.Background()
	base := filepath.Join("..", "..", "cmd", "lsp-trace", "testdata", "experimental-handoff-root")
	dir := filepath.Join(base, "continuations", "objects", "sha256")
	var oldPins struct {
		Checkpoint string `json:"checkpoint_selector"`
	}
	raw, err := os.ReadFile(filepath.Join(base, "pins.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err = json.Unmarshal(raw, &oldPins); err != nil {
		t.Fatal(err)
	}
	raw, err = os.ReadFile(filepath.Join(dir, strings.TrimPrefix(oldPins.Checkpoint, "sha256:")))
	if err != nil {
		t.Fatal(err)
	}
	old, err := ParseCheckpoint(raw)
	if err != nil {
		t.Fatal(err)
	}
	var handoff CommittedHandoff
	var contract ContinuationContract
	for _, ref := range old.Artifacts() {
		if ref.Kind != "handoff" && ref.Kind != "continuation_contract" {
			continue
		}
		data, e := os.ReadFile(filepath.Join(dir, strings.TrimPrefix(ref.ID, "sha256:")))
		if e != nil {
			t.Fatal(e)
		}
		if ref.Kind == "handoff" {
			handoff, e = Parse(data)
		} else {
			contract, e = ParseContinuationContract(data)
		}
		if e != nil {
			t.Fatal(e)
		}
	}
	projection, err := handoff.Projection()
	if err != nil {
		t.Fatal(err)
	}
	f := fixture{input: BuildInput{Projection: projection}, workspace: "/fixture", sources: map[string][]byte{"file:///fixture/a.go": []byte("package fixture\n\nfunc T0() {}\nfunc T1() {}\n")}}
	store := NewMemoryStore()
	result := Run(ctx, Request{Handoff: handoff, Workspace: f.workspace, Contract: contract, Store: store, FreshCapture: testFreshCapture(t, f), StopAfter: StopAfterDescribeRequests})
	if result.Err != nil || result.Status != StatusPaused {
		t.Fatalf("current producer: status=%s err=%v", result.Status, result.Err)
	}
	chain, err := VerifyChain(ctx, store, result.CheckpointID)
	if err != nil {
		t.Fatal(err)
	}
	objects := map[string][]byte{}
	for _, cp := range chain {
		data, e := cp.Bytes()
		if e != nil {
			t.Fatal(e)
		}
		selector, e := store.Put(ctx, data)
		if e != nil {
			t.Fatal(e)
		}
		objects[selector] = data
		for _, ref := range cp.Artifacts() {
			data, e := store.Get(ctx, ref.ID)
			if e != nil {
				t.Fatal(e)
			}
			objects[ref.ID] = data
		}
	}
	prepared, err := PreparePrivateHandoffSelector(ctx, store, result.CheckpointID)
	if err != nil {
		t.Fatal(err)
	}
	type pin struct {
		Selector string `json:"selector"`
		Bytes    int    `json:"bytes"`
	}
	pins := struct {
		Checkpoint string `json:"checkpoint_selector"`
		Prepared   string `json:"prepared_selector"`
		Objects    []pin  `json:"objects"`
	}{Checkpoint: result.CheckpointID, Prepared: prepared}
	for selector, data := range objects {
		pins.Objects = append(pins.Objects, pin{selector, len(data)})
	}
	sort.Slice(pins.Objects, func(i, j int) bool { return pins.Objects[i].Selector < pins.Objects[j].Selector })
	pinRaw, err := json.MarshalIndent(pins, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	// Nothing is replaced until producer, chain verification and preparation pass.
	oldEntries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for selector, data := range objects {
		if err = os.WriteFile(filepath.Join(dir, strings.TrimPrefix(selector, "sha256:")), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, entry := range oldEntries {
		if _, keep := objects["sha256:"+entry.Name()]; !keep {
			if err = os.Remove(filepath.Join(dir, entry.Name())); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err = os.WriteFile(filepath.Join(base, "pins.json"), append(pinRaw, '\n'), 0600); err != nil {
		t.Fatal(err)
	}
	t.Logf("verified current producer chain: checkpoint=%s prepared=%s objects=%d", result.CheckpointID, prepared, len(objects))
}
