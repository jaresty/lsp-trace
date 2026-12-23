package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"

	"lsp-trace/internal/ancillaryinspection"
	"lsp-trace/internal/captureset"
	"lsp-trace/internal/graph"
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

const inspectUsage = "usage: lsp-trace inspect SELECTOR_OR_ARTIFACT (--seed LABEL | --all-seeds) [--json]\n       lsp-trace inspect CAPTURE_SET_SELECTOR --private-capture-set-root ABSOLUTE_ROOT [--json]\n       lsp-trace inspect SELECTOR_OR_ARTIFACT --all-seeds --ancillary [--page] [--cursor TOKEN] --json\n       lsp-trace inspect REQUEST.json --hydrated --retained-projection-v2 --artifact-store ROOT [--publication-root ROOT] --json\n       lsp-trace inspect ARTIFACT --hydrated [--node ID | --relation ID | --sibling-relation ID] [options]\n       lsp-trace inspect SELECTOR --hydrated (--publication-root ROOT | --artifact-store ROOT | --private-root ROOT --enable-private-paths) --artifact-schema-id ID --artifact-digest sha256:HEX --artifact-generation g-HEX --artifact-byte-length N [options]"

func runInspect(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("inspect", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() {
		fmt.Fprintln(stderr, inspectUsage)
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
	legacyVisited, hydratedVisited, privateCaptureSetVisited := false, false, false
	fs.Visit(func(f *flag.Flag) {
		if f.Name == "seed" || f.Name == "all-seeds" {
			legacyVisited = true
		}
		if hydratedFlag(f.Name) {
			hydratedVisited = true
		}
		if f.Name == "private-capture-set-root" {
			privateCaptureSetVisited = true
		}
	})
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
	if (hydrated.retainedProjectionV2 || hydrated.mixedReferenceProjection) && !hydrated.enabled {
		fmt.Fprintln(stderr, "inspect hydrated: INVALID_INPUT: projection mode requires --hydrated")
		return 1
	}
	if privateCaptureSetVisited {
		if *privateCaptureSetRoot == "" || legacyVisited || hydratedVisited || hydrated.enabled || *ancillary || fs.NArg() != 0 {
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
	if (*seedLabel == "") == !*allSeeds || fs.NArg() != 0 {
		fmt.Fprintln(stderr, inspectUsage)
		return 1
	}
	data, err := loadInspectArtifact(input)
	if err != nil {
		fmt.Fprintf(stderr, "inspect: %v\n", err)
		return 1
	}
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

func loadInspectArtifact(path string) ([]byte, error) {
	loaded, err := loadInspectArtifactWithCustody(path)
	return loaded.artifact, err
}

func loadInspectArtifactWithCustody(path string) (inspectArtifactLoad, error) {
	input, err := os.ReadFile(path)
	if err != nil {
		return inspectArtifactLoad{}, err
	}
	var header struct {
		SchemaVersion string `json:"schema_version"`
	}
	if err := json.Unmarshal(input, &header); err != nil {
		return inspectArtifactLoad{}, fmt.Errorf("malformed input: %w", err)
	}
	if header.SchemaVersion != "" {
		version := ""
		switch header.SchemaVersion {
		case graph.SchemaVersionV3:
			version = "v3"
		case graph.SchemaVersionV5:
			version = "v5"
		default:
			return inspectArtifactLoad{}, fmt.Errorf("inspection requires %s or %s", graph.SchemaVersionV3, graph.SchemaVersionV5)
		}
		if _, err := schema.Validate(input, version); err != nil {
			return inspectArtifactLoad{}, err
		}
		return inspectArtifactLoad{artifact: input}, nil
	}

	loaded, _, err := loadValidatedCustodiedGeneration(path)
	if err != nil {
		return inspectArtifactLoad{}, err
	}
	if _, err := schema.Validate(loaded.artifact, "v3"); err != nil {
		return inspectArtifactLoad{}, err
	}
	return inspectArtifactLoad{artifact: loaded.artifact, selectorGeneration: loaded.generation}, nil
}
