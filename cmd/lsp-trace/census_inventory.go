package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"lsp-trace/census"
	"lsp-trace/internal/acquisition/provider"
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
	if o.ExploreRoot != "" {
		repository, err := filepath.Abs(o.ExploreRoot)
		if err != nil {
			return o, err
		}
		repository, err = filepath.EvalSymlinks(repository)
		if err != nil {
			return o, err
		}
		info, err := os.Stat(repository)
		if err != nil {
			return o, err
		}
		if !info.IsDir() {
			return o, errors.New("explore-root must be a directory")
		}
		rel, err := filepath.Rel(repository, workspace)
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
			return o, errors.New("census scope must be within explore-root")
		}
		o.Sources = []string{filepath.ToSlash(rel)}
		o.ExplorationRoots = []string{"."}
		o.ExploreRoot = repository
		workspace = repository
	}
	if err := provider.ValidateExplorationPolicy(provider.Scope{Workspace: workspace, Roots: o.Sources, ExplorationRoots: o.ExplorationRoots}); err != nil {
		return o, err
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
	c := inventorySourceConfig{Workspace: o.Workspace, Roots: append([]string(nil), o.Sources...), ExplorationRoots: append([]string(nil), o.ExplorationRoots...),
		Filters:           censusacquisition.Filters{Includes: append([]string(nil), o.Includes...), Excludes: append([]string(nil), o.Excludes...)},
		PrunedDirectories: append([]string(nil), o.PrunedDirectories...), DownDepth: o.DownDepth, UpDepth: o.UpDepth,
		Command: p.Command, Args: args, Env: append(os.Environ(), p.Environment...), LanguagePolicy: p.LanguagePolicy.Clone()}
	return c, c.validate()
}

type censusInventoryView struct {
	census.Manifest
	Directory, Snapshot, ArtifactStore string
}

// The global operational store and exclusive directory guard remain held until
// the census owner has completed acquisition and persisted its bound terminal state.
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
			fmt.Fprintf(stderr, "Census NOT_READY or output uncertain at %s; inspect existing state with census read; no overwrite or automatic acquisition retry.\n", layout.Directory)
		}
		if err := root.Close(); err != nil {
			fmt.Fprintln(stderr, "census: global store close:", err)
			code = 1
		}
	}()
	objects, err := sourceobject.NewUnbounded(root)
	if err != nil {
		return fail(err)
	}
	deps := census.Dependencies{Artifacts: root, Objects: objects}
	if err := config.validate(); err != nil {
		return fail(err)
	}
	layout, err = createInventoryDirectory(destination)
	if err != nil {
		return fail(err)
	}
	layout.Snapshot = filepath.Join(layout.Directory, "census.json")
	path, release, err := inventoryAdmit(layout.Snapshot)
	if err != nil {
		return fail(err)
	}
	defer func() {
		if err := release(); err != nil {
			fmt.Fprintln(stderr, "census: writer guard release failed; state may already be committed:", err)
			code = 1
		}
	}()
	view, err := census.Capture(ctx, path, deps, func(active context.Context) (provider.Record, error) { return inventorySourceAcquire(active, config) })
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
