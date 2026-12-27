package main

import (
	"bytes"
	inv "lsp-trace/inventory"
	"strings"
	"testing"
)

func TestGroupedAssignmentPresentation(t *testing.T) {
	task := inv.Task{ID: "task", Evidence: "community-evidence", Revision: 1, Kind: "describe"}
	q := inv.Selection{Packet: &inv.PacketRequest{Task: task}}
	v := inv.View{Run: "run", Status: "ready", Packet: &inv.Packet{Version: inv.ReferenceVersion, Task: task, Evidence: task.Evidence, Roots: []string{"endpoint-a", "endpoint-b"}, Members: []string{"endpoint-a", "endpoint-b", "nonroot"}}, Page: &inv.PageInfo{}}
	var output bytes.Buffer
	if err := renderInventoryAssignment(&output, q, v); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"endpoint-a", "endpoint-b", "nonroot", inv.ReferenceVersion} {
		if !strings.Contains(output.String(), want) {
			t.Fatalf("group presentation missing %s", want)
		}
	}
}
