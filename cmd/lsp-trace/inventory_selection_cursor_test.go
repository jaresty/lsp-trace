package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"

	inv "lsp-trace/inventory"
)

// Current Source-backed input; change only selectors, never state/task/revision.
// The fixture helper admits a checked-in record in process, with no provider.
func TestCurrentRetainedSelectionCursorBinding(t *testing.T) {
	path := filepath.Join(t.TempDir(), "run.json")
	started := inventoryNativeFixture(t, path)
	owner, err := inv.Reopen(path)
	if err != nil {
		t.Fatal(err)
	}
	task := started.Index[0].Task
	original := inv.PacketRequest{Task: task, Members: []string{}, Page: inv.PageRequest{Size: 1}}
	first, err := owner.Read(started.Run, inv.Selection{Packet: &original})
	if err != nil || first.Page == nil || first.Page.Next == "" {
		t.Fatal("missing continuation", err)
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	original.Page.After = first.Page.Next
	for _, kind := range []string{"members", "sections"} {
		changed := original
		if kind == "members" {
			changed.Members = []string{first.Packet.Root}
		} else {
			changed.Sections = []inv.PacketSelection{{Section: "member-info", MemberID: first.Packet.Root}}
		}
		if _, err := owner.Read(started.Run, inv.Selection{Packet: &changed}); !errors.Is(err, inv.ErrStale) {
			t.Fatalf("%s-only change: got %v, want stale", kind, err)
		}
	}
	if _, err := owner.Read(started.Run, inv.Selection{Packet: &original}); err != nil {
		t.Fatal("unchanged selection continuation failed", err)
	}
	after, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("cursor checks changed snapshot", err)
	}
	current, err := owner.Read(started.Run, inv.Selection{})
	if err != nil || current.Index[0].Task != task {
		t.Fatal("cursor checks changed task", err)
	}
}
