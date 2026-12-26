package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"

	"lsp-trace/internal/ancillaryinspection"
	"lsp-trace/internal/captureset"
	"lsp-trace/internal/inspection"
	"lsp-trace/internal/schema"
)

// Compatibility aliases keep adjacent CLI adapters source-stable while projection
// semantics live in the importable inspection package.
type inspectSummary = inspection.Summary
type inspectBundle = inspection.Bundle
type inspectProjection = inspection.Projection
type inspectAllSeed = inspection.AllSeed
type inspectRecords = inspection.Records
type inspectAccounting = inspection.Accounting
type inspectAllProjection = inspection.AllProjection

func projectSeedInspection(data []byte, label string) (inspectProjection, error) {
	return inspection.ProjectSeed(data, label)
}

func projectAllSeedInspection(data []byte) (inspectAllProjection, error) {
	return inspection.ProjectAllSeeds(data)
}

func validateAllSeedAccounting(projection inspectAllProjection) error {
	return inspection.ValidateAllSeedAccounting(projection)
}

const inspectUsage = "usage: lsp-trace inspect INPUT [--json] (saved native, user TOML artifact_store: tree or explicitly derived JSON; no provider/source workspace)\n  Native tree includes grouped caller members and separate reference-location/binding evidence.\n       lsp-trace inspect REQUEST.json --hydrated --mixed-reference-projection --artifact-store ROOT --json\nLegacy graph/source modes (not native saved results):\nusage: lsp-trace inspect SELECTOR_OR_ARTIFACT (--seed LABEL | --all-seeds) [--json]\n       lsp-trace inspect CAPTURE_SET_SELECTOR --private-capture-set-root ABSOLUTE_ROOT [--json]\n       lsp-trace inspect SELECTOR_OR_ARTIFACT --all-seeds --ancillary [--page] [--cursor TOKEN] --json\n       lsp-trace inspect ARTIFACT --hydrated [--node ID | --relation ID | --sibling-relation ID] [options]\n       lsp-trace inspect SELECTOR --hydrated (--publication-root ROOT | --artifact-store ROOT | --private-root ROOT --enable-private-paths) --artifact-schema-id ID --artifact-digest sha256:HEX --artifact-generation g-HEX --artifact-byte-length N [options]"

func runInspect(args []string, stdout, stderr io.Writer) int {
	if len(args) >= 2 && (args[1] == "callers" || args[1] == "callees") {
		return runInspectRelationshipQuestion(args, stdout, stderr)
	}
	fs := flag.NewFlagSet("inspect", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() {
		fmt.Fprintln(stderr, inspectUsage)
		fmt.Fprintln(stderr, inspectRelationshipsUsage)
		fs.PrintDefaults()
	}
	if len(args) == 0 {
		fs.Usage()
		return 1
	}
	if args[0] == "-h" || args[0] == "--help" {
		fs.Usage()
		return 0
	}
	input := args[0]
	seedLabel := fs.String("seed", "", "existing seed label")
	allSeeds := fs.Bool("all-seeds", false, "inspect every stored seed")
	ancillary := fs.Bool("ancillary", false, "emit lsp-trace.inspect-ancillary.v1 delivery")
	jsonOutput := fs.Bool("json", false, "emit JSON")
	privateCaptureSetRoot := fs.String("private-capture-set-root", "", "cleaned absolute pinned private capture-set publication root")
	hydrated := addHydratedFlags(fs)
	if err := fs.Parse(args[1:]); err != nil {
		return 1
	}
	legacyVisited, hydratedVisited, privateCaptureSetVisited, storeVisited := false, false, false, false
	fs.Visit(func(f *flag.Flag) {
		if f.Name == "seed" || f.Name == "all-seeds" {
			legacyVisited = true
		}
		if f.Name == "artifact-store" {
			storeVisited = true
		}
		if hydratedFlag(f.Name) && f.Name != "artifact-store" {
			hydratedVisited = true
		}
		if f.Name == "private-capture-set-root" {
			privateCaptureSetVisited = true
		}
	})
	if storeVisited && !hydrated.enabled {
		fmt.Fprintln(stderr, "saved inspect uses user TOML artifact_store; no --artifact-store selector")
		return 1
	}
	if hydrated.mixedReferenceProjection {
		invalidFlag := ""
		fs.Visit(func(f *flag.Flag) {
			if hydratedFlag(f.Name) && f.Name != "hydrated" && f.Name != "mixed-reference-projection" && f.Name != "artifact-store" && f.Name != "output" {
				invalidFlag = f.Name
			}
		})
		if invalidFlag != "" {
			fmt.Fprintln(stderr, "mixed projection: incompatible flag --"+invalidFlag)
			return 1
		}
	}
	if hydrated.mixedReferenceProjection && !hydrated.enabled {
		fmt.Fprintln(stderr, "inspect hydrated: INVALID_INPUT: projection mode requires --hydrated")
		return 1
	}
	if privateCaptureSetVisited {
		if *privateCaptureSetRoot == "" || legacyVisited || hydratedVisited || storeVisited || hydrated.enabled || *ancillary || fs.NArg() != 0 {
			fmt.Fprintln(stderr, "inspect capture-set: INVALID_INPUT: private capture-set inspection requires only SELECTOR, --private-capture-set-root ABSOLUTE_ROOT, and optional --json")
			return 1
		}
		return runInspectCaptureSet(input, *privateCaptureSetRoot, *jsonOutput, stdout, stderr)
	}
	if len(input) >= len(captureset.CaptureSetSelectorPrefix) && input[:len(captureset.CaptureSetSelectorPrefix)] == captureset.CaptureSetSelectorPrefix {
		fmt.Fprintln(stderr, "inspect capture-set: PRIVATE_PATHS_DISABLED: --private-capture-set-root is required")
		return 1
	}
	if hydrated.enabled {
		if legacyVisited || *ancillary || fs.NArg() != 0 {
			fmt.Fprintln(stderr, "inspect: INVALID_INPUT: hydrated and legacy selectors are incompatible")
			return 1
		}
		return runInspectHydrated(input, hydrated, *jsonOutput, stdout, stderr)
	}
	if *ancillary {
		if !*allSeeds || *seedLabel != "" || fs.NArg() != 0 {
			fmt.Fprintln(stderr, inspectUsage)
			return 1
		}
		if hydrated.request.Page && !*jsonOutput {
			fmt.Fprintln(stderr, "inspect ancillary: INVALID_INPUT: --page requires --json")
			return 1
		}
		loaded, err := loadInspectArtifactWithCustody(input)
		if err != nil {
			fmt.Fprintf(stderr, "inspect ancillary: %v\n", err)
			return 1
		}
		raw, _ := json.Marshal(string(loaded.artifact))
		r := ancillaryinspection.Request{Input: raw, Ancillary: true, Page: hydrated.request.Page, Cursor: hydrated.request.Cursor, Generation: loaded.selectorGeneration, Policy: ancillaryinspection.Policy{MaxPageBytes: hydrated.request.CorePolicy.MaxPageBytes, MaxPages: hydrated.request.CorePolicy.MaxPages, MaxOutputBytes: hydrated.request.CorePolicy.MaxOutputBytes}}
		r.Selector.AllSeeds = true
		view, err := ancillaryinspection.Inspect(r)
		if err != nil {
			fmt.Fprintf(stderr, "inspect ancillary: %v\n", err)
			return 1
		}
		encoded, _ := json.Marshal(view)
		_, err = stdout.Write(append(encoded, '\n'))
		if err != nil {
			fmt.Fprintf(stderr, "inspect ancillary: %v\n", err)
			return 1
		}
		return 0
	}
	if hydratedVisited {
		fmt.Fprintln(stderr, "inspect: INVALID_INPUT: focused options require --hydrated or --ancillary")
		return 1
	}
	if fs.NArg() != 0 {
		fmt.Fprintln(stderr, inspectUsage)
		return 1
	}
	ctx, cancel := signalContext()
	defer cancel()
	saved, err := loadSavedResult(ctx, input, hydrated.artifactStore, nil)
	if err != nil {
		fmt.Fprintf(stderr, "inspect: %v\n", err)
		return 1
	}
	if saved.native != nil {
		if legacyVisited {
			fmt.Fprintln(stderr, "inspect: UNSUPPORTED_VIEW: omit legacy --seed/--all-seeds; saved native inspection uses the retained requested scope")
			return 1
		}
		format := "tree"
		if *jsonOutput {
			format = "json"
		}
		if err := writeSavedNative(ctx, saved.native, format, stdout); err != nil {
			fmt.Fprintf(stderr, "inspect: %v\n", err)
			return 1
		}
		return 0
	}
	if (*seedLabel == "") == !*allSeeds {
		fmt.Fprintln(stderr, inspectUsage)
		return 1
	}
	data := saved.input.artifact
	var projection any
	if *allSeeds {
		projection, err = inspection.ProjectAllSeeds(data)
	} else {
		projection, err = inspection.ProjectSeed(data, *seedLabel)
	}
	if err != nil {
		fmt.Fprintf(stderr, "inspect: %v\n", err)
		return 1
	}
	encoded, err := json.Marshal(projection)
	if err != nil {
		fmt.Fprintf(stderr, "inspect: %v\n", err)
		return 1
	}
	if err := schema.ValidateInspection(encoded); err != nil {
		fmt.Fprintf(stderr, "inspect: %v\n", err)
		return 1
	}
	encoded = append(encoded, '\n')
	if _, err := stdout.Write(encoded); err != nil {
		fmt.Fprintf(stderr, "inspect: %v\n", err)
		return 1
	}
	return 0
}

type inspectArtifactLoad struct {
	artifact           []byte
	selectorGeneration string
}

func loadInspectArtifactWithCustody(path string) (inspectArtifactLoad, error) {
	loaded, err := resolveSavedInput(path)
	if err != nil {
		return inspectArtifactLoad{}, err
	}
	if err := validateSavedLegacy(loaded); err != nil {
		return inspectArtifactLoad{}, err
	}
	return loaded, nil
}
