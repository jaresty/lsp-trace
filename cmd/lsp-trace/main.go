// Experimental census/reference-inventory slice, not a replacement product.
package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"
)

type censusCLIOptions struct {
	Workspace, Profile, ConfigPath, Server                     string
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
		fmt.Fprintln(out, "Experimental: census SCOPE DIRECTORY | inventory --help | inspect --help")
		fmt.Fprintln(out, "Offline reference inventory: selected reading, descriptions, independent review/correction, grouping and callers/callees. Provisional; no MCP or native Trace.")
		return 0
	}
	if len(args) == 3 && args[0] == "census" {
		// Baseline censusrequest defaults, not a new provider scope.
		o, err := resolveCensusDirectoryOptions(censusCLIOptions{Workspace: args[1], Sources: []string{"."}, DownDepth: 1, UpDepth: 0})
		if err != nil {
			return fail(err)
		}
		c, err := censusSourceConfig(o)
		if err != nil {
			return fail(err)
		}
		return runCensusDirectory(ctx, args[2], c, out, stderr)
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
	fmt.Fprintln(stderr, "usage: lsp-trace census SCOPE DIRECTORY | inventory read DIRECTORY [SELECTION_JSON]")
	return 2
}
