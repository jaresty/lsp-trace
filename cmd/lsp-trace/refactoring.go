package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"lsp-trace/census"
	"lsp-trace/refactoring"
	"lsp-trace/structure"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

const refactoringUsage = "refactor CAPTURE_DIRECTORY --direction outgoing|incoming [--structure-capture STRUCTURE_JSON]"
const refactoringReadUsage = "refactor read REPORT_JSON --occurrence TOKEN [--after TOKEN] [--size N]"

func runRefactor(ctx context.Context, args []string, out, stderr io.Writer) (code int) {
	if len(args) > 0 && args[0] == "read" {
		return runRefactorRead(ctx, args[1:], out, stderr)
	}
	if len(args) > 0 && args[0] == "work" {
		return runRefactorWork(ctx, args[1:], out, stderr)
	}
	fail := func(err error) int { fmt.Fprintln(stderr, err); return 1 }
	usage := func() int { fmt.Fprintln(stderr, "usage: lsp-trace "+refactoringUsage); return 2 }
	if len(args) == 1 && (args[0] == "--help" || args[0] == "-h") {
		fmt.Fprintln(out, "usage: lsp-trace "+refactoringUsage)
		fmt.Fprintln(out, "work: "+refactoringWorkUsage)
		fmt.Fprintln(out, "read: "+refactoringReadUsage)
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
		case "--structure-capture":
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
	captured, err := census.InspectCapture(ctx, filepath.Join(args[0], "capture.json"), deps)
	if err != nil {
		return fail(err)
	}
	if captured.Manifest.Evidence == nil {
		return fail(fmt.Errorf("capture %s has no retained diagnostic evidence", captured.Manifest.Status))
	}
	var selected *structure.CaptureResult
	if structural != "" {
		raw, err := os.ReadFile(structural)
		if err != nil {
			return fail(err)
		}
		result, err := refactoring.DecodeStructureCapture(raw)
		if err != nil {
			return fail(err)
		}
		selected = &result
	}
	report, err := refactoring.Analyze(ctx, *captured.Manifest.Evidence, direction, selected, deps)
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

func runRefactorRead(ctx context.Context, args []string, out, stderr io.Writer) (code int) {
	fail := func(err error) int { fmt.Fprintln(stderr, err); return 1 }
	usage := func() int { fmt.Fprintln(stderr, "usage: lsp-trace "+refactoringReadUsage); return 2 }
	if len(args) < 3 || len(args)%2 != 1 || !inventoryArgument(args[0]) {
		return usage()
	}
	token, after, size := "", "", 0
	seen := map[string]bool{}
	for i := 1; i < len(args); i += 2 {
		key, value := args[i], args[i+1]
		if seen[key] || !inventoryArgument(value) {
			return usage()
		}
		seen[key] = true
		switch key {
		case "--occurrence":
			token = value
		case "--after":
			after = value
		case "--size":
			n, err := strconv.Atoi(value)
			if err != nil || n <= 0 {
				return usage()
			}
			size = n
		default:
			return usage()
		}
	}
	if token == "" {
		return usage()
	}
	if ctx == nil {
		return fail(refactoring.ErrInvalid)
	}
	r, err := refactoring.ReadReport(ctx, args[0])
	if err != nil {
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
	page, err := refactoring.ReadOccurrence(ctx, r, deps, token, after, size)
	if err != nil {
		return fail(err)
	}
	encoder := json.NewEncoder(out)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(page); err != nil {
		return fail(err)
	}
	return 0
}
