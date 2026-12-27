package inventory

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSnapshotCleanupAndFormat(t *testing.T) {
	dir := t.TempDir()
	o := &Owner{path: filepath.Join(dir, "inventory.json")}
	s := snapshot{Version: 3, Origin: referenceOrigin, Run: "fixture", Scope: Scope{Roots: []string{"."}}, Status: "acquiring"}
	if err := o.save(context.Background(), s); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(o.path)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := json.Marshal(s)
	want, _ := json.Marshal(envelope{digest(body), s})
	if !bytes.Equal(raw, want) {
		t.Fatal("snapshot encoding/hash changed")
	}
	primary, cleanup := errors.New("controlled close failure"), errors.New("controlled removal failure")
	testHookSnapshotClosed = func() error { return primary }
	testHookSnapshotRemove = func(string) error { return cleanup }
	defer func() { testHookSnapshotClosed = nil; testHookSnapshotRemove = nil }()
	if err = o.save(context.Background(), s); !errors.Is(err, primary) || !errors.Is(err, cleanup) {
		t.Fatalf("lost owned failure: %v", err)
	}
	current, err := os.ReadFile(o.path)
	if err != nil || !bytes.Equal(current, want) {
		t.Fatalf("failed replacement changed prior snapshot: %v", err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	residues := 0
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".inventory-") {
			residues++
			if err = os.Remove(filepath.Join(dir, e.Name())); err != nil {
				t.Fatal(err)
			}
		}
	}
	if residues != 1 {
		t.Fatalf("cleanup failure residue not observable: %d", residues)
	}
	testHookSnapshotClosed = nil
	testHookSnapshotRemove = nil
	if err = o.save(context.Background(), s); err != nil {
		t.Fatal(err)
	}
}
