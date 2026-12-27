package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"lsp-trace/internal/sourceobject"
	inv "lsp-trace/inventory"
)

// Extracted read-only orchestration from inventory.go; both root close and guard
// release are checked. Reopen itself retains interrupted-state recording.
func runInventoryRead(ctx context.Context, directory string, q inv.Selection, out, stderr io.Writer) (code int) {
	fail := func(err error) int { fmt.Fprintln(stderr, err); return 1 }
	if ctx == nil {
		return fail(inv.ErrInvalid)
	}
	if err := ctx.Err(); err != nil {
		return fail(err)
	}
	layout, err := resolveInventoryDirectory(directory)
	if err != nil {
		return fail(err)
	}
	root, err := openConfiguredArtifactStore("")
	if err != nil {
		return fail(err)
	}
	defer func() {
		if err := root.Close(); err != nil {
			fmt.Fprintln(stderr, "inventory: store close:", err)
			code = 1
		}
	}()
	objects, err := sourceobject.NewUnbounded(root)
	if err != nil {
		return fail(err)
	}
	path, release, err := inventoryAdmit(layout.Snapshot)
	if err != nil {
		return fail(err)
	}
	defer func() {
		if err := release(); err != nil {
			fmt.Fprintln(stderr, "inventory: guard release:", err)
			code = 1
		}
	}()
	owner, err := inv.ReopenReferenceContext(ctx, path, inv.ReferenceDependencies{Artifacts: root, Objects: objects})
	if err != nil {
		return fail(err)
	}
	view, err := owner.ReadContext(ctx, owner.CurrentRun(), q)
	if err != nil {
		return fail(err)
	}
	if err := ctx.Err(); err != nil {
		return fail(err)
	}
	e := json.NewEncoder(out)
	e.SetIndent("", "  ")
	if err := e.Encode(struct {
		inv.View
		Directory string
	}{view, layout.Directory}); err != nil {
		return fail(err)
	}
	return 0
}
