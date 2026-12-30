// Experimental census/reference-inventory slice, not a replacement product.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
)

type censusCLIOptions struct {
	Workspace, ExploreRoot, Profile, ConfigPath, Server        string
	ExplorationRoots                                           []string
	Sources, Includes, Excludes, PrunedDirectories, ServerArgs []string
	DownDepth, UpDepth                                         int
	resolvedProfile                                            *resolvedProfile
}

func main() {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	defer cancel()
	os.Exit(runContext(ctx, os.Args[1:], os.Stdout, os.Stderr))
}
func run(args []string, out, stderr io.Writer) int {
	return runContext(context.Background(), args, out, stderr)
}
func runContext(ctx context.Context, args []string, out, stderr io.Writer) int {
	fail := func(err error) int { fmt.Fprintln(stderr, err); return 1 }
	if len(args) == 1 && (args[0] == "--help" || args[0] == "-h") {
		fmt.Fprintln(out, "Experimental: census [--explore-root REPOSITORY] [--down-depth N] [--up-depth N] SCOPE CENSUS_DIRECTORY | census read CENSUS_DIRECTORY | structure derive CENSUS_DIRECTORY STRUCTURE_DIRECTORY | structure read STRUCTURE_DIRECTORY | inventory start CENSUS_DIRECTORY INVENTORY_DIRECTORY [--structure STRUCTURE_DIRECTORY] | refactor CENSUS_DIRECTORY --direction outgoing|incoming [--structure STRUCTURE_DIRECTORY] | refactor work --help | inventory --help | inspect --help | skills show lsp-trace-retained-work")
		fmt.Fprintln(out, skillsRoles)
		fmt.Fprintln(out, censusCaptureUsage)
		fmt.Fprintln(out, censusDepthHelp)
		fmt.Fprintln(out, "Offline reference inventory: selected reading, descriptions, independent review/correction, grouping and callers/callees. Provisional; no MCP or native Trace.")
		return 0
	}
	if len(args) > 0 && args[0] == "refactor" {
		return runRefactor(ctx, args[1:], out, stderr)
	}
	if len(args) > 0 && args[0] == "structure" {
		return runRetained(ctx, args[0], args[1:], out, stderr)
	}
	if len(args) > 0 && args[0] == "skills" {
		return runSkills(args[1:], out, stderr)
	}
	if len(args) > 1 && args[0] == "census" && (args[1] == "capture" || args[1] == "inspect" || args[1] == "source" || args[1] == "reading" || args[1] == "symbols" || args[1] == "symbol" || args[1] == "relationships" || args[1] == "relationship") {
		return runCapture(ctx, args[1:], out, stderr)
	}
	if len(args) > 1 && (args[0] == "structure" || args[0] == "census" && args[1] == "read" || args[0] == "inventory" && args[1] == "start") {
		return runRetained(ctx, args[0], args[1:], out, stderr)
	}
	if len(args) > 0 && args[0] == "census" {
		o, destination, err := parseCensusCLIOptions(args[1:])
		if errors.Is(err, flag.ErrHelp) {
			fmt.Fprintln(out, censusUsage)
			fmt.Fprintln(out, censusDepthHelp)
			return 0
		}
		if err != nil {
			fmt.Fprintln(stderr, err)
			fmt.Fprintln(stderr, censusUsage)
			return 2
		}
		o, err = resolveCensusDirectoryOptions(o)
		if err != nil {
			return fail(err)
		}
		c, err := censusSourceConfig(o)
		if err != nil {
			return fail(err)
		}
		return runCensusDirectory(ctx, destination, c, out, stderr)
	}
	if len(args) > 0 && args[0] == "inventory" {
		return runInventoryWithQuestion(ctx, args[1:], os.Stdin, out, stderr, nil)
	}
	if len(args) > 0 && args[0] == "inspect" {
		if len(args) == 2 && (args[1] == "--help" || args[1] == "-h") {
			fmt.Fprintln(out, inspectRelationshipsUsage)
			return 0
		}
		q, err := parseRelationshipQuestion(args[1:])
		if err != nil {
			return fail(err)
		}
		return runInventoryWithQuestion(ctx, []string{"read", q.Directory}, nil, out, stderr, &q)
	}
	fmt.Fprintln(stderr, censusUsage+" | inventory read DIRECTORY [SELECTION_JSON]")
	return 2
}
