package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"lsp-trace/internal/censusacquisition"
	"lsp-trace/internal/censuscontinuation"
	"lsp-trace/internal/censusenumerationprojection"
	"lsp-trace/internal/censuspreflight"
	"lsp-trace/internal/censusrequest"
	"lsp-trace/internal/censusresult"
	"lsp-trace/internal/continuationhost"
	"lsp-trace/internal/managedprocess"
	"lsp-trace/internal/publication"
	"lsp-trace/internal/source"
	"lsp-trace/sessionruntime"
)

const censusInvocationUsage = "lsp-trace census SCOPE DIRECTORY [runtime options]"
const censusUsage = "usage: lsp-trace census SCOPE DIRECTORY [--profile NAME | --server COMMAND] [--config TOML] [--source PATH ...] [--include PATTERN ...] [--exclude PATTERN ...] [--prune-dir DIR ...] [--down-depth N] [--up-depth N] [--server-arg VALUE ...] [--machine]\nSCOPE is the workspace directory, with source . by default; no repository-root or provider guessing. DIRECTORY must not exist and its parent must exist. The common source-reference owner creates inventory.json there and retains provider evidence in the existing ordinary global artifact_store. No preparation.json, native-carrier conversion, backend selector or public source-start/retained-start is used.\nShared TOML: default_profile selects a named profile; explicit runtime selection overrides it. Provider config is merged with SCOPE/.lsp-trace.toml field by field; --config replaces provider configuration only. artifact_store remains exclusively in normal user TOML: absolute, existing directory; no workspace override, hidden default or root creation.\nThe source owner processes the full selected scope with internal resolution groups in the same coordinator. No timeout/request-timeout, node or batch-target quota option is accepted by canonical census. Caller cancellation and actual failures remain. This is provider result-payload/reference evidence, not native wire-frame evidence. TRACE remains a distinct query path; this does not claim product-wide quota removal.\nContinue: lsp-trace inventory read DIRECTORY, then use the returned Run and exact task IDs/revisions/evidence/kind for assignment/respond/submit. The common owner saves state before acquisition and records ready, failed or canceled after cleanup. Read existing state; never overwrite or automatically reacquire. Keep inventory.json and the global evidence; moving only the directory is not portable. No crash-resume guarantee.\nProvider-free scope inspection: census --workspace SCOPE --enumeration-preflight --machine [--source PATH ...] [--include PATTERN ...] [--exclude PATTERN ...] [--prune-dir DIR ...]. That separate preflight retains its existing bounds.\nLegacy durable commands, source-start, retained-start, preparation-start, snapshot-file operands and separate artifact-root selectors remain unsupported."

type censusRunnerDependencies struct {
	environ                  func() []string
	openRoot                 func(string) (*publication.Root, error)
	lookPath                 func(string) (string, error)
	abs                      func(string) (string, error)
	newManager               func(sessionruntime.Config) (*sessionruntime.Manager, error)
	shutdownManager          func(*sessionruntime.Manager) error
	newStarter               func() (sessionruntime.Starter, error)
	runCore                  func(censusCLIOptions, censusCoreConfig, censusCoreDependencies) censusPublicationOutcome
	runNativeCatalog         func(censusCLIOptions, censusCoreConfig, io.Writer, io.Writer) int
	openCatalogHost          func(string, string) (*continuationhost.Bundle, error)
	runCatalog               func(context.Context, censuscontinuation.Request) censuscontinuation.Result
	resumeCatalog            func(context.Context, censuscontinuation.ResumeRequest) censuscontinuation.Result
	publishCatalogDescriptor func(context.Context, *continuationhost.Bundle, continuationhost.DescriptorInput) (string, error)
	resolveCatalogDescriptor func(context.Context, *continuationhost.Bundle, string) (continuationhost.DescriptorInput, error)
	buildCatalogContract     func(string) (censuscontinuation.ContinuationContract, error)
	newCatalogWorker         func(string, string) censuscontinuation.WorkerV2
	enumeratePreflight       func(censusCLIOptions) ([]censusacquisition.SourceFile, error)
}

func productionCensusRunnerDependencies() censusRunnerDependencies {
	return censusRunnerDependencies{
		openRoot: publication.OpenRoot,
		lookPath: exec.LookPath,
		abs:      filepath.Abs,
		newManager: func(cfg sessionruntime.Config) (*sessionruntime.Manager, error) {
			return sessionruntime.New(cfg)
		},
		shutdownManager: func(manager *sessionruntime.Manager) error {
			return manager.Shutdown(context.Background())
		},
		newStarter: func() (sessionruntime.Starter, error) {
			supervisor, err := managedprocess.NewForegroundSupervisor(managedprocess.Options{StderrLimit: 4096, GracePeriod: 100 * time.Millisecond})
			if err != nil {
				return nil, err
			}
			return sessionruntime.ManagedStarter{Manager: supervisor}, nil
		},
		runCore:                  runCensusCore,
		runNativeCatalog:         runCensusNativeCatalog,
		openCatalogHost:          openCensusCatalogHost,
		runCatalog:               censuscontinuation.Run,
		resumeCatalog:            censuscontinuation.Resume,
		publishCatalogDescriptor: publishCensusCatalogDescriptor,
		resolveCatalogDescriptor: resolveCensusCatalogDescriptor,
		buildCatalogContract:     censusCatalogContract,
		newCatalogWorker:         newLazyCensusCatalogWorker,
		enumeratePreflight:       enumerateCensusPreflight,
	}
}

func runCensus(args []string, stdout, stderr io.Writer) int {
	deps := productionCensusRunnerDependencies()
	return runCensusWithDependencies(args, stdout, stderr, deps)
}

func runCensusWithDependencies(args []string, stdout, stderr io.Writer, deps censusRunnerDependencies) int {
	// Retired published-file inventory routes must not fall through to folder
	// admission or durable store setup. Snapshot-native reads use inventory read.
	if len(args) > 0 && args[0] == "inventory" {
		fmt.Fprintln(stderr, "unknown census command; use inventory read")
		return 1
	}
	// These subcommands bypass the creation FlagSet. Reject the retired option
	// before dispatch, including before opening a store or consuming stdin.
	if len(args) > 0 && args[0] == "job-status" {
		return writeCensusFailure(stderr, censusStageSyntax, true, errors.New("metadata-only scope jobs are discontinued"))
	}
	if len(args) > 0 && args[0] == "durable" {
		// Reject every legacy operation before parsing operands, reading stdin,
		// selecting a store (including the environment), or reaching a provider.
		return writeCensusFailure(stderr, censusStageSyntax, true, errors.New("census durable operations are discontinued"))
	}
	options, err := parseCensusCLIOptions(append([]string{"census"}, args...))
	if err != nil {
		return writeCensusFailure(stderr, censusStageSyntax, true, err)
	}
	if options.Help {
		fmt.Fprintln(stdout, censusUsage)
		return 0
	}
	if options.EnumerationPreflight {
		return runCensusEnumerationPreflight(options, stdout, stderr, deps.enumeratePreflight)
	}
	if options.InventoryDirectory != "" {
		options, err = resolveCensusDirectoryOptions(options)
		if err != nil {
			return writeCensusFailure(stderr, censusStageConfig, options.Machine, err)
		}
		config, err := censusSourceConfig(options)
		if err != nil {
			return writeCensusFailure(stderr, censusStageConfig, options.Machine, err)
		}
		ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
		defer cancel()
		return runCensusDirectory(ctx, options.InventoryDirectory, config, stdout, stderr)
	}
	return writeCensusFailure(stderr, censusStageSyntax, options.Machine, errors.New("use census SCOPE DIRECTORY"))
}

func censusPathWithin(parent, child string) bool {
	rel, err := filepath.Rel(parent, child)
	return err == nil && (rel == "." || rel != ".." && !strings.HasPrefix(rel, ".."+string(os.PathSeparator)) && !filepath.IsAbs(rel))
}

func enumerateCensusPreflight(options censusCLIOptions) ([]censusacquisition.SourceFile, error) {
	return enumerateCensusPreflightContextPrivate(context.Background(), options)
}

// The private continuation supplies its operation/signal lifetime. The legacy
// ordinary Census adapter deliberately retains its existing background context.
func enumerateCensusPreflightContextPrivate(ctx context.Context, options censusCLIOptions) ([]censusacquisition.SourceFile, error) {
	workspace, err := filepath.Abs(options.Workspace)
	if err != nil {
		return nil, err
	}
	workspace = filepath.Clean(workspace)
	roots := append([]string(nil), options.Sources...)
	sort.Strings(roots)
	includes := append([]string(nil), options.Includes...)
	sort.Strings(includes)
	excludes := append([]string(nil), options.Excludes...)
	sort.Strings(excludes)
	return (censusWorkspaceEnumerator{workspace: workspace, roots: roots, filters: censusacquisition.Filters{Includes: includes, Excludes: excludes}, maxFiles: censusMaxDiscoveredEntries, prunedDirectories: options.PrunedDirectories}).Enumerate(ctx)
}

func runCensusEnumerationPreflight(options censusCLIOptions, stdout, stderr io.Writer, enumerate func(censusCLIOptions) ([]censusacquisition.SourceFile, error)) int {
	workspace, err := filepath.Abs(options.Workspace)
	if err != nil {
		return writeCensusFailure(stderr, censusStageConfig, true, err)
	}
	workspace = filepath.Clean(workspace)
	roots := append([]string(nil), options.Sources...)
	sort.Strings(roots)
	includes := append([]string(nil), options.Includes...)
	sort.Strings(includes)
	excludes := append([]string(nil), options.Excludes...)
	sort.Strings(excludes)
	if enumerate == nil {
		return writeCensusFailure(stderr, censusStageConfig, true, errors.New("enumeration preflight unavailable"))
	}
	files, err := enumerate(options)
	if err != nil {
		var limit *source.LimitError
		if errors.As(err, &limit) {
			raw, marshalErr := censuspreflight.MarshalDiagnostic(censuspreflight.Diagnostic{SchemaVersion: censuspreflight.DiagnosticSchemaVersion, Category: limit.Category, Observed: limit.Observed, Limit: limit.Limit})
			if marshalErr == nil {
				_, _ = stderr.Write(append(raw, '\n'))
				return 1
			}
		}
		return writeCensusFailure(stderr, censusStageDiscovery, true, err)
	}
	selected := make([]string, 0, len(files))
	excluded := 0
	for _, file := range files {
		if !matchesAnyDiscoveryPattern(excludes, file.Path) && (len(includes) == 0 || matchesAnyDiscoveryPattern(includes, file.Path)) {
			selected = append(selected, file.Path)
		} else {
			excluded++
		}
	}
	sort.Strings(selected)
	result := censuspreflight.Result{SchemaVersion: censuspreflight.SchemaVersion, Roots: roots, Includes: includes, Excludes: excludes, PrunedDirectories: append([]string(nil), options.PrunedDirectories...), Counts: censuspreflight.Counts{Entries: len(files), Selected: len(selected), Excluded: excluded}, SelectedPathsDigest: censuspreflight.DigestSelected(selected), Limits: censuspreflight.Limits{MaxEntries: censusMaxDiscoveredEntries, MaxAccepted: censusMaxDiscoveredEntries, MaxWork: censusMaxEnumerationWork, MaxPathBytes: censusMaxSourcePathBytes, MaxDepth: censusMaxSourceDepth}, Terminal: "COMPLETE", Authority: 0, Completeness: "UNKNOWN", AbsenceInference: false}
	raw, err := censuspreflight.MarshalResult(result)
	if err != nil {
		return writeCensusFailure(stderr, censusStageAssembly, true, err)
	}
	_, _ = stdout.Write(append(raw, '\n'))
	return 0
}

func writeCensusFailure(stderr io.Writer, stage censusFailureStage, machine bool, err error) int {
	if machine {
		diagnostic, _ := buildCensusCLIDiagnostic(stage, nil)
		if errors.Is(err, errNativeCatalogBoundReached) {
			diagnostic = diagnostic.WithDetail(errNativeCatalogBoundReached.Error())
		}
		raw, _ := marshalCensusCLIDiagnostic(diagnostic)
		_, _ = stderr.Write(raw)
	} else {
		fmt.Fprintln(stderr, err)
	}
	return 1
}

func writeCensusOutcome(stdout, stderr io.Writer, machine bool, outcome censusPublicationOutcome) int {
	if outcome.EnumerationDiagnostic != nil {
		raw, err := censuspreflight.MarshalDiagnostic(*outcome.EnumerationDiagnostic)
		if err == nil {
			_, _ = stderr.Write(append(raw, '\n'))
			return 1
		}
		return writeCensusFailure(stderr, censusStageDiscovery, machine, err)
	}
	if outcome.DiscoveryDiagnostic != nil && outcome.RequestReceiptV2 != nil {
		if machine {
			raw, err := json.Marshal(struct {
				Diagnostic     *censusresult.DiscoveryDiagnostic `json:"diagnostic"`
				RequestReceipt *censusrequest.ReceiptV2          `json:"request_receipt"`
			}{outcome.DiscoveryDiagnostic, outcome.RequestReceiptV2})
			if err == nil {
				_, _ = stderr.Write(append(raw, '\n'))
				if outcome.PrivateDiscoveryCauses != nil {
					privateRaw, privateErr := marshalPrivateCensusDiscoveryCauses(*outcome.PrivateDiscoveryCauses)
					if privateErr != nil {
						return writeCensusFailure(stderr, censusStageDiscovery, true, privateErr)
					}
					_, _ = stderr.Write(append(privateRaw, '\n'))
				}
				if outcome.PrivateTerminalObservation != nil {
					privateRaw, privateErr := marshalPrivateCensusTerminalObservation(*outcome.PrivateTerminalObservation)
					if privateErr != nil {
						return writeCensusFailure(stderr, censusStageDiscovery, true, privateErr)
					}
					_, _ = stderr.Write(append(privateRaw, '\n'))
				}
				return 1
			}
		}
		fmt.Fprintln(stderr, "census failed: DISCOVERY_BOUNDED_INCOMPLETE")
		return 1
	}
	if outcome.DiscoveryDiagnostic != nil && outcome.RequestReceipt != nil {
		if machine {
			raw, err := json.Marshal(struct {
				Diagnostic     *censusresult.DiscoveryDiagnostic `json:"diagnostic"`
				RequestReceipt *censusrequest.Receipt            `json:"request_receipt"`
			}{outcome.DiscoveryDiagnostic, outcome.RequestReceipt})
			if err == nil {
				_, _ = stderr.Write(append(raw, '\n'))
				if outcome.EnumerationReceipt != nil {
					privateRaw, privateErr := censusenumerationprojection.MarshalReceipt(*outcome.EnumerationReceipt)
					if privateErr == nil {
						_, _ = stderr.Write(privateRaw)
					}
				}
				if outcome.PrivateDiscoveryCauses != nil {
					privateRaw, privateErr := marshalPrivateCensusDiscoveryCauses(*outcome.PrivateDiscoveryCauses)
					if privateErr != nil {
						return writeCensusFailure(stderr, censusStageDiscovery, true, privateErr)
					}
					_, _ = stderr.Write(append(privateRaw, '\n'))
				}
				if outcome.PrivateTerminalObservation != nil {
					privateRaw, privateErr := marshalPrivateCensusTerminalObservation(*outcome.PrivateTerminalObservation)
					if privateErr != nil {
						return writeCensusFailure(stderr, censusStageDiscovery, true, privateErr)
					}
					_, _ = stderr.Write(append(privateRaw, '\n'))
				}
				return 1
			}
		}
		fmt.Fprintln(stderr, "census failed: DISCOVERY_BOUNDED_INCOMPLETE")
		return 1
	}
	if outcome.PrivateChunkTerminal != nil {
		if !machine {
			return writeCensusFailure(stderr, censusStageCommitted, false, fmt.Errorf("private census chunk terminal requires machine output"))
		}
		raw, err := marshalPrivateCensusChunkTerminal(*outcome.PrivateChunkTerminal)
		if err != nil {
			return writeCensusFailure(stderr, censusStageCommitted, true, err)
		}
		_, _ = stdout.Write(append(raw, '\n'))
		return 0
	}
	if outcome.Result == nil {
		if outcome.Diagnostic == nil {
			return writeCensusFailure(stderr, censusStageAcquisition, machine, fmt.Errorf("census failed"))
		}
		if machine {
			raw, _ := marshalCensusCLIDiagnostic(*outcome.Diagnostic)
			_, _ = stderr.Write(raw)
		} else {
			fmt.Fprintf(stderr, "census failed: %s\n", outcome.Diagnostic.Code)
		}
		return 1
	}
	if machine {
		raw, err := marshalCensusCLIResult(*outcome.Result)
		if err != nil {
			return writeCensusFailure(stderr, censusStageCommitted, true, err)
		}
		_, _ = stdout.Write(raw)
		return 0
	}
	fmt.Fprintf(stdout, "census succeeded: targets=%d batches=%d selector=%s\n", outcome.Result.TargetCount, outcome.Result.BatchCount, outcome.Result.Publication.Selector)
	return 0
}
