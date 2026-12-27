package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"lsp-trace/internal/censusacquisition"
	"lsp-trace/internal/sourceobject"
	inv "lsp-trace/inventory"
)

func resolveCensusDirectoryOptions(o censusCLIOptions) (censusCLIOptions, error) {
	workspace, err := filepath.Abs(o.Workspace)
	if err != nil {
		return o, err
	}
	workspace, err = filepath.EvalSymlinks(workspace)
	if err != nil {
		return o, err
	}
	info, err := os.Stat(workspace)
	if err != nil {
		return o, err
	}
	if !info.IsDir() {
		return o, errors.New("census scope must be a directory")
	}
	if err := rejectWorkspaceArtifactStore(workspace); err != nil {
		return o, err
	}
	o.Workspace = workspace
	profile, err := resolveSharedProvider(workspace, profileFlags{Name: o.Profile, ConfigPath: o.ConfigPath}, o.Server)
	if err != nil {
		return o, err
	}
	o.resolvedProfile = &profile
	return o, nil
}

// Adapt selection/configuration only. The existing source owner owns discovery,
// internal resolution grouping, provider observations and transport cleanup.
func censusSourceConfig(o censusCLIOptions) (inventorySourceConfig, error) {
	if o.resolvedProfile == nil {
		return inventorySourceConfig{}, inv.ErrInvalid
	}
	p := *o.resolvedProfile
	args := append([]string(nil), p.Args...)
	if len(o.ServerArgs) != 0 {
		args = append([]string(nil), o.ServerArgs...)
	}
	c := inventorySourceConfig{Workspace: o.Workspace, Roots: append([]string(nil), o.Sources...),
		Filters:           censusacquisition.Filters{Includes: append([]string(nil), o.Includes...), Excludes: append([]string(nil), o.Excludes...)},
		PrunedDirectories: append([]string(nil), o.PrunedDirectories...), DownDepth: o.DownDepth, UpDepth: o.UpDepth,
		Command: p.Command, Args: args, Env: append(os.Environ(), p.Environment...), LanguagePolicy: p.LanguagePolicy.Clone()}
	return c, c.validate()
}

type censusInventoryView struct {
	inv.View
	Directory, Snapshot, ArtifactStore string
}

// The global operational store and exclusive directory guard remain held until
// the common owner has joined acquisition and persisted its terminal state.
// No intermediate native preparation, conversion or automatic retry exists.
func runCensusDirectory(ctx context.Context, destination string, config inventorySourceConfig, out, stderr io.Writer) (code int) {
	fail := func(err error) int { fmt.Fprintln(stderr, err); return 1 }
	if ctx == nil {
		return fail(inv.ErrInvalid)
	}
	if err := ctx.Err(); err != nil {
		return fail(err)
	}
	root, err := openConfiguredArtifactStore(config.Workspace)
	if err != nil {
		return fail(err)
	}
	var layout inventoryDirectory
	defer func() {
		if code != 0 && layout.Directory != "" {
			fmt.Fprintf(stderr, "Inventory NOT_READY or output uncertain at %s; inspect existing state with inventory read; no overwrite or automatic acquisition retry.\n", layout.Directory)
		}
		if err := root.Close(); err != nil {
			fmt.Fprintln(stderr, "inventory: global store close:", err)
			code = 1
		}
	}()
	objects, err := sourceobject.NewUnbounded(root)
	if err != nil {
		return fail(err)
	}
	deps := inv.ReferenceDependencies{Artifacts: root, Objects: objects}
	if err := config.validate(); err != nil {
		return fail(err)
	}
	layout, err = createInventoryDirectory(destination)
	if err != nil {
		return fail(err)
	}
	path, release, err := inventoryAdmit(layout.Snapshot)
	if err != nil {
		return fail(err)
	}
	defer func() {
		if err := release(); err != nil {
			fmt.Fprintln(stderr, "inventory: writer guard release failed; state may already be committed:", err)
			code = 1
		}
	}()
	owner, err := inv.NewReference(path, func(active context.Context, _ inv.Scope) (inv.Batch, error) {
		return inventorySourceAcquire(active, config, deps)
	}, deps)
	if err != nil {
		return fail(err)
	}
	run, err := startInventoryOwner(ctx, owner, inv.Scope{Roots: append([]string(nil), config.Roots...)})
	if err != nil {
		return fail(err)
	}
	view, err := owner.ReadContext(ctx, run, inv.Selection{Index: &inv.PageRequest{Size: 1}})
	if err != nil {
		return fail(err)
	}
	if err := ctx.Err(); err != nil {
		return fail(err)
	}
	encoder := json.NewEncoder(out)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(censusInventoryView{view, layout.Directory, path, root.Path()}); err != nil {
		return fail(err)
	}
	return 0
}
