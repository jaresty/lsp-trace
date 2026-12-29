package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"path/filepath"
	"strings"

	"lsp-trace/census"
	"lsp-trace/internal/acquisition/provider"
	"lsp-trace/internal/sourceobject"
	inv "lsp-trace/inventory"
	"lsp-trace/structure"
)

func retainedDependencies() (census.Dependencies, func() error, error) {
	root, err := openConfiguredArtifactStore("")
	if err != nil {
		return census.Dependencies{}, nil, err
	}
	objects, err := sourceobject.NewUnbounded(root)
	if err != nil {
		_ = root.Close()
		return census.Dependencies{}, nil, err
	}
	return census.Dependencies{Artifacts: root, Objects: objects}, root.Close, nil
}
func runRetained(ctx context.Context, command string, args []string, out, stderr io.Writer) (code int) {
	fail := func(err error) int { fmt.Fprintln(stderr, err); return 1 }
	usage := func() int {
		fmt.Fprintln(stderr, "usage: census read CENSUS_DIRECTORY | structure derive CENSUS_DIRECTORY STRUCTURE_DIRECTORY | structure read STRUCTURE_DIRECTORY | inventory start CENSUS_DIRECTORY INVENTORY_DIRECTORY [--structure STRUCTURE_DIRECTORY]")
		return 2
	}
	if ctx == nil {
		return fail(inv.ErrInvalid)
	}
	if len(args) == 1 && (args[0] == "--help" || args[0] == "-h") {
		fmt.Fprintln(out, "structure derive CENSUS_DIRECTORY STRUCTURE_DIRECTORY | structure read STRUCTURE_DIRECTORY")
		fmt.Fprintln(out, census.Qualification)
		return 0
	}
	if err := ctx.Err(); err != nil {
		return fail(err)
	}
	if command == "census" {
		if len(args) != 2 || args[0] != "read" {
			return usage()
		}
	} else if command == "structure" {
		if !(len(args) == 2 && args[0] == "read" || len(args) == 3 && args[0] == "derive") {
			return usage()
		}
	} else if command == "inventory" {
		if !(len(args) == 3 || len(args) == 5 && args[3] == "--structure") || args[0] != "start" {
			return usage()
		}
	} else {
		return usage()
	}
	for i, arg := range args {
		if !inventoryArgument(arg) {
			return usage()
		}
		if i > 0 && strings.HasPrefix(arg, "--") && !(command == "inventory" && i == 3 && arg == "--structure") {
			return usage()
		}
	}
	deps, close, err := retainedDependencies()
	if err != nil {
		return fail(err)
	}
	defer func() {
		if err := close(); err != nil {
			fmt.Fprintln(stderr, err)
			code = 1
		}
	}()
	emit := func(v any) int {
		e := json.NewEncoder(out)
		e.SetIndent("", "  ")
		if err := e.Encode(v); err != nil {
			return fail(err)
		}
		return 0
	}
	if command == "structure" && args[0] == "read" {
		s, err := structure.Read(ctx, filepath.Join(args[1], "structure.json"), deps)
		if err != nil {
			return fail(err)
		}
		numerical, err := structure.Open(ctx, s, deps)
		if err != nil {
			return fail(err)
		}
		return emit(struct {
			structure.Result
			Numerical any
		}{s, numerical})
	}
	c, err := census.Read(ctx, filepath.Join(args[1], "census.json"), deps)
	if err != nil {
		return fail(err)
	}
	if command == "census" {
		var native *provider.ReferenceView
		if c.Evidence != nil {
			_, e, err := census.Open(ctx, *c.Evidence, deps)
			if err != nil {
				return fail(err)
			}
			view, err := e.View()
			if err != nil {
				return fail(err)
			}
			native = &view
		}
		return emit(struct {
			census.Manifest
			Native *provider.ReferenceView `json:",omitempty"`
		}{c, native})
	}
	if c.Status != "ready" || c.Evidence == nil {
		return fail(fmt.Errorf("census is not ready: %s", c.Status))
	}
	var s *structure.Result
	if command == "inventory" && len(args) == 5 {
		got, err := structure.Read(ctx, filepath.Join(args[4], "structure.json"), deps)
		if err != nil {
			return fail(err)
		}
		if got.Census != *c.Evidence {
			return fail(inv.ErrInvalid)
		}
		s = &got
	}
	layout, err := createInventoryDirectory(args[2])
	if err != nil {
		return fail(err)
	}
	if command == "structure" {
		got, err := structure.Derive(ctx, *c.Evidence, deps)
		if err != nil {
			return fail(err)
		}
		if err = structure.Save(ctx, filepath.Join(layout.Directory, "structure.json"), got, deps); err != nil {
			return fail(err)
		}
		return emit(got)
	}
	path, release, err := inventoryAdmit(layout.Snapshot)
	if err != nil {
		return fail(err)
	}
	defer func() {
		if err := release(); err != nil {
			fmt.Fprintln(stderr, err)
			code = 1
		}
	}()
	owner, run, err := inv.StartRetained(ctx, path, *c.Evidence, s, inv.ReferenceDependencies{Artifacts: deps.Artifacts, Objects: deps.Objects})
	if err != nil {
		return fail(err)
	}
	view, err := owner.ReadContext(ctx, run, inv.Selection{Index: &inv.PageRequest{Size: 1}})
	if err != nil {
		return fail(err)
	}
	if code := emit(view); code != 0 {
		return code
	}
	if view.Status != "ready" {
		return fail(fmt.Errorf("inventory is not ready: %s", view.Failure))
	}
	return 0
}
