package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"embed"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/signal"
	"path/filepath"
	"runtime/debug"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"lsp-trace/internal/dispatch"
	"lsp-trace/internal/graph"
	"lsp-trace/internal/jsonrpc"
	"lsp-trace/internal/lsp"
	"lsp-trace/internal/mcp"
	"lsp-trace/internal/normativeanalytics"
	"lsp-trace/internal/schema"
	"lsp-trace/internal/server"
	"lsp-trace/internal/source"
	"lsp-trace/internal/traverse"
)

//go:embed SKILL.md
var embeddedSkill string

//go:embed SKILL.md references/*.md embedded-skills/**
var embeddedSkills embed.FS

var (
	buildVersion = "devel"
	buildCommit  = "UNKNOWN"
)

func buildIdentity() (version, revision, modified string) {
	version, revision, modified = buildVersion, buildCommit, "UNKNOWN"
	if info, ok := debug.ReadBuildInfo(); ok {
		if version == "devel" && info.Main.Version != "" && info.Main.Version != "(devel)" {
			version = info.Main.Version
		}
		for _, setting := range info.Settings {
			switch setting.Key {
			case "vcs.revision":
				if revision == "UNKNOWN" {
					revision = setting.Value
				}
			case "vcs.modified":
				modified = setting.Value
			}
		}
	}
	return version, revision, modified
}

func versionText() string {
	version, revision, modified := buildIdentity()
	return fmt.Sprintf("lsp-trace %s revision=%s modified=%s", version, revision, modified)
}

type infoOutput struct {
	Version                    string              `json:"version"`
	BuildRevision              string              `json:"build_revision"`
	Schemas                    map[string][]string `json:"schemas"`
	DefaultMCPToolProfile      string              `json:"default_mcp_tool_profile"`
	AdvertisedToolCount        int                 `json:"advertised_tool_count"`
	DispatchableOperationCount int                 `json:"dispatchable_operation_count"`
	InlineByteLimit            uint64              `json:"inline_byte_limit"`
}

func runInfo(stdout, stderr io.Writer) int {
	version, revision, _ := buildIdentity()
	registry := mcp.NewRegistry(false)
	capabilities := registry.Capabilities()
	output := infoOutput{
		Version: version, BuildRevision: revision, Schemas: schema.RegisteredFamilies(),
		DefaultMCPToolProfile: capabilities["active_tool_profile"].(string),
		AdvertisedToolCount:   len(registry.Advertised()), DispatchableOperationCount: len(registry.Tools()),
		InlineByteLimit: capabilities["inline_byte_limit"].(uint64),
	}
	encoder := json.NewEncoder(stdout)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(output); err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	return 0
}

func writeStructuredIncompleteStatus(w io.Writer, published bool) {
	destination := "full graph was written to stdout"
	if published {
		destination = "--output contains a generation selector; the full graph is the selected generation's artifact.json"
	}
	fmt.Fprintf(w, "status: structured incomplete graph serialized (%s); exit code 2 is not an invocation failure; inspect summary.traversal_complete and each seed.failure before interpreting seed collections\n", destination)
}

const usageText = `usage:
  ` + censusInvocationUsage + `
    Source-provider acquisition into a new directory containing inventory.json.
    Shared TOML selects default_profile and the existing global artifact_store.
  lsp-trace inventory read DIRECTORY
  lsp-trace inventory --help  (exact reading, review/correction, grouping and continuation)
    No source-start, retained-start or native preparation import. No automatic retry.
    Provider-free --enumeration-preflight --machine remains a separate scope check.

Trace callers or inspect live context at one position (requires a language server):
  lsp-trace trace --at main.go:12:8 --format tree  # user artifact_store/default_profile; cwd workspace
  lsp-trace context --machine --workspace . --server gopls --at main.go:12:8

Ask about retained callers/callees offline (no provider; current checkout correspondence not checked):
  lsp-trace inspect INVENTORY callers NAME [--file PATH] [--at LINE:COLUMN]
  lsp-trace inspect INVENTORY callees NAME [--size 20] [--json]
  Prints separate graph relations and unbound provider observations; copy Next to continue.

Open saved native evidence offline (no provider/source workspace; user-configured global store):
  lsp-trace render saved.json --format tree
  lsp-trace inspect saved.json --json
  JSON inspection is a derived report, not the exact native parent bytes.

Read a retained graph, render it, or compare two seed labels:
  lsp-trace inspect GRAPH --all-seeds --json > inspection.json
  lsp-trace render GRAPH --format tree
  lsp-trace filter inspection.json --compare-seeds LEFT --compare-seeds RIGHT

More commands:
  lsp-trace advanced  # specialist syntax, schemas and skill export
  lsp-trace legacy    # lsp-trace slice and lsp-trace incoming remain callable
  lsp-trace info      # binary capabilities; use --version for the version`

const advancedUsage = `advanced operations (invoke directly, without "advanced"):
  lsp-trace program-c compose PATH|-
  lsp-trace program-c leiden --seed N --pagerank-top-k N --hub-top-k N [--format text|json] [--output SELECTOR] [--emit-community-register PATH] PATH|-
  lsp-trace aggregate-communities --graph PATH --partition PATH [--partition PATH...] [--output PATH]
  lsp-trace context-delta --before FILE --after FILE --machine
  lsp-trace context-churn --input FILE --workspace PATH --from REVISION --to REVISION --machine
  lsp-trace context-churn-symbols --input FILE --workspace PATH --from REVISION --to REVISION --server ABSOLUTE_PATH [--server-arg VALUE...] --language-id ID --machine
  lsp-trace experimental-handoff prepare --publication-root ROOT --checkpoint-selector sha256:HEX
  lsp-trace experimental-handoff retain-result --publication-root ROOT --prepared-selector sha256:HEX --submission PATH|-
  lsp-trace experimental-handoff admit-result --publication-root ROOT --result-selector sha256:HEX
  lsp-trace experimental-handoff prepare-candidates --publication-root ROOT --admission-selector sha256:HEX
  lsp-trace experimental-handoff retain-grouping --publication-root ROOT --candidate-selector sha256:HEX --submission PATH|-
  lsp-trace export-retained-calls [--version v1|v2|v3] [--output SELECTOR] PATH|-
  lsp-trace bounded-retained-metrics [--output SELECTOR] PATH|-
  lsp-trace bounded-retained-analysis --operation PROJECT|PATH|COMPONENTS [--start ID --end ID | --mode WEAK|STRONG] [--max-work N] [--output SELECTOR] PATH|-
  lsp-trace bounded-retained-analysis-v2 --operation ANALYSIS --filter RELATION --max-work N [--output SELECTOR] (PATH|- | --publication-root ROOT --publication-selector SELECTOR --input-schema-id ID --input-digest sha256:HEX --input-byte-length N)
  lsp-trace bounded-retained-metrics-v2 --operation METRICS --filter RELATION --max-work N [--output SELECTOR] (PATH|- | --publication-root ROOT --publication-selector SELECTOR --input-schema-id ID --input-digest sha256:HEX --input-byte-length N)
  lsp-trace bounded-retained-ranking-v2 --operation RANKING --filter RELATION --max-work N [--output SELECTOR] (PATH|- | --publication-root ROOT --publication-selector SELECTOR --input-schema-id ID --input-digest sha256:HEX --input-byte-length N)
  lsp-trace verify PATH
  lsp-trace verify passage --artifact-digest sha256:HEX --inspection-id ID --seed LABEL --node ID --uri URI --range-mode EXACT|INTERSECTS --position-encoding utf-8|utf-16|utf-32 --start-line N --start-character N --end-line N --end-character N --passage-digest sha256:HEX [immutable ingress flags] PATH_OR_SELECTOR
  lsp-trace custody SELECTOR
  lsp-trace execute --request-id ID --input PATH|-
  lsp-trace provider conformance --executable ABSOLUTE_PATH --input PATH|- [--arg VALUE...]
  lsp-trace schema get --family graph|inspect|filter|passage-verification|vcs-symbol-churn-sidecar --version VERSION
  lsp-trace schema get --schema v1|v2|v3
  lsp-trace validate --family graph|inspect|filter|passage-verification|vcs-symbol-churn-sidecar --version VERSION PATH|-
  lsp-trace validate [--schema v1|v2|v3] PATH|-
  lsp-trace validate-private-request-diagnostics PRIVATE_PATH [PUBLIC_V3_PATH]
  lsp-trace skill get
  lsp-trace skill get (lsp-trace|lsp-trace-feature-inventory) DESTINATION
  lsp-trace bounded-retained-ranking --algorithm PAGERANK|PPR [--seed ID=WEIGHT] [--output SELECTOR] PATH|-
  lsp-trace program-c instability --seeds N,N --algorithm-version VERSION --parameters-sha256 DIGEST --resource-policy-sha256 DIGEST PATH|-

terminology:
  target selector identifies a symbol or position
  output destination is a caller-provided publication location
  artifact selector is a product-generated reference to an immutable artifact`

type stringsFlag []string

func (s *stringsFlag) String() string     { return strings.Join(*s, ",") }
func (s *stringsFlag) Set(v string) error { *s = append(*s, v); return nil }

type seedSpec struct {
	Label string `json:"label"`
	At    string `json:"at"`
}

type config struct {
	workspace, command, at, seedFile, languageID, output, schema           string
	provenanceInvocationID, provenanceCaller, provenanceSource             string
	provenanceSourceRevision, provenanceServerVersion, provenanceTimestamp string
	provenanceToolVersion                                                  string
	args, env, ats                                                         stringsFlag
	seeds                                                                  []seedSpec
	maxDepth, maxNodes, concurrency                                        int
	timeout, requestTimeout                                                time.Duration
	logLevel, traceLSP                                                     string
	pretty, topmostSiblings, expandDispatchFamily                          bool
}

func main() {
	code := run(os.Args[1:])
	os.Exit(code)
}
func run(args []string) int {
	if len(args) > 0 && args[0] == "inventory" {
		ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
		defer cancel()
		return runInventory(ctx, args[1:], os.Stdin, os.Stdout, os.Stderr)
	}
	if len(args) > 0 && args[0] == "experimental-handoff" {
		ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
		defer cancel()
		return runExperimentalHandoff(ctx, args[1:], os.Stdin, os.Stdout, os.Stderr)
	}
	if len(args) > 0 && args[0] == "census" {
		return runCensus(args[1:], os.Stdout, os.Stderr)
	}
	clean, machine, machineState := extractMachineMode(args)
	legacy, isLegacy := legacyCLI{}, false
	if len(clean) > 0 {
		legacy, isLegacy = legacyOperation(clean[0], clean[1:])
	}
	if !isLegacy {
		return runCore(args)
	}
	if machineState != machineFlagOK {
		if machine {
			writeMachineInvocationError(os.Stderr, legacy)
		} else if machineState == machineFlagDuplicate {
			fmt.Fprintln(os.Stderr, "duplicate --machine")
		} else {
			fmt.Fprintln(os.Stderr, "invalid --machine boolean value")
		}
		return 1
	}
	help := len(clean) > 1 && (clean[1] == "--help" || clean[1] == "-h")
	if help {
		return runCore(clean)
	}
	validation, valid, validationCode := validateLegacyInvocation(clean)
	if !valid {
		if machine {
			writeMachineInvocationError(os.Stderr, legacy)
			return validationCode
		}
		return runCore(clean)
	}
	if validation.help {
		_, _ = io.WriteString(os.Stdout, validation.helpOutput)
		return 0
	}
	writeLegacyWarning(os.Stderr, legacy, machine)
	if !machine {
		return runCorePrepared(clean, validation)
	}
	code, _ := captureProcessStderr(func() int { return runCorePrepared(clean, validation) })
	if code != 0 {
		writeMachineInvocationError(os.Stderr, legacy)
	}
	return code
}

type legacyInvocation struct {
	args               []string
	acquisitionVersion string
	acquisitionArgs    []string
	incoming           *incomingSyntax
	help               bool
	helpOutput         string
}

func validateLegacyInvocation(args []string) (*legacyInvocation, bool, int) {
	if len(args) == 0 {
		return nil, false, 1
	}
	validation := &legacyInvocation{}
	var code int
	code, validation.helpOutput, _ = captureProcessOutput(func() int {
		version, rest, err := acquisitionVersion(args[1:])
		if err != nil {
			return 1
		}
		// Versioned acquisition owns a separate FlagSet. Validate through the
		// same parser and argument-only preflight used by execution, stopping
		// before warnings, filesystem access, or runtime dispatch.
		if version == "v2" || version == "v3" {
			validation.args = append([]string(nil), args...)
			validation.acquisitionVersion = version
			validation.acquisitionArgs = append([]string(nil), rest...)
			code, help := validateAcquisitionVersionPlan(args[0], version, rest)
			validation.help = help
			return code
		}
		if version == "v1" {
			args = append([]string{args[0]}, rest...)
		}
		validation.args = append([]string(nil), args...)
		if args[0] == "slice" {
			_, err = parseSlice(args[1:])
		} else {
			validation.incoming, err = parseIncomingSyntax(args[1:])
		}
		if err != nil {
			validation.help = errors.Is(err, flag.ErrHelp)
			return 1
		}
		return 0
	})
	if validation.help {
		return validation, true, 0
	}
	return validation, code == 0, code
}

func captureProcessOutput(fn func() int) (int, string, string) {
	oldOut, oldErr := os.Stdout, os.Stderr
	outR, outW, outErr := os.Pipe()
	errR, errW, errErr := os.Pipe()
	if outErr != nil || errErr != nil {
		if outErr == nil {
			_ = outR.Close()
			_ = outW.Close()
		}
		if errErr == nil {
			_ = errR.Close()
			_ = errW.Close()
		}
		return fn(), "", ""
	}
	os.Stdout, os.Stderr = outW, errW
	var stdout, stderr bytes.Buffer
	var drained sync.WaitGroup
	drained.Add(2)
	go func() { defer drained.Done(); _, _ = stdout.ReadFrom(outR) }()
	go func() { defer drained.Done(); _, _ = stderr.ReadFrom(errR) }()
	code := fn()
	_ = outW.Close()
	_ = errW.Close()
	os.Stdout, os.Stderr = oldOut, oldErr
	drained.Wait()
	_ = outR.Close()
	_ = errR.Close()
	return code, stdout.String(), stderr.String()
}

func captureProcessStderr(fn func() int) (int, string) {
	old := os.Stderr
	r, w, err := os.Pipe()
	if err != nil {
		return fn(), ""
	}
	os.Stderr = w
	var captured bytes.Buffer
	var drained sync.WaitGroup
	drained.Add(1)
	go func() { defer drained.Done(); _, _ = captured.ReadFrom(r) }()
	code := fn()
	_ = w.Close()
	os.Stderr = old
	drained.Wait()
	_ = r.Close()
	return code, captured.String()
}

func runCore(args []string) int {
	return runCorePrepared(args, nil)
}

func runCorePrepared(args []string, validation *legacyInvocation) int {
	if len(args) == 1 && args[0] == "advanced" {
		fmt.Fprintln(os.Stdout, advancedUsage)
		return 0
	}
	if len(args) == 1 && args[0] == "legacy" {
		fmt.Fprintln(os.Stdout, `legacy compatibility operations (callable; removal UNSCHEDULED):
  lsp-trace slice --workspace PATH (--server COMMAND | --profile NAME [--config PATH]) (--from-file PATH... | --at PATH:LINE:COLUMN... | --seed-file PATH)
  lsp-trace incoming --workspace PATH (--server COMMAND | --profile NAME [--config PATH]) (--at PATH:LINE:COLUMN... | --seed-file PATH)

trace AVAILABLE for exact targets; census AVAILABLE for file census;
context AVAILABLE for bounded live analysis. These do not replace every legacy invocation.
See docs/cli-migration-diagnostics.md.`)
		return 0
	}
	if len(args) == 1 && (args[0] == "--help" || args[0] == "-h") {
		fmt.Fprintln(os.Stdout, usageText)
		return 0
	}
	if len(args) == 1 && (args[0] == "--version" || args[0] == "version") {
		fmt.Fprintln(os.Stdout, versionText())
		return 0
	}
	if len(args) == 1 && args[0] == "info" {
		return runInfo(os.Stdout, os.Stderr)
	}
	if len(args) > 1 && args[0] == "program-c" && args[1] == "compose" {
		return runProgramCCompose(args[2:], os.Stdin, os.Stdout, os.Stderr)
	}
	if len(args) > 1 && args[0] == "program-c" && args[1] == "leiden" {
		return runProgramCLeiden(args[2:], os.Stdin, os.Stdout, os.Stderr)
	}
	if len(args) > 1 && args[0] == "program-c" && args[1] == "instability" {
		return runProgramCInstability(args[2:], os.Stdin, os.Stdout, os.Stderr)
	}
	if len(args) > 0 && args[0] == "aggregate-communities" {
		return runAggregateCommunities(args[1:], os.Stdout, os.Stderr)
	}
	if validation != nil {
		args = validation.args
		if validation.acquisitionVersion != "" {
			return runAcquisitionVersion(args[0], validation.acquisitionVersion, validation.acquisitionArgs, os.Stdout, os.Stderr)
		}
	} else if len(args) > 0 && (args[0] == "slice" || args[0] == "incoming") {
		version, rest, err := acquisitionVersion(args[1:])
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		if version == "v2" || version == "v3" {
			return runAcquisitionVersion(args[0], version, rest, os.Stdout, os.Stderr)
		}
		if version == "v1" {
			args = append([]string{args[0]}, rest...)
		}
	}
	if len(args) > 0 && args[0] == "bounded-retained-analysis-v2" {
		return runBoundedAnalyticsV2(args[0], normativeanalytics.Analysis, args[1:], os.Stdin, os.Stdout, os.Stderr)
	}
	if len(args) > 0 && args[0] == "bounded-retained-metrics-v2" {
		return runBoundedAnalyticsV2(args[0], normativeanalytics.Metrics, args[1:], os.Stdin, os.Stdout, os.Stderr)
	}
	if len(args) > 0 && args[0] == "bounded-retained-ranking-v2" {
		return runBoundedAnalyticsV2(args[0], normativeanalytics.Ranking, args[1:], os.Stdin, os.Stdout, os.Stderr)
	}
	if len(args) > 0 && args[0] == "bounded-retained-ranking" {
		return runBoundedRanking(args[1:], os.Stdin, os.Stdout, os.Stderr)
	}
	if len(args) > 0 && args[0] == "bounded-retained-metrics" {
		return runBoundedMetrics(args[1:], os.Stdin, os.Stdout, os.Stderr)
	}
	if len(args) > 0 && args[0] == "bounded-retained-analysis" {
		return runBoundedAnalysis(args[1:], os.Stdin, os.Stdout, os.Stderr)
	}
	if len(args) > 0 && args[0] == "export-retained-calls" {
		return runRetainedCalls(args[1:], os.Stdin, os.Stdout, os.Stderr)
	}
	if len(args) > 0 && args[0] == "skill" {
		return runSkill(args[1:], os.Stdout, os.Stderr)
	}
	if len(args) > 0 && args[0] == "inspect" {
		return runInspect(args[1:], os.Stdout, os.Stderr)
	}
	if len(args) > 0 && args[0] == "render" {
		return runRender(args[1:], os.Stdout, os.Stderr)
	}
	if len(args) > 1 && args[0] == "verify" && args[1] == "passage" {
		return runVerifyPassage(args[2:], os.Stdout, os.Stderr)
	}
	if len(args) > 0 && args[0] == "verify" {
		return runVerify(args[1:], os.Stdout, os.Stderr)
	}
	if len(args) > 0 && args[0] == "custody" {
		return runCustody(args[1:], os.Stdout, os.Stderr)
	}
	if len(args) > 0 && args[0] == "execute" {
		return runExecution(args[1:], os.Stdin, os.Stdout, os.Stderr)
	}
	if len(args) > 1 && args[0] == "provider" && args[1] == "conformance" {
		return runProviderConformance(args[2:], os.Stdin, os.Stdout, os.Stderr)
	}
	if len(args) > 0 && args[0] == "filter" {
		return runFilter(args[1:], os.Stdout, os.Stderr)
	}
	if len(args) > 0 && args[0] == "schema" {
		return runSchema(args[1:], os.Stdout, os.Stderr)
	}
	if len(args) > 0 && args[0] == "validate" {
		return runValidate(args[1:], os.Stdin, os.Stdout, os.Stderr)
	}
	if len(args) > 0 && args[0] == "validate-private-request-diagnostics" {
		return runPrivateRequestDiagnosticValidation(args[1:], os.Stdout, os.Stderr)
	}
	if len(args) > 0 && args[0] == "trace" {
		return runTrace(args[1:], os.Stdout, os.Stderr)
	}
	if len(args) > 0 && args[0] == "context" {
		return runContext(args[1:], os.Stdout, os.Stderr)
	}
	if len(args) > 0 && args[0] == "context-delta" {
		return runContextDelta(args[1:], os.Stdout, os.Stderr)
	}
	if len(args) > 0 && args[0] == "context-churn" {
		return runContextChurn(args[1:], os.Stdout, os.Stderr)
	}
	if len(args) > 0 && args[0] == "context-churn-symbols" {
		return runContextChurnSymbols(args[1:], os.Stdout, os.Stderr)
	}
	if len(args) > 0 && args[0] == "experimental-handoff" {
		ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
		defer cancel()
		return runExperimentalHandoff(ctx, args[1:], os.Stdin, os.Stdout, os.Stderr)
	}
	if len(args) > 0 && args[0] == "census" {
		return runCensus(args[1:], os.Stdout, os.Stderr)
	}
	if len(args) > 0 && args[0] == "slice" {
		return runSlice(args[1:])
	}
	if len(args) == 0 || args[0] != "incoming" {
		fmt.Fprintln(os.Stderr, usageText)
		return 1
	}
	var cfg config
	var err error
	if validation != nil && validation.incoming != nil {
		cfg, err = finishIncomingParse(validation.incoming)
	} else {
		cfg, err = parse(args[1:])
	}
	if err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	defer cancel()
	if cfg.timeout > 0 {
		ctx, cancel = context.WithTimeout(ctx, cfg.timeout)
		defer cancel()
	}
	result, code := execute(ctx, cfg)
	if cfg.traceLSP != "" {
		if transcript, readErr := os.ReadFile(cfg.traceLSP); readErr == nil {
			sum := sha256.Sum256(transcript)
			result.Invocation.Trace.ContentSHA256 = fmt.Sprintf("sha256:%x", sum[:])
		}
	}
	if errors.Is(ctx.Err(), context.Canceled) {
		code = 130
	}
	for _, diagnostic := range result.Diagnostics {
		fmt.Fprintf(os.Stderr, "%s: %s\n", diagnostic.Phase, diagnostic.Message)
	}
	data, err := marshalResult(result, cfg.pretty)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	if cfg.output == "" {
		if _, err := os.Stdout.Write(data); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		if code == 2 {
			writeStructuredIncompleteStatus(os.Stderr, false)
		}
		return code
	}
	publish := publishArtifact
	if result.SchemaVersion == graph.SchemaVersionV3 || result.SchemaVersion == graph.SchemaVersionV5 {
		publish = publishBundle
	}
	if err := publish(cfg.output, data); err != nil {
		_, _ = os.Stdout.Write(data)
		recordPath, retainErr := retainPublicationFailure(cfg.output, data, err)
		if retainErr != nil {
			fmt.Fprintf(os.Stderr, "publish failure evidence: %v\n", retainErr)
		} else {
			fmt.Fprintf(os.Stderr, "publish failure evidence: %s\n", recordPath)
		}
		fmt.Fprintf(os.Stderr, "publish: %v\n", err)
		return 1
	}
	if code == 2 {
		writeStructuredIncompleteStatus(os.Stderr, true)
	}
	return code
}

func runSkill(args []string, stdout, stderr io.Writer) int {
	const usage = "usage: lsp-trace skill get [(lsp-trace|lsp-trace-feature-inventory) DESTINATION]"
	if len(args) == 1 && args[0] == "get" {
		if _, err := io.WriteString(stdout, embeddedSkill); err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
		return 0
	}
	if len(args) != 3 || args[0] != "get" {
		fmt.Fprintln(stderr, usage)
		return 1
	}
	files, err := embeddedSkillFiles(args[1])
	if err == nil {
		err = materializeSkill(args[2], files)
	}
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	return 0
}

func embeddedSkillFiles(name string) (map[string][]byte, error) {
	files := make(map[string][]byte)
	add := func(source, destination string) error {
		data, err := embeddedSkills.ReadFile(source)
		if err != nil {
			return err
		}
		files[destination] = data
		return nil
	}
	switch name {
	case "lsp-trace":
		if err := add("SKILL.md", "SKILL.md"); err != nil {
			return nil, err
		}
		err := fs.WalkDir(embeddedSkills, "references", func(path string, entry fs.DirEntry, err error) error {
			if err != nil || entry.IsDir() {
				return err
			}
			return add(path, path)
		})
		return files, err
	case "lsp-trace-feature-inventory":
		const root = "embedded-skills/lsp-trace-feature-inventory"
		err := fs.WalkDir(embeddedSkills, root, func(path string, entry fs.DirEntry, err error) error {
			if err != nil || entry.IsDir() {
				return err
			}
			relative, err := filepath.Rel(root, path)
			if err != nil {
				return err
			}
			return add(path, filepath.ToSlash(relative))
		})
		return files, err
	default:
		return nil, fmt.Errorf("unknown skill %q", name)
	}
}

func materializeSkill(destination string, files map[string][]byte) (err error) {
	if destination == "" || destination != filepath.Clean(destination) {
		return errors.New("unsafe skill destination")
	}
	absolute, err := filepath.Abs(destination)
	if err != nil {
		return err
	}
	if absolute == filepath.Clean(string(filepath.Separator)) {
		return errors.New("unsafe skill destination")
	}
	parent, final := filepath.Split(absolute)
	parent = filepath.Clean(parent)
	if !validSkillComponent(final) {
		return errors.New("unsafe skill destination basename")
	}
	for relative := range files {
		if !validEmbeddedSkillPath(relative) {
			return fmt.Errorf("unsafe embedded skill path %q", relative)
		}
	}

	parentHandle, err := os.Open(parent)
	if err != nil {
		return fmt.Errorf("skill destination parent: %w", err)
	}
	defer parentHandle.Close()
	root, err := os.OpenRoot(parent)
	if err != nil {
		return fmt.Errorf("skill destination parent: %w", err)
	}
	defer root.Close()
	parentInfo, err := parentHandle.Stat()
	if err != nil {
		return fmt.Errorf("skill destination parent: %w", err)
	}
	rootInfo, err := root.Stat(".")
	if err != nil || !os.SameFile(parentInfo, rootInfo) {
		return errors.New("skill destination parent changed while opening")
	}
	if _, err := root.Lstat(final); err == nil {
		return errors.New("skill destination already exists")
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}

	staging, err := createSkillStaging(root, final)
	if err != nil {
		return err
	}
	defer func() {
		// Before publication, staging still names the private container we created.
		// At the publication hook boundary an adversary may move that entry and
		// substitute another. Relinquishing pathname cleanup ownership at that
		// boundary is safer than deleting an entry whose identity is no longer
		// atomically knowable.
		if staging != "" {
			_ = root.RemoveAll(staging)
		}
	}()
	const payload = "payload"
	if err := root.Mkdir(staging+"/"+payload, 0o700); err != nil {
		return err
	}

	paths := make([]string, 0, len(files))
	for relative := range files {
		paths = append(paths, relative)
	}
	sort.Strings(paths)
	for _, relative := range paths {
		rootPath := staging + "/" + payload + "/" + relative
		if err := root.MkdirAll(filepath.ToSlash(filepath.Dir(rootPath)), 0o700); err != nil {
			return err
		}
		file, openErr := root.OpenFile(rootPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if openErr != nil {
			return openErr
		}
		_, writeErr := file.Write(files[relative])
		closeErr := file.Close()
		if writeErr != nil {
			return writeErr
		}
		if closeErr != nil {
			return closeErr
		}
	}
	if _, err := root.Lstat(final); err == nil {
		return errors.New("skill destination already exists")
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	containerHandle, err := root.Open(staging)
	if err != nil {
		return err
	}
	defer containerHandle.Close()
	if err := afterSkillContainerPinned(containerHandle, staging); err != nil {
		return err
	}
	payloadHandle, err := openSkillPayloadDirectory(containerHandle, payload, filepath.Join(parent, staging, payload))
	if err != nil {
		return err
	}
	defer payloadHandle.Close()
	container := staging
	staging = ""
	return publishStagedSkill(parentHandle, containerHandle, payloadHandle, container, payload, final)
}

func validSkillComponent(name string) bool {
	return name != "" && name != "." && name != ".." && name == filepath.Base(name) && name == filepath.Clean(name)
}

func validEmbeddedSkillPath(name string) bool {
	if name == "" || name == "." || !fs.ValidPath(name) {
		return false
	}
	for _, component := range strings.Split(name, "/") {
		if component == "" || component == "." || component == ".." || !validSkillComponent(filepath.FromSlash(component)) {
			return false
		}
	}
	return true
}

func createSkillStaging(root *os.Root, final string) (string, error) {
	for range 100 {
		var random [16]byte
		if _, err := io.ReadFull(rand.Reader, random[:]); err != nil {
			return "", err
		}
		name := fmt.Sprintf(".%s.tmp-%x", final, random[:])
		if err := root.Mkdir(name, 0o700); err == nil {
			return name, nil
		} else if !errors.Is(err, os.ErrExist) {
			return "", err
		}
	}
	return "", errors.New("could not create unique skill staging directory")
}

type incomingSyntax struct {
	config   config
	profiles profileFlags
	explicit cliServerFields
}

func parse(args []string) (config, error) {
	parsed, err := parseIncomingSyntax(args)
	if err != nil {
		return config{}, err
	}
	return finishIncomingParse(parsed)
}

func parseIncomingSyntax(args []string) (*incomingSyntax, error) {
	var c config
	var profiles profileFlags
	fs := flag.NewFlagSet("incoming", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	for _, arg := range args {
		if arg == "--help" || arg == "-h" {
			fs.SetOutput(os.Stdout)
			break
		}
	}
	fs.StringVar(&c.workspace, "workspace", "", "workspace path")
	fs.StringVar(&profiles.ConfigPath, "config", "", "profile config path (replaces default discovery)")
	fs.StringVar(&profiles.Name, "profile", "", "named server profile")
	fs.StringVar(&c.command, "server", "", "language server command")
	fs.Var(&c.args, "server-arg", "repeatable server argument")
	fs.Var(&c.env, "server-env", "repeatable KEY=VALUE")
	fs.Var(&c.ats, "at", "repeatable PATH:LINE:COLUMN")
	fs.StringVar(&c.seedFile, "seed-file", "", "JSON file containing labeled seeds")
	fs.StringVar(&c.languageID, "language-id", "", "document language id")
	fs.IntVar(&c.maxDepth, "max-depth", 100, "maximum traversal depth; 0 unlimited")
	fs.IntVar(&c.maxNodes, "max-nodes", 10000, "maximum nodes; 0 unlimited")
	fs.DurationVar(&c.timeout, "timeout", 5*time.Minute, "global timeout; 0 unlimited")
	fs.DurationVar(&c.requestTimeout, "request-timeout", 30*time.Second, "request timeout")
	fs.IntVar(&c.concurrency, "concurrency", 1, "concurrent requests (MVP requires 1)")
	fs.StringVar(&c.output, "output", "", "output file")
	fs.StringVar(&c.schema, "schema", "v3", "output schema: v1, v2, or v3")
	fs.BoolVar(&c.pretty, "pretty", false, "pretty JSON")
	fs.BoolVar(&c.topmostSiblings, "expand-topmost-siblings", false, "include top-level document symbols as sibling candidates")
	fs.BoolVar(&c.expandDispatchFamily, "expand-dispatch-family", false, "include implementation-family relationships")
	fs.StringVar(&c.logLevel, "log-level", "warn", "error, warn, info, or debug")
	fs.StringVar(&c.traceLSP, "trace-lsp", "", "write JSON-RPC transcript as JSON Lines")
	fs.StringVar(&c.provenanceInvocationID, "provenance-invocation-id", "", "caller-supplied invocation identifier")
	fs.StringVar(&c.provenanceCaller, "provenance-caller", "", "caller-supplied caller identity")
	fs.StringVar(&c.provenanceSource, "provenance-source", "", "caller-supplied invocation source")
	fs.StringVar(&c.provenanceSourceRevision, "provenance-source-revision", "", "caller-supplied source revision")
	fs.StringVar(&c.provenanceServerVersion, "provenance-server-version", "", "caller-supplied server version")
	fs.StringVar(&c.provenanceTimestamp, "provenance-timestamp", "", "caller-supplied timestamp")
	fs.StringVar(&c.provenanceToolVersion, "provenance-tool-version", "", "caller-supplied lsp-trace version")
	if err := fs.Parse(args); err != nil {
		return nil, err
	}
	if fs.NArg() != 0 {
		return nil, fmt.Errorf("unexpected positional arguments: %s", strings.Join(fs.Args(), " "))
	}
	if profiles.ConfigPath != "" && profiles.Name == "" {
		return nil, errors.New("--config requires --profile")
	}
	if c.workspace == "" {
		return nil, errors.New("--workspace and --server are required")
	}
	if c.maxDepth < 0 || c.maxNodes < 0 || c.timeout < 0 || c.requestTimeout < 0 {
		return nil, errors.New("limits and timeouts must be non-negative")
	}
	if c.requestTimeout == 0 {
		return nil, errors.New("--request-timeout must be greater than zero")
	}
	if c.schema != "v1" && c.schema != "v2" && c.schema != "v3" {
		return nil, errors.New("--schema must be v1, v2, or v3")
	}
	if c.concurrency != 1 {
		return nil, errors.New("--concurrency must be 1 in the sequential MVP")
	}
	switch c.logLevel {
	case "error", "warn", "info", "debug":
	default:
		return nil, fmt.Errorf("invalid --log-level %q: want error, warn, info, or debug", c.logLevel)
	}
	if err := validateIncomingEnvironment(c.env); err != nil {
		return nil, err
	}
	if c.seedFile == "" && len(c.ats) == 0 {
		return nil, errors.New("at least one seed is required via --at or --seed-file")
	}
	for i, at := range c.ats {
		if _, _, _, err := parseAt(at); err != nil {
			return nil, fmt.Errorf("seed %q: %w", fmt.Sprintf("seed-%d", i+1), err)
		}
	}
	return &incomingSyntax{config: c, profiles: profiles, explicit: explicitServerFields(fs)}, nil
}

func finishIncomingParse(parsed *incomingSyntax) (config, error) {
	c := parsed.config
	if err := applyIncomingProfile(&c, parsed.profiles, parsed.explicit); err != nil {
		return c, err
	}
	if c.command == "" {
		return c, errors.New("--workspace and --server are required")
	}
	if err := loadSeeds(&c); err != nil {
		return c, err
	}
	if err := validateIncomingEnvironment(c.env); err != nil {
		return c, err
	}
	return c, nil
}

func validateIncomingEnvironment(environment []string) error {
	environmentNames := make(map[string]struct{}, len(environment))
	for _, e := range environment {
		k, _, ok := strings.Cut(e, "=")
		if !ok || k == "" {
			return fmt.Errorf("invalid --server-env %q", e)
		}
		if _, duplicate := environmentNames[k]; duplicate {
			return fmt.Errorf("duplicate --server-env name %q", k)
		}
		environmentNames[k] = struct{}{}
	}
	return nil
}

func loadSeeds(c *config) error {
	var seeds []seedSpec
	if c.seedFile != "" {
		f, err := os.Open(c.seedFile)
		if err != nil {
			return fmt.Errorf("read --seed-file: %w", err)
		}
		defer f.Close()
		var payload struct {
			Seeds []seedSpec `json:"seeds"`
		}
		decoder := json.NewDecoder(f)
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&payload); err != nil {
			return fmt.Errorf("invalid --seed-file: %w", err)
		}
		seeds = append(seeds, payload.Seeds...)
	}
	for i, at := range c.ats {
		seeds = append(seeds, seedSpec{Label: fmt.Sprintf("seed-%d", i+1), At: at})
	}
	if len(seeds) == 0 && c.at != "" {
		seeds = append(seeds, seedSpec{Label: "seed-1", At: c.at})
	}
	if len(seeds) == 0 {
		return errors.New("at least one seed is required via --at or --seed-file")
	}
	labels := map[string]struct{}{}
	for _, seed := range seeds {
		if !validSeedLabel(seed.Label) {
			return fmt.Errorf("invalid seed label %q", seed.Label)
		}
		if _, exists := labels[seed.Label]; exists {
			return fmt.Errorf("duplicate seed label %q", seed.Label)
		}
		labels[seed.Label] = struct{}{}
		if _, _, _, err := parseAt(seed.At); err != nil {
			return fmt.Errorf("seed %q: %w", seed.Label, err)
		}
	}
	c.seeds = seeds
	c.at = seeds[0].At
	return nil
}

func validSeedLabel(label string) bool {
	if label == "" {
		return false
	}
	for i, r := range label {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (i > 0 && r >= '0' && r <= '9') || (i > 0 && (r == '-' || r == '_' || r == '.')) {
			continue
		}
		return false
	}
	return true
}

func parseAt(s string) (string, int, int, error) {
	last := strings.LastIndex(s, ":")
	if last < 0 {
		return "", 0, 0, fmt.Errorf("invalid --at %q", s)
	}
	prev := strings.LastIndex(s[:last], ":")
	if prev < 0 {
		return "", 0, 0, fmt.Errorf("invalid --at %q", s)
	}
	line, err := strconv.Atoi(s[prev+1 : last])
	if err != nil || line < 1 {
		return "", 0, 0, fmt.Errorf("invalid line in --at %q", s)
	}
	col, err := strconv.Atoi(s[last+1:])
	if err != nil || col < 1 {
		return "", 0, 0, fmt.Errorf("invalid column in --at %q", s)
	}
	path := s[:prev]
	if path == "" {
		return "", 0, 0, fmt.Errorf("invalid path in --at %q", s)
	}
	return path, line, col, nil
}

type requestTimeoutClient struct {
	parent  context.Context
	timeout time.Duration
	client  *lsp.Client
}

func (c requestTimeoutClient) callContext() (context.Context, context.CancelFunc) {
	return context.WithTimeout(c.parent, c.timeout)
}

func (c requestTimeoutClient) PrepareCallHierarchy(_ context.Context, params lsp.PrepareCallHierarchyParams) ([]lsp.CallHierarchyItem, error) {
	ctx, cancel := c.callContext()
	defer cancel()
	return c.client.PrepareCallHierarchy(ctx, params)
}

func (c requestTimeoutClient) IncomingCalls(_ context.Context, item lsp.CallHierarchyItem) ([]lsp.CallHierarchyIncomingCall, bool, error) {
	ctx, cancel := c.callContext()
	defer cancel()
	return c.client.IncomingCalls(ctx, item)
}

func (c requestTimeoutClient) OutgoingCalls(_ context.Context, item lsp.CallHierarchyItem) ([]lsp.CallHierarchyOutgoingCall, bool, error) {
	ctx, cancel := c.callContext()
	defer cancel()
	return c.client.OutgoingCalls(ctx, item)
}

func (c requestTimeoutClient) SupportsTypeHierarchy() bool {
	return c.client.SupportsTypeHierarchy()
}

func (c requestTimeoutClient) PrepareTypeHierarchy(_ context.Context, params lsp.PrepareTypeHierarchyParams) ([]lsp.TypeHierarchyItem, error) {
	ctx, cancel := c.callContext()
	defer cancel()
	return c.client.PrepareTypeHierarchy(ctx, params)
}

func (c requestTimeoutClient) Subtypes(_ context.Context, item lsp.TypeHierarchyItem) ([]lsp.TypeHierarchyItem, error) {
	ctx, cancel := c.callContext()
	defer cancel()
	return c.client.Subtypes(ctx, item)
}

func (c requestTimeoutClient) SupportsDocumentSymbols() bool {
	return c.client.SupportsDocumentSymbols()
}

func (c requestTimeoutClient) DocumentSymbols(_ context.Context, params lsp.DocumentSymbolParams) ([]lsp.DocumentSymbol, error) {
	ctx, cancel := c.callContext()
	defer cancel()
	return c.client.DocumentSymbols(ctx, params)
}

func resolveDispatchRelationships(ctx context.Context, client dispatch.Client, params lsp.PrepareTypeHierarchyParams, seedLabel string) ([]graph.DispatchRelationship, []graph.Diagnostic) {
	family := dispatch.Resolve(ctx, client, params)
	relationships := make([]graph.DispatchRelationship, 0, len(family.Associations))
	for _, association := range family.Associations {
		relationships = append(relationships, graph.DispatchRelationship{SeedLabel: seedLabel, Interface: dispatchNode(association.Interface), Implementation: dispatchNode(association.Implementation)})
	}
	diagnostics := make([]graph.Diagnostic, 0, len(family.Failures))
	for _, failure := range family.Failures {
		diagnostics = append(diagnostics, graph.Diagnostic{Phase: "dispatch", Method: "typeHierarchy/subtypes", Message: failure.Message})
	}
	return relationships, diagnostics
}

func dispatchNode(item lsp.TypeHierarchyItem) graph.Node {
	return graph.NewNode(graph.Item{
		Name: item.Name, Kind: item.Kind, Detail: item.Detail, URI: item.URI,
		Range:          graph.Range{Start: graph.Position{Line: item.Range.Start.Line, Character: item.Range.Start.Character}, End: graph.Position{Line: item.Range.End.Line, Character: item.Range.End.Character}},
		SelectionRange: graph.Range{Start: graph.Position{Line: item.SelectionRange.Start.Line, Character: item.SelectionRange.Start.Character}, End: graph.Position{Line: item.SelectionRange.End.Line, Character: item.SelectionRange.End.Character}},
		Data:           item.Data,
	})
}

func execute(ctx context.Context, c config) (out graph.Result, code int) {
	unknownIfEmpty := func(value string) string {
		if value == "" {
			return graph.Unknown
		}
		return value
	}
	provenance := graph.InvocationProvenance{
		InvocationID:   unknownIfEmpty(c.provenanceInvocationID),
		Caller:         unknownIfEmpty(c.provenanceCaller),
		Source:         unknownIfEmpty(c.provenanceSource),
		SourceRevision: unknownIfEmpty(c.provenanceSourceRevision),
		ServerVersion:  unknownIfEmpty(c.provenanceServerVersion),
		Timestamp:      unknownIfEmpty(c.provenanceTimestamp),
	}
	tool := graph.ToolIdentity{Name: "lsp-trace", Version: unknownIfEmpty(c.provenanceToolVersion)}
	schemaVersion := map[string]string{"v1": graph.SchemaVersionV1, "v2": graph.SchemaVersionV2, "v3": graph.SchemaVersionV3}[c.schema]
	if schemaVersion == "" {
		schemaVersion = graph.SchemaVersionV3
	}
	if c.topmostSiblings {
		schemaVersion = graph.SchemaVersionV5
	}
	type resolvedSeed struct {
		spec              seedSpec
		path, uri, source string
		line, column      int
	}
	if len(c.seeds) == 0 {
		if err := loadSeeds(&c); err != nil {
			base := graph.Result{SchemaVersion: schemaVersion, Tool: tool, Invocation: graph.Invocation{Provenance: provenance}, Summary: graph.Summary{Complete: false}}
			base.Diagnostics = append(base.Diagnostics, graph.Diagnostic{Phase: "invocation", Message: err.Error()})
			return base, 1
		}
	}
	base := graph.Result{SchemaVersion: schemaVersion, Tool: tool, Invocation: graph.Invocation{Provenance: provenance}, Summary: graph.Summary{Complete: true}}
	parts := make([]graph.Result, 0, len(c.seeds))
	resolved := make([]resolvedSeed, 0, len(c.seeds))
	workspaceURI := ""
	for _, seed := range c.seeds {
		path, line, col, err := parseAt(seed.At)
		requested := graph.Target{Line: line, Column: col}
		failure := func(phase string, err error) {
			part := graph.Result{SchemaVersion: schemaVersion, Summary: graph.Summary{Complete: false}, Seeds: []graph.SeedResult{{Label: seed.Label, Requested: requested, Failure: &graph.SeedFailure{Phase: phase, Message: err.Error()}}}}
			part.Diagnostics = append(part.Diagnostics, graph.Diagnostic{Phase: phase, Message: err.Error()})
			parts = append(parts, part)
		}
		if err != nil {
			failure("invocation", err)
			continue
		}
		wsURI, targetURI, resolvedPath, err := source.ResolveTarget(c.workspace, path)
		requested.URI = targetURI
		if err != nil {
			failure("source", err)
			continue
		}
		text, err := os.ReadFile(resolvedPath)
		if err != nil {
			failure("source", err)
			continue
		}
		if workspaceURI == "" {
			workspaceURI = wsURI
		}
		resolved = append(resolved, resolvedSeed{spec: seed, path: path, uri: targetURI, source: string(text), line: line, column: col})
	}
	limits := graph.Limits{MaxDepth: c.maxDepth, MaxNodes: c.maxNodes, TimeoutMS: c.timeout.Milliseconds()}
	env := map[string]string{}
	for _, declaration := range c.env {
		k, v, _ := strings.Cut(declaration, "=")
		env[k] = v
	}
	resolvedByLabel := map[string]resolvedSeed{}
	for _, s := range resolved {
		resolvedByLabel[s.spec.Label] = s
	}
	seeds := make([]graph.InvocationSeed, 0, len(c.seeds))
	for _, spec := range c.seeds {
		path, _, _, _ := parseAt(spec.At)
		languageID := c.languageID
		if languageID == "" {
			languageID = source.LanguageID(path)
		}
		item := graph.InvocationSeed{Label: spec.Label, At: spec.At, LanguageID: languageID}
		if rs, ok := resolvedByLabel[spec.Label]; ok {
			sum := sha256.Sum256([]byte(rs.source))
			item.ResolvedURI = rs.uri
			item.ContentSHA256 = fmt.Sprintf("sha256:%x", sum[:])
		}
		seeds = append(seeds, item)
	}
	outputMode := "stdout"
	if c.output != "" {
		outputMode = "file"
	}
	effectiveLanguageID := c.languageID
	if effectiveLanguageID == "" && len(seeds) > 0 {
		effectiveLanguageID = seeds[0].LanguageID
	}
	workingDirectory, _ := os.Getwd()
	effectiveEnvironment := effectiveEnvironmentNames(os.Environ(), c.env)
	base.Invocation = graph.Invocation{WorkspaceURI: workspaceURI, WorkingDirectory: workingDirectory, EffectiveEnvironment: effectiveEnvironment, Server: graph.ServerInvocation{Command: c.command, Arguments: c.args, Environment: recordedServerEnvironment(env)}, Limits: limits, RequestTimeoutMS: c.requestTimeout.Milliseconds(), Concurrency: c.concurrency, LanguageID: effectiveLanguageID, Expansion: graph.ExpansionConfig{TopmostSiblings: c.topmostSiblings, DispatchFamily: c.expandDispatchFamily}, Trace: graph.TraceConfig{Enabled: c.traceLSP != "", Path: c.traceLSP}, OutputMode: outputMode, OutputPath: c.output, Seeds: seeds, Provenance: provenance}
	if len(resolved) > 0 {
		first := resolved[0]
		base.Invocation.WorkspaceURI = workspaceURI
		base.Invocation.Target = graph.Target{URI: first.uri, Line: first.line, Column: first.column}
	}
	if len(resolved) == 0 {
		result := graph.MergeResults(parts...)
		result.SchemaVersion = schemaVersion
		result.Invocation = base.Invocation
		result.Tool = base.Tool
		return result, 2
	}
	earlyFailure := func(phase string, err error) graph.Result {
		global := graph.Result{SchemaVersion: schemaVersion, Summary: graph.Summary{Complete: false}}
		global.Diagnostics = append(global.Diagnostics, graph.Diagnostic{Phase: phase, Message: err.Error()})
		for _, seed := range resolved {
			global.Seeds = append(global.Seeds, graph.SeedResult{
				Label: seed.spec.Label, Requested: graph.Target{URI: seed.uri, Line: seed.line, Column: seed.column},
				Failure: &graph.SeedFailure{Phase: phase, Message: err.Error()},
			})
		}
		resultParts := append(append([]graph.Result(nil), parts...), global)
		result := graph.MergeResults(resultParts...)
		result.SchemaVersion = schemaVersion
		result.Invocation = base.Invocation
		result.Tool = base.Tool
		result.Capabilities = base.Capabilities
		result.CapabilityQuality.Advertised = base.CapabilityQuality.Advertised
		return result
	}
	var err error
	var traceFile *os.File
	var trace jsonrpc.TraceFunc
	if c.traceLSP != "" {
		traceFile, err = os.OpenFile(c.traceLSP, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0600)
		if err != nil {
			return earlyFailure("trace", err), 1
		}
		defer traceFile.Close()
		encoder := json.NewEncoder(traceFile)
		trace = func(event jsonrpc.TraceEvent) {
			_ = encoder.Encode(event)
		}
	}
	proc, err := server.Start(ctx, c.command, c.args, c.env)
	if err != nil {
		return earlyFailure("spawn", err), 1
	}
	conn := jsonrpc.NewWithTrace(proc.Stdout, proc.Stdin, trace)
	defer func() {
		_ = stopServerTransport(proc, conn, 2*time.Second)
		captured := proc.Stderr()
		if c.logLevel == "debug" && captured != "" {
			fmt.Fprint(os.Stderr, captured)
		}
		if captured != "" && !out.Summary.Complete {
			out.Diagnostics = append(out.Diagnostics, graph.Diagnostic{Phase: "server-stderr", Message: captured})
			out.Canonicalize()
		}
	}()
	client := lsp.NewClient(conn)
	req := func() (context.Context, context.CancelFunc) {
		if c.requestTimeout == 0 {
			return context.WithCancel(ctx)
		}
		return context.WithTimeout(ctx, c.requestTimeout)
	}
	rctx, done := req()
	err = client.Initialize(rctx, workspaceURI)
	done()
	if err != nil {
		result := earlyFailure("initialize", err)
		for i := range result.Diagnostics {
			if result.Diagnostics[i].Phase == "initialize" && result.Diagnostics[i].Message == err.Error() {
				result.Diagnostics[i].Method = "initialize"
			}
		}
		if errors.Is(err, context.DeadlineExceeded) {
			return result, 2
		}
		return result, 1
	}
	base.Capabilities.CallHierarchyProvider = client.SupportsCallHierarchy()
	base.CapabilityQuality.Advertised = base.Capabilities.CallHierarchyProvider
	base.CapabilityQuality.CrossModuleEdges = graph.Unknown
	// Capability advertisement is descriptive, not an operational gate. Some
	// servers successfully implement prepare and traversal without advertising
	// callHierarchyProvider; exact requests remain the only source of CALLS.
	opened := map[string]struct{}{}
	openFailed := map[string]error{}
	for _, seed := range resolved {
		if _, ok := opened[seed.uri]; ok {
			continue
		}
		if failure, ok := openFailed[seed.uri]; ok {
			part := graph.Result{SchemaVersion: schemaVersion, Summary: graph.Summary{Complete: false}, Seeds: []graph.SeedResult{{Label: seed.spec.Label, Requested: graph.Target{URI: seed.uri, Line: seed.line, Column: seed.column}, Failure: &graph.SeedFailure{Phase: "didOpen", Message: failure.Error()}}}}
			part.Diagnostics = append(part.Diagnostics, graph.Diagnostic{Phase: "didOpen", Message: failure.Error()})
			parts = append(parts, part)
			continue
		}
		lang := c.languageID
		if lang == "" {
			lang = source.LanguageID(seed.path)
		}
		if err = client.DidOpen(seed.uri, lang, seed.source); err != nil {
			part := graph.Result{SchemaVersion: schemaVersion, Summary: graph.Summary{Complete: false}, Seeds: []graph.SeedResult{{Label: seed.spec.Label, Requested: graph.Target{URI: seed.uri, Line: seed.line, Column: seed.column}, Failure: &graph.SeedFailure{Phase: "didOpen", Message: err.Error()}}}}
			part.Diagnostics = append(part.Diagnostics, graph.Diagnostic{Phase: "didOpen", Message: err.Error()})
			parts = append(parts, part)
			openFailed[seed.uri] = err
			continue
		}
		opened[seed.uri] = struct{}{}
	}
	timedClient := requestTimeoutClient{parent: ctx, timeout: c.requestTimeout, client: client}
	for _, seed := range resolved {
		if _, ok := opened[seed.uri]; !ok {
			continue
		}
		params := lsp.PrepareCallHierarchyParams{TextDocument: lsp.TextDocumentIdentifier{URI: seed.uri}, Position: lsp.Position{Line: uint32(seed.line - 1), Character: uint32(seed.column - 1)}}
		sourceSum := sha256.Sum256([]byte(seed.source))
		siblingEvidence := traverse.SiblingEvidence{
			SeedURI: seed.uri, SeedLabel: seed.spec.Label,
			SeedIdentity: provenance.InvocationID + ":" + seed.spec.Label + ":" + seed.spec.At,
			SourceDigest: fmt.Sprintf("sha256:%x", sourceSum[:]),
			ProviderRef:  fmt.Sprintf("command=%s;server_version=%s;invocation=%s", c.command, provenance.ServerVersion, provenance.InvocationID),
			Revision:     provenance.SourceRevision, Custody: "CALLER_ASSERTED",
		}
		part := traverse.Incoming(ctx, timedClient, params, traverse.Options{MaxDepth: c.maxDepth, MaxNodes: c.maxNodes, SchemaVersion: schemaVersion, IncludeTopmostSiblings: c.topmostSiblings, SiblingEvidence: siblingEvidence})
		part.SchemaVersion = schemaVersion
		if c.expandDispatchFamily {
			relationships, diagnostics := resolveDispatchRelationships(ctx, timedClient, params, seed.spec.Label)
			part.DispatchRelationships = append(part.DispatchRelationships, relationships...)
			part.Diagnostics = append(part.Diagnostics, diagnostics...)
		}
		part.Canonicalize()
		seedResult := graph.SeedResult{Label: seed.spec.Label, Requested: graph.Target{URI: seed.uri, Line: seed.line, Column: seed.column}, PreparedTargetIDs: append([]string(nil), part.Targets...), ReachedEdges: append([]graph.Edge(nil), part.Edges...)}
		if schemaVersion == graph.SchemaVersionV3 || schemaVersion == graph.SchemaVersionV5 {
			for _, edge := range part.Edges {
				seedResult.ReachedRelationIDs = append(seedResult.ReachedRelationIDs, edge.RelationID)
			}
		}
		for _, node := range part.Nodes {
			seedResult.ReachedNodeIDs = append(seedResult.ReachedNodeIDs, node.ID)
		}
		if !part.Summary.Complete {
			phase, message := "traverse", "seed traversal incomplete"
			if len(part.Diagnostics) > 0 {
				phase, message = part.Diagnostics[0].Phase, part.Diagnostics[0].Message
			}
			seedResult.Failure = &graph.SeedFailure{Phase: phase, Message: message}
		}
		part.Seeds = []graph.SeedResult{seedResult}
		part.Capabilities = base.Capabilities
		part.CapabilityQuality.Advertised = base.CapabilityQuality.Advertised
		parts = append(parts, part)
	}
	result := graph.MergeResults(parts...)
	result.SchemaVersion = schemaVersion
	result.Invocation = base.Invocation
	result.Tool = base.Tool
	result.Capabilities = base.Capabilities
	result.CapabilityQuality.Advertised = base.CapabilityQuality.Advertised
	shutdownCtx, cancel := context.WithTimeout(ctx, c.requestTimeout)
	if err = client.Shutdown(shutdownCtx); err != nil {
		result.Diagnostics = append(result.Diagnostics, graph.Diagnostic{Phase: "shutdown", Message: err.Error()})
		result.Summary.Complete = false
	}
	cancel()
	result.Canonicalize()
	if result.Summary.Complete {
		return result, 0
	}
	return result, 2
}
