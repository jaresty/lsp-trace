package main

import (
	"flag"
	"fmt"
	"io"
	"strings"
)

const censusUsage = "usage: lsp-trace census [--down-depth N] [--up-depth N] SCOPE CENSUS_DIRECTORY | census read CENSUS_DIRECTORY"
const censusDepthHelp = "--down-depth N: outgoing/callee depth (default 1); --up-depth N: incoming/caller depth (default 0). Nonnegative integers; zero disables that direction. Flags may precede or follow positionals. Depth bounds traversal, not graph completeness. Capture writes census.json only; structure derive and inventory start are separate offline commands. authority=0; accepted=false; completeness=UNKNOWN; absence=PROHIBITED; ANALYZED_VERSION_UNVERIFIED."

// Parse before resolving scope/configuration or opening files. FlagSet retains
// standard integer, equals-form, repeated-flag and error semantics; the small
// loop permits flags on either side of the two positionals. -- ends flags.
func parseCensusCLIOptions(args []string) (censusCLIOptions, string, error) {
	o := censusCLIOptions{Sources: []string{"."}}
	fs := flag.NewFlagSet("census", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.IntVar(&o.DownDepth, "down-depth", 1, "outgoing/callee depth")
	fs.IntVar(&o.UpDepth, "up-depth", 0, "incoming/caller depth")
	var positional []string
	for len(args) > 0 {
		arg := args[0]
		if arg == "--" {
			positional = append(positional, args[1:]...)
			break
		}
		if arg == "-" || !strings.HasPrefix(arg, "-") {
			positional = append(positional, arg)
			args = args[1:]
			continue
		}
		// Only registered integer flags consume a separate value, including a
		// negative value (which is rejected after standard integer parsing).
		n := 1
		name := strings.TrimPrefix(strings.TrimPrefix(arg, "-"), "-")
		if fs.Lookup(name) != nil && len(args) > 1 {
			n = 2
		}
		if err := fs.Parse(args[:n]); err != nil {
			return o, "", err
		}
		if o.DownDepth < 0 || o.UpDepth < 0 {
			return o, "", fmt.Errorf("census depths must be nonnegative")
		}
		args = args[n:]
	}
	if len(positional) != 2 {
		return o, "", fmt.Errorf("census requires SCOPE and DIRECTORY")
	}
	o.Workspace = positional[0]
	return o, positional[1], nil
}
