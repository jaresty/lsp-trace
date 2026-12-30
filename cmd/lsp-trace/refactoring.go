package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"lsp-trace/census"
	"lsp-trace/refactoring"
	"lsp-trace/structure"
	"path/filepath"
	"strings"
)

const refactoringUsage = "refactor CENSUS_DIRECTORY --direction outgoing|incoming [--structure STRUCTURE_DIRECTORY]"

func runRefactor(ctx context.Context, args []string, out, stderr io.Writer) (code int) {
	if len(args) > 0 && args[0] == "work" {
		return runRefactorWork(ctx, args[1:], out, stderr)
	}
	fail := func(err error) int { fmt.Fprintln(stderr, err); return 1 }
	usage := func() int { fmt.Fprintln(stderr, "usage: lsp-trace "+refactoringUsage); return 2 }
	if len(args) == 1 && (args[0] == "--help" || args[0] == "-h") {
		fmt.Fprintln(out, "usage: lsp-trace "+refactoringUsage)
		fmt.Fprintln(out, "work: "+refactoringWorkUsage)
		fmt.Fprintln(out, refactoring.Qualification)
		return 0
	}
	if ctx == nil {
		return fail(refactoring.ErrInvalid)
	}
	if len(args) != 3 && len(args) != 5 {
		return usage()
	}
	if !inventoryArgument(args[0]) || strings.HasPrefix(args[0], "--") {
		return usage()
	}
	direction, structural := "", ""
	seen := map[string]bool{}
	for i := 1; i < len(args); i += 2 {
		key, value := args[i], args[i+1]
		if seen[key] || !inventoryArgument(value) || strings.HasPrefix(value, "--") {
			return usage()
		}
		seen[key] = true
		switch key {
		case "--direction":
			direction = value
		case "--structure":
			structural = value
		default:
			return usage()
		}
	}
	if direction != "outgoing" && direction != "incoming" {
		return usage()
	}
	if err := ctx.Err(); err != nil {
		return fail(err)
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
	captured, err := census.Read(ctx, filepath.Join(args[0], "census.json"), deps)
	if err != nil {
		return fail(err)
	}
	if captured.Evidence == nil {
		return fail(fmt.Errorf("census %s has no retained diagnostic evidence", captured.Status))
	}
	var selected *structure.Result
	if structural != "" {
		result, err := structure.Read(ctx, filepath.Join(structural, "structure.json"), deps)
		if err != nil {
			return fail(err)
		}
		selected = &result
	}
	report, err := refactoring.Analyze(ctx, *captured.Evidence, direction, selected, deps)
	if err != nil {
		return fail(err)
	}
	encoder := json.NewEncoder(out)
	encoder.SetIndent("", "  ")
	returnCode := 0
	if err = encoder.Encode(report); err != nil {
		returnCode = fail(err)
	}
	return returnCode
}
