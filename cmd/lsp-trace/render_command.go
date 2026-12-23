package main

import (
	"errors"
	"flag"
	"fmt"
	"io"

	"lsp-trace/internal/presentation"
)

const renderUsage = "usage: lsp-trace render SELECTOR_OR_ARTIFACT [--artifact-store ROOT] [--format auto|tree|json|summary|mermaid] [--detail compact|full]\n  saved native: explicit --artifact-store ROOT; auto/tree is the scoped tree, json is a derived report, not exact parent bytes. No provider or source workspace is used. Grouped callers include member names/locations; references distinguish observations from symbol bindings.\n  legacy graph: auto is summary; tree/summary/mermaid retain legacy rendering."

func runRender(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("render", flag.ContinueOnError)
	fs.SetOutput(stderr)
	format := fs.String("format", "auto", "auto (native tree / legacy summary), tree, json (native derived report), summary or mermaid (legacy)")
	detail := fs.String("detail", string(presentation.DetailCompact), "compact or full legacy evidence detail")
	store := fs.String("artifact-store", "", "existing owner-only host artifact root; required for saved native evidence")
	fs.Usage = func() { fmt.Fprintln(stderr, renderUsage); fs.PrintDefaults() }
	if len(args) == 0 {
		fs.Usage()
		return 1
	}
	if args[0] == "--help" || args[0] == "-h" {
		fs.Usage()
		return 0
	}
	if err := fs.Parse(args[1:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 1
	}
	if fs.NArg() != 0 {
		fs.Usage()
		return 1
	}
	fail := func(err error) int { fmt.Fprintf(stderr, "render: %v\n", err); return 1 }
	ctx, cancel := signalContext()
	defer cancel()
	saved, err := loadSavedResult(ctx, args[0], *store, nil)
	if err != nil {
		return fail(err)
	}
	if saved.native != nil {
		detailVisited := false
		fs.Visit(func(f *flag.Flag) {
			if f.Name == "detail" {
				detailVisited = true
			}
		})
		if detailVisited {
			return fail(savedFailure("UNSUPPORTED_VIEW", "omit legacy --detail for saved native evidence", nil))
		}
		if err := writeSavedNative(ctx, saved.native, *format, stdout); err != nil {
			return fail(err)
		}
		return 0
	}
	if *format == "auto" {
		*format = string(presentation.FormatSummary)
	}
	output, err := presentation.Render(saved.input.artifact, presentation.Options{Format: presentation.Format(*format), Detail: presentation.Detail(*detail)})
	if err != nil {
		return fail(err)
	}
	if err := writeCLIContext(ctx, stdout, []byte(output)); err != nil {
		return fail(err)
	}
	return 0
}
