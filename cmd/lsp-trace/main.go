// Experimental census/reference-inventory slice, not a replacement product.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"lsp-trace/internal/strictjson"
	inv "lsp-trace/inventory"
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
		fmt.Fprintln(out, "Experimental: census SCOPE DIRECTORY | inventory read DIRECTORY [SELECTION_JSON]")
		fmt.Fprintln(out, "Read modes: metadata/index or validated Export only. Provisional provider observations; no Describe/review/group/MCP delivery.")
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
	if (len(args) == 3 || len(args) == 4) && args[0] == "inventory" && args[1] == "read" {
		q := inv.Selection{}
		if len(args) == 4 {
			raw := []byte(args[3])
			if err := strictjson.RejectDuplicates(raw); err != nil {
				return fail(err)
			}
			// Closed two-mode public selector, not the broader semantic API.
			var allowed struct {
				Index  *inv.PageRequest
				Export *inv.ReferenceExportRequest
			}
			d := json.NewDecoder(bytes.NewReader(raw))
			d.DisallowUnknownFields()
			if err := d.Decode(&allowed); err != nil {
				return fail(err)
			}
			if !json.Valid(raw) {
				return fail(inv.ErrInvalid)
			}
			q.Index, q.Export = allowed.Index, allowed.Export
		}
		return runInventoryRead(ctx, args[2], q, out, stderr)
	}
	fmt.Fprintln(stderr, "usage: lsp-trace census SCOPE DIRECTORY | inventory read DIRECTORY [SELECTION_JSON]")
	return 2
}
