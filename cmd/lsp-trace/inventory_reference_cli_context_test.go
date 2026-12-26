package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	inv "lsp-trace/inventory"
)

func TestInventoryReferenceCLIContextOperations(t *testing.T) {
	for _, op := range []string{"read", "export-references", "assignment", "respond"} {
		t.Run(op, func(t *testing.T) {
			f := newReferenceFixture(t)
			configureGlobalFixture(t, f.root, "")
			directory := filepath.Dir(f.path)
			task := f.first(t)
			before, e := os.ReadFile(f.path)
			if e != nil {
				t.Fatal(e)
			}
			var input []byte
			var args []string
			switch op {
			case "read":
				args = []string{op, directory, string(f.run), "-"}
				input, _ = json.Marshal(inv.Selection{Packet: &inv.PacketRequest{Task: task}})
			case "export-references":
				args = []string{op, directory, string(f.run)}
			case "assignment":
				args = assignmentArgs(directory, f.run, task)
			case "respond":
				args = responseArgs(directory, f.run, task, "author", "describe", "-")
				input = []byte(`{"verdict":"COMPLETE","target_role":"controlled function","consumer_need":{"status":"UNRESOLVED","value":""},"provided_behavior":{"value":"declares a function","consumer_relative":false},"boundary_contribution":"fixture","limitations":["not semantic acceptance"]}`)
			}
			parent, cancel := context.WithCancel(context.Background())
			defer cancel()
			ctx := &inventoryFileReadCancel{Context: parent, cancel: cancel}
			var out, diagnostic bytes.Buffer
			code := runInventory(ctx, args, bytes.NewReader(input), &out, &diagnostic)
			if code == 0 || !ctx.fired || !strings.Contains(diagnostic.String(), "context canceled") || out.Len() != 0 {
				t.Fatalf("CLI context not preserved: code=%d fired=%v output=%s diagnostic=%s", code, ctx.fired, &out, &diagnostic)
			}
			after, e := os.ReadFile(f.path)
			if e != nil || !bytes.Equal(before, after) {
				t.Fatal("refused command changed snapshot", e)
			}
		})
	}
}
