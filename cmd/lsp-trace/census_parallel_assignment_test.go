//go:build lsp_trace_controlled_describe_fixture

package main

import (
	"bytes"
	"fmt"
	"os"
	"testing"

	"lsp-trace/internal/publication"
	"lsp-trace/internal/sourceobject"
	inv "lsp-trace/inventory"
)

// Two independent common API owners read a stable saved state concurrently.
// CLI reads still take the existing exclusive guard: this does not bypass that
// contract, introduce shared CLI locking, or claim independent semantic actors.
func concurrentCensusAssignments(t *testing.T, snapshot string, root *publication.Root, run inv.RunID, entries []inv.IndexEntry, names map[inv.TaskID]string, template []byte) [][]byte {
	t.Helper()
	before, err := os.ReadFile(snapshot)
	if err != nil {
		t.Fatal(err)
	}
	type result struct {
		index       int
		description []byte
		err         error
	}
	ready := make(chan struct{}, 2)
	start := make(chan struct{})
	finished := make(chan result, 2)
	for i, entry := range entries {
		go func(i int, task inv.Task) {
			ready <- struct{}{}
			<-start
			r := result{index: i}
			defer func() { finished <- r }()
			objects, err := sourceobject.NewUnbounded(root)
			if err != nil {
				r.err = err
				return
			}
			owner, err := inv.ReopenReferenceContext(t.Context(), snapshot, inv.ReferenceDependencies{Artifacts: root, Objects: objects})
			if err != nil {
				r.err = err
				return
			}
			view, err := owner.ReadContext(t.Context(), run, inv.Selection{Packet: &inv.PacketRequest{Task: task, Page: inv.PageRequest{Size: 100}}})
			if err != nil {
				r.err = err
				return
			}
			if view.Packet == nil {
				r.err = fmt.Errorf("assignment absent")
				return
			}
			var selected []byte
			for _, part := range view.Packet.Parts {
				if part.Section == "root" {
					selected = append(selected, part.Content...)
				}
			}
			if !bytes.Contains(selected, []byte("func "+names[task.ID])) {
				r.err = fmt.Errorf("independent selected body mismatch")
				return
			}
			r.description = bytes.Replace(template, []byte("controlled function"), []byte("controlled "+names[task.ID]), 1)
		}(i, entry.Task)
	}
	<-ready
	<-ready
	close(start)
	descriptions := make([][]byte, 2)
	for range 2 {
		r := <-finished
		if r.err != nil {
			t.Error(r.err)
		}
		descriptions[r.index] = r.description
	}
	after, err := os.ReadFile(snapshot)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("concurrent assignment reads changed stable state", err)
	}
	if t.Failed() {
		t.FailNow()
	}
	return descriptions
}
