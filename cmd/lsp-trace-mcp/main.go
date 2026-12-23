package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"runtime"
	"runtime/debug"
	"strings"
	"time"

	"lsp-trace/incomingops"
	"lsp-trace/internal/acquisitionengine"
	"lsp-trace/internal/acquisitionorchestration"
	"lsp-trace/internal/adr0011acquisition"
	"lsp-trace/internal/censusdiagnostic"
	"lsp-trace/internal/censusresult"
	"lsp-trace/internal/custodyevidence"
	executionruntime "lsp-trace/internal/execution"
	"lsp-trace/internal/managedprocess"
	"lsp-trace/internal/mcp"
	"lsp-trace/internal/mcpcontract"
	"lsp-trace/internal/observationadapter"
	"lsp-trace/internal/operation"
	"lsp-trace/internal/provider"
	"lsp-trace/internal/publication"
	"lsp-trace/internal/retainedoperation"
	"lsp-trace/internal/seedbinding"
	"lsp-trace/internal/serveridentity"
	"lsp-trace/internal/session"
	"lsp-trace/internal/sourceobject"
	"lsp-trace/lifecycleops"
	"lsp-trace/sessionruntime"
	"lsp-trace/sliceops"
)

var (
	buildVersion = "devel"
	buildCommit  = "UNKNOWN"
)

func buildIdentity() (string, string, bool) {
	version, revision, dirty := buildVersion, buildCommit, false
	if info, ok := debug.ReadBuildInfo(); ok {
		if version == "devel" && info.Main.Version != "" && info.Main.Version != "(devel)" {
			version = info.Main.Version
		}
		for _, setting := range info.Settings {
			if setting.Key == "vcs.revision" && revision == "UNKNOWN" && setting.Value != "" {
				revision = setting.Value
			}
			if setting.Key == "vcs.modified" && setting.Value == "true" {
				dirty = true
			}
		}
	}
	if version == "" {
		version = "UNKNOWN"
	}
	if revision == "" {
		revision = "UNKNOWN"
	}
	return version, revision, dirty
}

func main() {
	os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}

func run(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if len(args) > 0 && args[0] == "seed" {
		return runSeedCommand(args[1:], stdout, stderr)
	}
	stopRuntimeTrace, err := startRuntimeFlightRecorder()
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	defer stopRuntimeTrace()
	if err := validateBasePublicationFailureLedgerSink(); err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	fs := flag.NewFlagSet("lsp-trace-mcp", flag.ContinueOnError)
	fs.SetOutput(stderr)
	enableLiveLSP := fs.Bool("enable-live-lsp", false, "enable accepted persistent live-LSP tools")
	publicationRootPath := fs.String("publication-root", "", "permit verified publication hydration and output_selector beneath this pinned root")
	acquisitionDiagnosticPath := fs.String("acquisition-diagnostic-path", "", "optional host-owned absolute private census acquisition diagnostic ledger")
	artifactStorePath := fs.String("artifact-store", "", "pinned immutable sha256 artifact store for hydration")
	bootstrapConfigPath := fs.String("bootstrap-config", "", "host-owned managed-process startup configuration")
	bootstrapTimeoutValue := fs.String("bootstrap-timeout", defaultBootstrapTimeout.String(), "managed-process bootstrap readiness timeout (greater than zero, maximum 1h)")
	custodyTrustPath := fs.String("custody-trust-config", "", "host-owned policy-pinned operational custody grants")
	toolProfileValue := fs.String("tool-profile", string(mcp.ToolProfileDefault), "MCP advertisement profile: default, advanced, experimental, full, or compact")
	printBootstrapExample := fs.Bool("print-bootstrap-example", false, "print a safe host-managed process bootstrap template and exit")
	printVersion := fs.Bool("version", false, "print binary version and build revision")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	profileCount := 0
	for _, arg := range args {
		if arg == "--tool-profile" || arg == "-tool-profile" || strings.HasPrefix(arg, "--tool-profile=") || strings.HasPrefix(arg, "-tool-profile=") {
			profileCount++
		}
	}
	bootstrapTimeout, err := parseBootstrapTimeout(*bootstrapTimeoutValue)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 2
	}
	if *printVersion {
		version, revision, _ := buildIdentity()
		fmt.Fprintf(stdout, "lsp-trace-mcp %s revision=%s\n", version, revision)
		return 0
	}
	if profileCount > 1 {
		fmt.Fprintln(stderr, "--tool-profile may be specified only once")
		return 2
	}
	var acquisitionDiagnostic *censusdiagnostic.Recorder
	if *acquisitionDiagnosticPath != "" {
		acquisitionDiagnostic, err = censusdiagnostic.NewRecorder(*acquisitionDiagnosticPath, censusdiagnostic.DefaultMaxBytes, censusdiagnostic.DefaultMaxRecords)
		if err != nil {
			fmt.Fprintln(stderr, "acquisition diagnostic:", err)
			return 1
		}
	}
	toolProfile := mcp.ToolProfile(*toolProfileValue)
	switch toolProfile {
	case mcp.ToolProfileDefault, mcp.ToolProfileAdvanced, mcp.ToolProfileExperimental, mcp.ToolProfileFull, mcp.ToolProfileCompact:
	default:
		fmt.Fprintf(stderr, "invalid --tool-profile %q: want default, advanced, experimental, full, or compact\n", *toolProfileValue)
		return 2
	}
	if fs.NArg() != 0 {
		fmt.Fprintln(stderr, "lsp-trace-mcp accepts no positional arguments")
		return 2
	}
	if *printBootstrapExample {
		if *enableLiveLSP || *publicationRootPath != "" || *artifactStorePath != "" || *bootstrapConfigPath != "" || *custodyTrustPath != "" || toolProfile != mcp.ToolProfileDefault {
			fmt.Fprintln(stderr, "--print-bootstrap-example cannot be combined with operational options")
			return 2
		}
		if _, err := stdout.Write(publicBootstrapExample); err != nil {
			fmt.Fprintln(stderr, "print bootstrap example:", err)
			return 1
		}
		return 0
	}
	fmt.Fprintln(stderr, "WARNING: local LSP child processes run with the developer's permissions, are not sandboxed, may access local files and network, and must be trusted.")
	if *bootstrapConfigPath == "" {
		fmt.Fprintln(stderr, "No managed LSP sessions are provisioned. Configure --bootstrap-config; use --print-bootstrap-example for the public template.")
	}
	var publicationRoot *publication.Root
	if *publicationRootPath != "" {
		basePublicationTrace(context.Background(), publication.BoundFileTraceEvent{Stage: "ROOT_SOURCE", Result: "CLI_ARGUMENT", OK: true})
		publicationRoot, err = publication.OpenRoot(*publicationRootPath)
		if err != nil {
			basePublicationTrace(context.Background(), publication.BoundFileTraceEvent{Stage: "ROOT_OPEN", Result: "OPEN_FAILED", OK: false})
			fmt.Fprintln(stderr, "publication root:", err)
			return 1
		}
		basePublicationTrace(context.Background(), publication.BoundFileTraceEvent{Stage: "ROOT_OPEN", Result: "OPENED", OK: true})
		defer publicationRoot.Close()
	} else {
		basePublicationTrace(context.Background(), publication.BoundFileTraceEvent{Stage: "ROOT_SOURCE", Result: "ABSENT", OK: false})
	}
	var artifactStore *publication.Root
	if *artifactStorePath != "" {
		artifactStore, err = publication.OpenRoot(*artifactStorePath)
		if err != nil {
			fmt.Fprintln(stderr, "artifact store:", err)
			return 1
		}
		defer artifactStore.Close()
	}
	var config *bootstrapConfig
	var provisioned provider.Provisioned
	inventory := provider.NewConfiguredInventory(provisioned)
	if *bootstrapConfigPath != "" {
		loaded, err := loadBootstrapConfig(*bootstrapConfigPath)
		if err != nil {
			fmt.Fprintln(stderr, "bootstrap config:", err)
			return 1
		}
		config = &loaded
		if len(loaded.Providers) != 0 {
			provisioned, err = loaded.provisionProviders()
			if err != nil {
				fmt.Fprintln(stderr, err)
				return 1
			}
			inventory = provider.NewConfiguredInventory(provisioned)
		}
	}
	custodyTrust, err := executionruntime.LoadHostTrustStore(*custodyTrustPath)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	seedTrust, err := loadBootstrapSeedTrust(officialHostSeedBootstrapAuthority(), time.Now().UTC())
	if err != nil {
		fmt.Fprintln(stderr, "authenticated host seed authority:", err)
		return 1
	}
	var seedRevision seedbinding.RevisionAuthority
	if config != nil {
		seedRevision = seedAuthoritiesFromConfig(*config, seedTrust)
		for _, process := range config.Processes {
			if process.SeedBinding != nil && process.SeedBinding.CustodyMode != seedbinding.CallerAssertedLocal && seedRevision == nil {
				fmt.Fprintln(stderr, "VERIFIED_HOST seed custody trust unavailable or selector rejected; no automatic downgrade")
				return 1
			}
		}
	}
	server, manager, err := newServerRuntimeWithSeedAuthoritiesAndProfileAndArtifactStore(*enableLiveLSP, inventory, custodyTrust, seedRevision, publicationRoot, artifactStore, toolProfile)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	if os.Getenv("LSP_TRACE_GO_RUNTIME_TRACE_PATH") != "" {
		server.EnvelopeDiagnostic = func(marker string) { fmt.Fprintln(stderr, "go-runtime-diagnostic:", marker) }
	}
	var bootstrapSessions []bootstrapSession
	if config != nil {
		bootstrapSessions, err = startBootstrap(context.Background(), manager, *config, bootstrapTimeout)
		if err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
		selected := newHostSelectorRuntime(manager, bootstrapSessions)
		symbolChurn, profileErr := newContextSymbolChurnExecutor(*config)
		if profileErr != nil {
			fmt.Fprintln(stderr, profileErr)
			return 1
		}
		server.Executors[mcp.ContextSymbolChurnExecutorFamily] = symbolChurn
		if len(config.Providers) == 0 {
			composeHostSelectorExecutors(server, selected)
		} else {
			adapterIdentity := observationadapter.Identity{Name: "lsp-trace-observation-adapter", Version: "1"}
			admitter, err := provider.NewAdmissionResolver(provisioned, adapterIdentity.Name+"@"+adapterIdentity.Version)
			if err != nil {
				fmt.Fprintln(stderr, err)
				return 1
			}
			gitRevisions := make([]provider.ManagedGitRevision, 0, len(bootstrapSessions))
			for _, session := range bootstrapSessions {
				if session.RepositoryRoot != "" && session.GitCommit != "" {
					revision := provider.ManagedGitRevision{SessionID: session.SessionID, Generation: session.Generation, RepositoryRoot: session.RepositoryRoot, Commit: session.GitCommit}
					gitRevisions = append(gitRevisions, revision)
					if session.Alias != "" {
						revision.SessionID = session.Alias
						gitRevisions = append(gitRevisions, revision)
					}
				}
			}
			adapter, err := provider.NewObservationSemanticAdapter(provisioned, adapterIdentity, provider.NewGitRevisionVerifier(gitRevisions))
			if err != nil {
				fmt.Fprintln(stderr, err)
				return 1
			}
			if _, err := composeMCPProviderLifecycle(selected, provisioned.Registry, admitter, adapter, func(runtime *hostSelectorRuntime) {
				composeHostSelectorExecutors(server, runtime)
			}); err != nil {
				fmt.Fprintln(stderr, err)
				return 1
			}
		}
	}
	var continuationHost *productionCensusContinuationHost
	if config != nil && config.Continuation != nil {
		continuationHost, err = newProductionCensusContinuationHost(*config.Continuation, manager)
		if err != nil {
			var constructionErr *continuationConstructionError
			if errors.As(err, &constructionErr) {
				err = censusresult.NewContinuationFailure(censusresult.ContinuationHostConstructionFailed, censusresult.ContinuationDiagnosticContext{ConstructionStage: string(constructionErr.Stage), ConstructionReason: string(constructionErr.Reason)})
			}
			fmt.Fprintln(stderr, "bootstrap continuation:", err)
			return 1
		}
		defer continuationHost.Close()
		binding, ok := server.Executors[mcp.CensusExecutorFamily].(*privateCensusMCPBinding)
		if !ok || binding.runtime == nil {
			fmt.Fprintln(stderr, "bootstrap continuation: census binding unavailable")
			return 1
		}
		server.Executors[mcp.CensusExecutorFamily] = replacePrivateCensusMCPContinuation(binding, continuationHost)
	}
	if err := bindCensusDiagnosticRecorder(server, acquisitionDiagnostic); err != nil {
		fmt.Fprintln(stderr, "acquisition diagnostic:", err)
		return 1
	}
	serveErr := server.Serve(stdin, stdout)
	shutdownContext, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	shutdownErr := stopBootstrap(shutdownContext, manager, bootstrapSessions)
	if serveErr != nil {
		fmt.Fprintln(stderr, serveErr)
		return 1
	}
	if shutdownErr != nil {
		fmt.Fprintln(stderr, shutdownErr)
		return 1
	}
	return 0
}

type hostSelectorRuntime struct {
	*sessionruntime.Manager
	// Host-private ADR 0011 owner: constructed disabled, with no root or operation.
	adr0011Owner      *adr0011acquisition.Owner
	aliases           map[string]string
	relationCollector productionRelationCollector
}

func newHostSelectorRuntime(manager *sessionruntime.Manager, sessions []bootstrapSession) *hostSelectorRuntime {
	aliases := make(map[string]string, len(sessions))
	for _, started := range sessions {
		if started.Alias != "" {
			aliases[started.Alias] = started.SessionID
		}
	}
	return &hostSelectorRuntime{Manager: manager, adr0011Owner: adr0011acquisition.NewDisabled(manager), aliases: aliases}
}

func composeHostSelectorRuntime(server *mcp.Server, manager *sessionruntime.Manager, sessions []bootstrapSession) *hostSelectorRuntime {
	selected := newHostSelectorRuntime(manager, sessions)
	composeHostSelectorExecutors(server, selected)
	return selected
}

type legacyManifestExecutor struct {
	runtime acquisitionorchestration.Runtime
}

func (e legacyManifestExecutor) Execute(ctx context.Context, request operation.Request) (operation.Result, *operation.Failure) {
	input, _, err := acquisitionengine.CanonicalInput(request.Input)
	if err != nil {
		return operation.Result{}, &operation.Failure{Code: operation.FailureInvalidInput, Err: err}
	}
	if request.HostSession != nil {
		if !request.HostSession.Matches(input.SessionID, input.Generation) {
			return operation.Result{}, &operation.Failure{Code: operation.FailureInvalidInput, Err: fmt.Errorf("host session binding mismatch")}
		}
	} else if resolver, ok := e.runtime.(interface {
		ResolveSessionSelector(string, uint64) (string, uint64, session.Failure)
	}); ok {
		var failure *operation.Failure
		request.HostSession, failure = operation.ResolveHostSession(resolver, input.SessionID, input.Generation)
		if failure != nil {
			return operation.Result{}, failure
		}
		input.SessionID, input.Generation = request.HostSession.Selector()
	}
	request.Input, err = json.Marshal(input)
	if err != nil {
		return operation.Result{}, &operation.Failure{Code: operation.FailureInternal, Err: err}
	}
	return acquisitionorchestration.ExecuteLegacyManifest(ctx, e.runtime, request)
}

func composeHostSelectorExecutors(server *mcp.Server, selected *hostSelectorRuntime) {
	server.AcquisitionSessionResolver = selected
	server.Executors[mcp.LifecycleExecutorFamily] = lifecycleops.NewExecutor(lifecycleops.NewWithServerIdentity(selected, server.Registry.ServerIdentity()))
	server.Executors[mcp.IncomingExecutorFamily] = incomingops.NewExecutor(selected)
	server.Executors[mcp.SliceExecutorFamily] = sliceops.NewExecutor(selected)
	server.Executors[mcp.AcquisitionV2ExecutorFamily] = legacyManifestExecutor{runtime: selected}
	server.Executors[mcp.TraceExecutorFamily] = newTraceExecutor(selected)
	server.Executors[mcp.CensusExecutorFamily] = newPrivateCensusMCPBinding(newCensusRuntime(selected))
	structural := newStructuralContextExecutor(selected)
	server.Executors[mcp.StructuralContextExecutorFamily] = structural
	server.Executors[mcp.StructuralContextV2ExecutorFamily] = newUnifiedStructuralContextV2Executor(selected, structural)
	server.Executors[mcp.CallHierarchyCompositionExecutorFamily] = callHierarchyCompositionExecutor{runtime: selected}
	churn, churnOK := server.Executors[mcp.ContextSymbolChurnExecutorFamily].(*contextSymbolChurnExecutor)
	if churnOK {
		server.Executors[mcp.ContextSymbolChurnCaptureExecutorFamily] = newContextSymbolChurnCaptureExecutor(structural, churn)
	}
}

func (r *hostSelectorRuntime) SeedCustodyProvenance(sessionID string, generation uint64) (seedbinding.CustodyMode, bool) {
	if provenance, found := r.Manager.SeedCustodyProvenance(sessionID, generation); found {
		return provenance, true
	}
	// Bootstrap process selectors are caller-provided local execution authority;
	// they do not promote to verified-host custody without a manager receipt.
	return seedbinding.CallerAssertedLocal, true
}

func (r *hostSelectorRuntime) ResolveSessionStatePrivate(id string) (session.State, bool) {
	if canonical, ok := r.aliases[id]; ok {
		id = canonical
	}
	for _, record := range r.Records() {
		if record.SessionID == id {
			return record.State, true
		}
	}
	return "", false
}

func (r *hostSelectorRuntime) ResolveSessionSelector(id string, generation uint64) (string, uint64, session.Failure) {
	if canonical, ok := r.aliases[id]; ok {
		id = canonical
	}
	if generation != 0 {
		return id, generation, ""
	}
	var match *sessionruntime.Record
	for _, record := range r.Records() {
		if record.SessionID != id {
			continue
		}
		if match != nil {
			return "", 0, session.Failure("AMBIGUOUS_SESSION_SELECTOR")
		}
		copy := record
		match = &copy
	}
	if match == nil {
		return "", 0, session.SessionNotFound
	}
	if match.State != session.Ready {
		return "", 0, session.Failure("SESSION_NOT_READY")
	}
	return match.SessionID, match.Generation, ""
}

func newServer(enableLiveLSP bool, roots ...*publication.Root) (*mcp.Server, error) {
	server, _, err := newServerRuntime(enableLiveLSP, roots...)
	return server, err
}

func newServerRuntime(enableLiveLSP bool, roots ...*publication.Root) (*mcp.Server, *sessionruntime.Manager, error) {
	return newServerRuntimeWithInventory(enableLiveLSP, provider.ConfiguredInventory{}, roots...)
}

func newServerRuntimeWithInventory(enableLiveLSP bool, inventory provider.ConfiguredInventory, roots ...*publication.Root) (*mcp.Server, *sessionruntime.Manager, error) {
	return newServerRuntimeWithCustodyTrust(enableLiveLSP, inventory, nil, roots...)
}

func newServerRuntimeWithCustodyTrust(enableLiveLSP bool, inventory provider.ConfiguredInventory, trust *custodyevidence.HostTrustStore, roots ...*publication.Root) (*mcp.Server, *sessionruntime.Manager, error) {
	return newServerRuntimeWithSeedAuthorities(enableLiveLSP, inventory, trust, nil, roots...)
}

func newServerRuntimeWithSeedAuthorities(enableLiveLSP bool, inventory provider.ConfiguredInventory, trust *custodyevidence.HostTrustStore, revision seedbinding.RevisionAuthority, roots ...*publication.Root) (*mcp.Server, *sessionruntime.Manager, error) {
	var publicationRoot *publication.Root
	if len(roots) != 0 {
		publicationRoot = roots[0]
	}
	return newServerRuntimeWithSeedAuthoritiesAndProfile(enableLiveLSP, inventory, trust, revision, publicationRoot, mcp.ToolProfileFull)
}

func newServerRuntimeWithSeedAuthoritiesAndProfile(enableLiveLSP bool, inventory provider.ConfiguredInventory, trust *custodyevidence.HostTrustStore, revision seedbinding.RevisionAuthority, publicationRoot *publication.Root, profile mcp.ToolProfile) (*mcp.Server, *sessionruntime.Manager, error) {
	return newServerRuntimeWithSeedAuthoritiesAndProfileAndArtifactStore(enableLiveLSP, inventory, trust, revision, publicationRoot, nil, profile)
}

func newServerRuntimeWithSeedAuthoritiesAndProfileAndArtifactStore(enableLiveLSP bool, inventory provider.ConfiguredInventory, trust *custodyevidence.HostTrustStore, revision seedbinding.RevisionAuthority, publicationRoot, artifactStore *publication.Root, profile mcp.ToolProfile) (*mcp.Server, *sessionruntime.Manager, error) {
	registry := mcp.NewRegistryWithProviderInventoryAndProfile(enableLiveLSP, publicationRoot != nil, inventory, profile)
	version, buildRevision, dirty := buildIdentity()
	identity := serveridentity.New("lsp-trace-mcp "+version, buildRevision, dirty, os.Executable)
	registry.SetServerIdentity(identity)
	validator, err := mcpcontract.NewOperationInputValidator()
	if err != nil {
		return nil, nil, err
	}
	handlers, err := operation.NewRequiredHandlers(map[operation.Name]operation.Handler{
		operation.Capabilities: func(_ context.Context, request operation.Request) (operation.Result, *operation.Failure) {
			var input struct {
				Operation string `json:"operation"`
			}
			if err := json.Unmarshal(request.Input, &input); err != nil {
				return operation.Result{}, &operation.Failure{Code: operation.FailureInvalidInput, Err: err}
			}
			if input.Operation == "" {
				return operation.Result{Value: registry.Capabilities()}, nil
			}
			description, ok := registry.DescribeOperation(input.Operation)
			if !ok {
				return operation.Result{}, &operation.Failure{Code: operation.FailureInvalidInput, Diagnostics: []string{"unknown canonical operation"}}
			}
			return operation.Result{Value: map[string]any{"operation": description}}, nil
		},
		operation.SchemaGet: operation.SchemaGetHandler,
		operation.Validate:  operation.ValidateHandler,
		operation.Verify:    operation.NewVerifyHandler(commandCustodyLoader{}),
		operation.Inspect:   operation.NewInspectHandler(),
		operation.Filter:    operation.NewFilterHandler(),
	})
	if err != nil {
		return nil, nil, err
	}
	var sourceLookup *sourceobject.Store
	if artifactStore != nil {
		sourceLookup, err = sourceobject.New(artifactStore, 16<<20)
		if err != nil {
			return nil, nil, err
		}
	}
	var mixedLookup *sourceobject.Store
	if artifactStore != nil {
		mixedLookup, err = sourceobject.NewUnbounded(artifactStore)
		if err != nil {
			return nil, nil, err
		}
	}
	handlers[operation.InspectHydrated] = retainedoperation.NewInspectHydratedHandlerWithMixed(sourceLookup, mixedLookup)
	handlers[operation.VerifyV2] = operation.NewVerifyV2Handler(commandCustodyLoader{})
	handlers[operation.VerifyRetainedCallsV2] = operation.NewVerifyRetainedCallsV2Handler(commandCustodyLoader{})
	handlers[operation.ExportRetainedCalls] = operation.ExportRetainedCallsHandler
	handlers[operation.ExportRetainedCallsV2] = operation.ExportRetainedCallsHandler
	handlers[operation.BoundedRetainedAnalysis] = operation.BoundedRetainedAnalysisHandler
	handlers[operation.BoundedRetainedMetrics] = operation.BoundedRetainedMetricsHandler
	handlers[operation.BoundedRetainedRanking] = operation.BoundedRetainedRankingHandler
	handlers[operation.BoundedRetainedAnalysisV2] = operation.BoundedRetainedAnalyticsV2Handler
	handlers[operation.BoundedRetainedMetricsV2] = operation.BoundedRetainedAnalyticsV2Handler
	handlers[operation.BoundedRetainedRankingV2] = operation.BoundedRetainedAnalyticsV2Handler
	handlers[operation.CustodyExecute] = executionruntime.NewProductionExecutorWithTrust(trust).Execute
	handlers[operation.ProgramCLeiden] = operation.ProgramCLeidenHandler
	handlers[operation.ProgramCCompose] = operation.ProgramCComposeHandler
	handlers[operation.ProgramCInstability] = operation.ProgramCInstabilityHandler
	var starter sessionruntime.Starter = sessionruntime.ManagedStarter{}
	if runtime.GOOS == "darwin" {
		supervisor, err := managedprocess.NewLocalDarwinSupervisor(managedprocess.Options{StderrLimit: 64 * 1024, GracePeriod: 250 * time.Millisecond})
		if err != nil {
			return nil, nil, err
		}
		starter = sessionruntime.ManagedStarter{Manager: supervisor}
	}
	manager, err := sessionruntime.New(sessionruntime.Config{
		Limits:  sessionruntime.Limits{MaxSessions: 8, MaxRequests: 128, MaxChildren: 8, MaxCancels: 128, MaxTombstones: 128, MaxObservations: 1024, MaxOperations: 128},
		Starter: starter, ReadinessTimeout: 10 * time.Second, SeedRevisionAuthority: revision,
	})
	if err != nil {
		return nil, nil, err
	}
	selected := newHostSelectorRuntime(manager, nil)
	structural := newStructuralContextExecutor(selected)
	return &mcp.Server{
		Registry: registry, Executor: operation.NewOffline(validator, handlers),
		Executors: map[mcp.ExecutorFamily]mcp.Executor{
			mcp.LifecycleExecutorFamily:                lifecycleops.NewExecutor(lifecycleops.NewWithServerIdentity(manager, identity)),
			mcp.IncomingExecutorFamily:                 incomingops.NewExecutor(manager),
			mcp.SliceExecutorFamily:                    sliceops.NewExecutor(manager),
			mcp.AcquisitionV2ExecutorFamily:            legacyManifestExecutor{runtime: manager},
			mcp.TraceExecutorFamily:                    newTraceExecutor(selected),
			mcp.CensusExecutorFamily:                   newPrivateCensusMCPBinding(newCensusRuntime(selected)),
			mcp.StructuralContextExecutorFamily:        structural,
			mcp.StructuralContextV2ExecutorFamily:      newUnifiedStructuralContextV2Executor(selected, structural),
			mcp.StructuralDeltaExecutorFamily:          structuralDeltaExecutor{},
			mcp.ContextChurnExecutorFamily:             contextChurnExecutor{},
			mcp.CallHierarchyCompositionExecutorFamily: callHierarchyCompositionExecutor{runtime: selected},
			mcp.ContextSymbolChurnExecutorFamily:       &contextSymbolChurnExecutor{profiles: map[string]historicalLSPProfile{}},
			mcp.ContextSymbolChurnCaptureExecutorFamily: newContextSymbolChurnCaptureExecutor(
				newStructuralContextExecutor(selected),
				&contextSymbolChurnExecutor{profiles: map[string]historicalLSPProfile{}},
			),
		},
		PublicationRoot: publicationRoot, ArtifactStore: artifactStore, Publisher: publication.NewPublisher(),
	}, manager, nil
}
