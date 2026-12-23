package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"lsp-trace/acquisitionops"
	"lsp-trace/internal/acquisitionorchestration"
	"lsp-trace/internal/graphprovenance"
	"lsp-trace/internal/lsp"
	"lsp-trace/internal/manageddiagnostic"
	"lsp-trace/internal/managedprocess"
	"lsp-trace/internal/operation"
	"lsp-trace/internal/programcpresentation"
	"lsp-trace/internal/projectionfailure"
	"lsp-trace/internal/publication"
	"lsp-trace/internal/requestlifecycle"
	"lsp-trace/internal/retainedmanifest"
	"lsp-trace/internal/retainedresolver"
	"lsp-trace/internal/runtimeprofile"
	"lsp-trace/internal/seedbinding"
	"lsp-trace/internal/seedformat"
	"lsp-trace/internal/session"
	"lsp-trace/internal/slicer"
	"lsp-trace/internal/source"
	"lsp-trace/sessionruntime"
)

func productionV5Requested(args []string) bool {
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" || !strings.HasPrefix(arg, "-") || arg == "-" {
			return false
		}
		name := strings.TrimPrefix(strings.TrimPrefix(arg, "-"), "-")
		if name == "production-v5" {
			return true
		}
		boolean := name == "pretty" || name == "graph-provenance" || name == "expand-topmost-siblings" || name == "expand-dispatch-family" || name == "help" || name == "h"
		if !boolean && !strings.Contains(name, "=") && i+1 < len(args) {
			i++
		}
	}
	return false
}

// Version dispatch is explicit. Without a selector, legacy parsing and bytes
// are untouched. --production-v5 is removed before dispatch and contributes
// only the canonical v3 acquisition and Graph Provenance V5 output selectors.
func acquisitionVersion(args []string) (string, []string, error) {
	version, outputVersion := "", ""
	productionV5 := productionV5Requested(args)
	productionV5Seen := false
	out := make([]string, 0, len(args)+2)
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" || !strings.HasPrefix(arg, "-") || arg == "-" {
			out = append(out, args[i:]...)
			break
		}
		name := strings.TrimPrefix(strings.TrimPrefix(arg, "-"), "-")
		isAcquisition := name == "acquisition-version" || strings.HasPrefix(name, "acquisition-version=")
		isProductionV5 := name == "production-v5"
		isOutput := name == "output-version" || strings.HasPrefix(name, "output-version=")
		if !isAcquisition && !isProductionV5 && !(productionV5 && isOutput) {
			out = append(out, arg)
			// All existing non-boolean flags consume one following value.
			// Do not mistake a server argument or filename for our selector.
			boolean := name == "pretty" || name == "graph-provenance" || name == "expand-topmost-siblings" || name == "expand-dispatch-family" || name == "production-v5" || name == "help" || name == "h"
			if !boolean && !strings.Contains(name, "=") && i+1 < len(args) {
				i++
				out = append(out, args[i])
			}
			continue
		}
		if isProductionV5 {
			if productionV5Seen {
				return "", nil, fmt.Errorf("duplicate production-v5")
			}
			productionV5Seen = true
			continue
		}
		value := ""
		if _, v, ok := strings.Cut(name, "="); ok {
			value = v
		} else {
			i++
			if i >= len(args) {
				return "", nil, fmt.Errorf("%s requires a value", strings.TrimSuffix(name, "="))
			}
			value = args[i]
		}
		if isOutput {
			if productionV5 && value != graphprovenance.VersionV5 {
				return "", nil, fmt.Errorf("--production-v5 conflicts with --output-version %s", value)
			}
			outputVersion = value
			continue
		}
		if version != "" {
			return "", nil, fmt.Errorf("duplicate acquisition-version")
		}
		version = value
		if version != "v1" && version != "v2" && version != "v3" {
			return "", nil, fmt.Errorf("unsupported acquisition version %q", version)
		}
	}
	if productionV5 {
		if version != "" && version != "v3" {
			return "", nil, fmt.Errorf("--production-v5 conflicts with --acquisition-version %s", version)
		}
		if outputVersion != "" && outputVersion != graphprovenance.VersionV5 {
			return "", nil, fmt.Errorf("--production-v5 conflicts with --output-version %s", outputVersion)
		}
		version = "v3"
		out = append(out, "--output-version", graphprovenance.VersionV5)
	}
	return version, out, nil
}

func admitAcquisitionV2(data []byte) error {
	_, err := graphprovenance.ValidateFor(data, graphprovenance.Family, "v2")
	return err
}

func admitAcquisitionV3(data []byte) error {
	_, err := graphprovenance.ValidateFor(data, graphprovenance.Family, "v3")
	return err
}

func admitAcquisitionV5(data []byte) error {
	_, err := graphprovenance.ValidateFor(data, graphprovenance.Family, "v5")
	return err
}

func runAcquisitionV2(mode string, args []string, stdout, stderr io.Writer) int {
	return runAcquisitionVersion(mode, "v2", args, stdout, stderr)
}

// privateAcquisitionRuntime intentionally exposes only the historical public
// executor contract. Its manager may retain private diagnostics, but those
// records cannot enter or alter the frozen public V3 composition.
type privateAcquisitionRuntime struct {
	manager                      *sessionruntime.Manager
	probe                        *privateProviderProbe
	privateEnumerationProjection bool
	mu                           sync.Mutex
	handles                      []sessionruntime.DiagnosticOperationHandle
}

func (r *privateAcquisitionRuntime) Metadata(id string, generation uint64) (sessionruntime.SessionMetadata, session.Failure) {
	return r.manager.Metadata(id, generation)
}
func (r *privateAcquisitionRuntime) retainHandle(handle sessionruntime.DiagnosticOperationHandle) {
	if handle == (sessionruntime.DiagnosticOperationHandle{}) {
		return
	}
	r.mu.Lock()
	r.handles = append(r.handles, handle)
	r.mu.Unlock()
}
func (r *privateAcquisitionRuntime) diagnosticHandles() []sessionruntime.DiagnosticOperationHandle {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]sessionruntime.DiagnosticOperationHandle(nil), r.handles...)
}
func (r *privateAcquisitionRuntime) roundTrip(ctx context.Context, request sessionruntime.RoundTripRequest) sessionruntime.RoundTripResult {
	if request.Method == "textDocument/documentSymbol" && r.privateEnumerationProjection {
		request.PrivateNotificationMaxMessages = -1
	}
	if r.probe != nil {
		legacyComposition := (r.probe.version == "v3" || r.probe.version == "v4" || r.probe.version == "v5" || r.probe.version == "v6") && request.Method == "textDocument/documentSymbol"
		if legacyComposition {
			request.CaptureProviderMessageComposition = true
			request.CaptureProviderTransactionObservation = r.probe.version == "v5" || r.probe.version == "v6"
		} else if r.probe.version == "v7" || r.probe.version == "v8" {
			request.CaptureProviderMessageCompositionAllMethods = true
			request.CaptureProviderTransactionObservationAllMethods = true
		}
	}
	result := r.manager.RoundTrip(ctx, request)
	r.retainHandle(result.DiagnosticOperation)
	return result
}
func (r *privateAcquisitionRuntime) observeRoundTrip(method string, configuredMaxMessages int, configuredMaxBytes int64, result sessionruntime.RoundTripResult, decodeErr error) {
	if r.probe == nil {
		return
	}
	if r.probe.version == "v7" || r.probe.version == "v8" {
		composition, compositionPresent := result.ProviderMessageComposition()
		transaction, transactionPresent := result.ProviderTransactionObservation()
		class, cause := "", ""
		if result.Failure != "" {
			class, cause = privateSessionFailureCause(result.Failure)
		} else if result.ServerError != nil {
			class, cause = privateRPCErrorCause(result.ServerError)
		} else if decodeErr != nil {
			class, cause = "DECODE_FAILURE", "DECODE_FAILURE"
		}
		if r.probe.version == "v8" {
			r.probe.observeV8(privateProbePhase(method), class, cause, composition, compositionPresent, transaction, transactionPresent, configuredMaxMessages, configuredMaxBytes, result.Messages, result.Bytes)
		} else {
			r.probe.observeV7(privateProbePhase(method), class, cause, composition, compositionPresent, transaction, transactionPresent, configuredMaxMessages, configuredMaxBytes, result.Messages, result.Bytes)
		}
		return
	}
	if (r.probe.version == "v3" || r.probe.version == "v4" || r.probe.version == "v5" || r.probe.version == "v6") && privateProbePhase(method) == "DOCUMENT_SYMBOL" {
		composition, present := result.ProviderMessageComposition()
		class, cause := "", ""
		if result.Failure != "" {
			class, cause = privateSessionFailureCause(result.Failure)
		} else if result.ServerError != nil {
			class, cause = privateRPCErrorCause(result.ServerError)
		} else if decodeErr != nil {
			class, cause = "DECODE_FAILURE", "DECODE_FAILURE"
		}
		r.probe.observeV3("DOCUMENT_SYMBOL", class, cause, false, composition, present, configuredMaxMessages, configuredMaxBytes, result.Messages, result.Bytes)
		if r.probe.version == "v5" || r.probe.version == "v6" {
			transaction, transactionPresent := result.ProviderTransactionObservation()
			if r.probe.version == "v5" {
				r.probe.observeV5(transaction, transactionPresent)
			} else {
				r.probe.observeV6(transaction, transactionPresent)
			}
		}
		return
	}
	if result.Failure != "" {
		class, cause := privateSessionFailureCause(result.Failure)
		if r.probe.version == "v2" && result.Failure == session.ResourceExhausted {
			r.probe.observeExhaustion(privateProbePhase(method), class, cause, configuredMaxMessages, configuredMaxBytes, result)
		} else {
			r.probe.observe(privateProbePhase(method), class, cause, false)
		}
	} else if result.ServerError != nil {
		class, cause := privateRPCErrorCause(result.ServerError)
		r.probe.observe(privateProbePhase(method), class, cause, false)
	} else if decodeErr != nil {
		r.probe.observe(privateProbePhase(method), "DECODE_FAILURE", "DECODE_FAILURE", false)
	} else {
		r.probe.observeSuccess(false)
	}
}
func (r *privateAcquisitionRuntime) RoundTrip(ctx context.Context, request sessionruntime.RoundTripRequest) sessionruntime.RoundTripResult {
	result := r.roundTrip(ctx, request)
	r.observeRoundTrip(request.Method, request.MaxMessages, request.MaxBytes, result, nil)
	return result
}
func (r *privateAcquisitionRuntime) PrepareDocument(ctx context.Context, request sessionruntime.DocumentRequest) sessionruntime.DocumentResult {
	result := r.manager.PrepareDocument(ctx, request)
	r.retainHandle(result.DiagnosticOperation)
	if r.probe != nil {
		if result.Failure != "" {
			class, cause := privateDocumentFailureCause(result.Failure)
			if r.probe.version == "v8" {
				r.probe.observeV8("DOCUMENT_SUPPLY", class, cause, sessionruntime.ProviderMessageComposition{}, false, sessionruntime.ProviderTransactionObservation{}, false, 0, 0, 0, 0)
			} else {
				r.probe.observe("DOCUMENT_SUPPLY", class, cause, true)
			}
		} else if result.URI != request.URI || result.LanguageID != request.LanguageID {
			r.probe.observe("DOCUMENT_SUPPLY", "ADAPTER_IDENTITY_MISMATCH", "ADAPTER_IDENTITY_MISMATCH", true)
		} else {
			r.probe.observeSuccess(true)
		}
	}
	return result
}
func (r *privateAcquisitionRuntime) Records() []sessionruntime.Record { return r.manager.Records() }
func (r *privateAcquisitionRuntime) SeedCustodyProvenance(sessionID string, generation uint64) (seedbinding.CustodyMode, bool) {
	if provenance, found := r.manager.SeedCustodyProvenance(sessionID, generation); found {
		return provenance, true
	}
	// This private wrapper is constructed only after the CLI has read the caller's
	// bounded local manifest and workspace and started that exact managed session.
	return seedbinding.CallerAssertedLocal, true
}

type traceAcquisitionInput struct {
	manifest acquisitionops.Manifest
	seeds    seedformat.File
}

// initializedAcquisitionSession is the least-authority view available while one
// exact managed language-server session is ready. The concrete runtime and its
// manager remain private to runInitializedAcquisitionSession.
type initializedAcquisitionSession interface {
	SessionID() string
	Generation() uint64
	PrepareDocument(context.Context, sessionruntime.DocumentRequest) sessionruntime.DocumentResult
	DocumentSymbols(context.Context, lsp.DocumentSymbolParams) ([]lsp.DocumentSymbol, error)
	Execute(context.Context, operation.Request) (operation.Result, *operation.Failure)
}

type initializedAcquisitionRuntime struct {
	*privateAcquisitionRuntime
	ctx                  context.Context
	sessionID            string
	generation           uint64
	requestTimeout       time.Duration
	attemptID            manageddiagnostic.StartupAttemptID
	diagnosticGeneration sessionruntime.DiagnosticGenerationHandle
}

func (r *initializedAcquisitionRuntime) SessionID() string  { return r.sessionID }
func (r *initializedAcquisitionRuntime) Generation() uint64 { return r.generation }
func (r *initializedAcquisitionRuntime) WorkspaceRoot(sessionID string, generation uint64) (string, bool) {
	return r.manager.WorkspaceRoot(sessionID, generation)
}
func (r *initializedAcquisitionRuntime) SessionLanguageID(sessionID string, generation uint64) (string, bool) {
	return r.manager.SessionLanguageID(sessionID, generation)
}
func (r *initializedAcquisitionRuntime) PrepareDocument(ctx context.Context, request sessionruntime.DocumentRequest) sessionruntime.DocumentResult {
	request.SessionID, request.Generation = r.sessionID, r.generation
	return r.privateAcquisitionRuntime.PrepareDocument(ctx, request)
}
func (r *initializedAcquisitionRuntime) DocumentSymbols(ctx context.Context, params lsp.DocumentSymbolParams) ([]lsp.DocumentSymbol, error) {
	client := productionDiscoveryClient{runtime: r.privateAcquisitionRuntime, sessionID: r.sessionID, generation: r.generation, timeout: r.requestTimeout}
	return client.DocumentSymbols(ctx, params)
}
func (r *initializedAcquisitionRuntime) Execute(ctx context.Context, request operation.Request) (operation.Result, *operation.Failure) {
	return acquisitionops.NewExecutor(r.privateAcquisitionRuntime).Execute(ctx, request)
}

type initializedAcquisitionRunnerConfig struct {
	parent                       context.Context // nil preserves ordinary acquisition lifetime
	manager                      *sessionruntime.Manager
	privateEnumerationProjection bool
	start                        sessionruntime.StartRequest
	timeout                      time.Duration
	requestTimeout               time.Duration
	readinessTimeout             time.Duration
	diagnosticRoot               string
	diagnosticSelector           string
	stderr                       io.Writer
	observeStart                 func(sessionruntime.StartResult)
	observeStop                  func(session.LifecycleResult)
	shutdownManagedByCaller      bool   // private Census inventory owns the one join
	joinAfterStop                func() // private join before startup context cancellation
	providerProbe                *privateProviderProbe

	privateShutdownResponseTimeout time.Duration // private Census only; zero preserves ordinary Stop
}

// Construct a fresh typed allowance for this original Manager's Stop, never an
// accepted deadline or an owner reconstructed from a detached lifecycle receipt.
func (cfg initializedAcquisitionRunnerConfig) stop(ctx context.Context, id string) session.LifecycleResult {
	if cfg.privateShutdownResponseTimeout == 0 {
		return cfg.manager.Stop(ctx, id, "public-acquisition-cli")
	}
	if cfg.privateShutdownResponseTimeout < 0 || cfg.privateShutdownResponseTimeout > 2*time.Second {
		return session.LifecycleResult{Failure: session.LifecycleConflict}
	}
	budget, err := sessionruntime.NewShutdownResponseBudgetPrivateV2(cfg.privateShutdownResponseTimeout)
	if err != nil {
		return session.LifecycleResult{Failure: session.LifecycleConflict}
	}
	return cfg.manager.StopWithShutdownResponseBudgetPrivateV2(ctx, id, "public-acquisition-cli", budget)
}

func productionInitializedAcquisitionRunnerConfig(timeout, requestTimeout time.Duration) initializedAcquisitionRunnerConfig {
	return initializedAcquisitionRunnerConfig{timeout: timeout, requestTimeout: requestTimeout, readinessTimeout: timeout}
}

func (cfg initializedAcquisitionRunnerConfig) effectiveReadinessTimeout() time.Duration {
	if cfg.readinessTimeout > 0 {
		return cfg.readinessTimeout
	}
	return cfg.requestTimeout
}

func runInitializedAcquisitionSession(cfg initializedAcquisitionRunnerConfig, callback func(context.Context, initializedAcquisitionSession) int) int {
	fail := func(err error) int { fmt.Fprintln(cfg.stderr, err); return 1 }
	parent := cfg.parent
	if parent == nil {
		parent = context.Background()
	}
	ctx, cancel := signal.NotifyContext(parent, os.Interrupt)
	defer cancel()
	ctx, deadlineCancel := context.WithTimeout(ctx, cfg.timeout)
	defer deadlineCancel()
	started := cfg.manager.Start(ctx, cfg.start)
	if cfg.observeStart != nil {
		cfg.observeStart(started)
	}
	if cfg.diagnosticRoot != "" {
		defer func() {
			generation := manageddiagnostic.QueryResult{Status: manageddiagnostic.QueryUnavailable}
			if started.SessionID != "" && started.Generation > 0 {
				generation = cfg.manager.Diagnostics(started.SessionID, started.Generation)
			}
			_, _ = (manageddiagnostic.StartupDiagnosticSink{Root: cfg.diagnosticRoot, Selector: cfg.diagnosticSelector}).Finalize(cfg.manager.GetStartupAttempt(started.AttemptID), generation)
		}()
	}
	if started.Failure != "" {
		return fail(fmt.Errorf("managed startup: %s", started.Failure))
	}
	defer func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		stopped := cfg.stop(cleanup, started.SessionID)
		if cfg.observeStop != nil {
			cfg.observeStop(stopped)
		}
		if stopped.Failure != "" {
			fmt.Fprintln(cfg.stderr, "managed cleanup:", stopped.Failure)
		}
		if cfg.shutdownManagedByCaller && cfg.joinAfterStop != nil {
			cfg.joinAfterStop()
		}
		if !cfg.shutdownManagedByCaller {
			if err := cfg.manager.Shutdown(cleanup); err != nil {
				fmt.Fprintln(cfg.stderr, "managed cleanup:", err)
			}
		}
	}()
	pending := cfg.manager.BeginReadiness(ctx, started.SessionID, started.Generation, time.Now().Add(cfg.effectiveReadinessTimeout()))
	ready, ok := cfg.manager.WaitReadiness(ctx, pending.ID)
	if !ok || ready.State != sessionruntime.ReadinessReady {
		return fail(fmt.Errorf("managed readiness: %s", ready.Failure))
	}
	privateRuntime := &privateAcquisitionRuntime{manager: cfg.manager, probe: cfg.providerProbe, privateEnumerationProjection: cfg.privateEnumerationProjection}
	privateRuntime.retainHandle(ready.DiagnosticOperation)
	return callback(ctx, &initializedAcquisitionRuntime{privateAcquisitionRuntime: privateRuntime, ctx: ctx, sessionID: started.SessionID, generation: started.Generation, requestTimeout: cfg.requestTimeout, attemptID: started.AttemptID, diagnosticGeneration: started.DiagnosticGeneration})
}

func runAcquisitionVersion(mode, version string, args []string, stdout, stderr io.Writer) int {
	return runAcquisitionVersionInternal(mode, version, args, stdout, stderr, nil, false, nil)
}

func validateAcquisitionVersion(mode, version string, args []string) int {
	code, _ := validateAcquisitionVersionPlan(mode, version, args)
	return code
}

func validateAcquisitionVersionPlan(mode, version string, args []string) (int, bool) {
	var help bool
	code := runAcquisitionVersionInternal(mode, version, args, io.Discard, io.Discard, nil, true, &help)
	return code, help
}

func runTraceAcquisition(mode, version string, args []string, stdout, stderr io.Writer, trace traceAcquisitionInput) int {
	return runAcquisitionVersionInternal(mode, version, args, stdout, stderr, &trace, false, nil)
}

func runAcquisitionVersionInternal(mode, version string, args []string, stdout, stderr io.Writer, trace *traceAcquisitionInput, validateOnly bool, help *bool) int {
	fail := func(err error) int { fmt.Fprintln(stderr, err); return 1 }
	fs := flag.NewFlagSet(mode+" v2", flag.ContinueOnError)
	fs.SetOutput(stderr)
	for _, arg := range args {
		if arg == "--help" || arg == "-h" {
			fs.SetOutput(os.Stdout)
			break
		}
	}
	var c sliceConfig
	var profile profileFlags
	var manifestPath, outputVersion, groupBy, artifactStorePath string
	var seedFiles stringsFlag
	var communitySeed uint64
	var pageRankTopK, hubTopK int
	var diagnosticRoot, diagnosticSelector string
	var bindingRoot, bindingSelector string
	var requestDiagnosticRoot, requestDiagnosticSelector string
	fs.StringVar(&c.workspace, "workspace", "", "host workspace path")
	fs.StringVar(&c.command, "server", "", "trusted language server executable")
	fs.StringVar(&profile.Name, "profile", "", "named server profile")
	fs.StringVar(&profile.ConfigPath, "config", "", "profile configuration")
	fs.Var(&c.args, "server-arg", "server argument")
	fs.Var(&c.env, "server-env", "server environment KEY=VALUE")
	fs.Var(&c.fromFiles, "from-file", "repeatable source file or directory for automatic callable-symbol discovery (production V5 slice only)")
	fs.Var(&c.includes, "include", "repeatable workspace-relative gitignore-style path pattern for automatic discovery")
	fs.Var(&c.excludes, "exclude", "repeatable workspace-relative gitignore-style path pattern; excludes take precedence")
	fs.Var(&seedFiles, "seed-file", "repeatable complete lsp-trace.seeds.v2 replay file (production V5 slice only)")
	fs.StringVar(&c.languageID, "language-id", "", "runtime default document language")
	fs.StringVar(&manifestPath, "seed-manifest", "", "versioned v2 acquisition manifest file; no inline selector/limit overrides; native slice starts each direction independently at admitted roots (depth 0 skips)")
	fs.StringVar(&outputVersion, "output-version", "", "managed output version; native-acquisition-record.v1 or native-retained-manifest.v1 requires v3 slice and --artifact-store")
	fs.StringVar(&artifactStorePath, "artifact-store", "", "host-pinned private immutable native acquisition and source-object store")
	fs.StringVar(&c.output, "output", "", "immutable graph output selector")
	fs.StringVar(&groupBy, "group-by", "", "optional post-acquisition grouping: leiden or none")
	fs.Uint64Var(&communitySeed, "community-seed", 0, "Leiden deterministic community seed")
	fs.IntVar(&pageRankTopK, "pagerank-top-k", 0, "mandatory positive grouped PageRank result count")
	fs.IntVar(&hubTopK, "hub-top-k", 0, "mandatory positive grouped hub result count")
	fs.StringVar(&diagnosticRoot, "private-startup-diagnostic-root", "", "caller-approved private diagnostic root")
	fs.StringVar(&diagnosticSelector, "private-startup-diagnostic-selector", "", "safe relative startup diagnostic selector")
	fs.StringVar(&bindingRoot, "private-seed-binding-root", "", "caller-approved seed-binding root (v3 only)")
	fs.StringVar(&bindingSelector, "private-seed-binding-selector", "", "safe relative seed-binding selector (v3 only)")
	fs.StringVar(&requestDiagnosticRoot, "private-request-diagnostic-root", "", "caller-approved private request diagnostic root (v3 only)")
	fs.StringVar(&requestDiagnosticSelector, "private-request-diagnostic-selector", "", "safe relative private request diagnostic selector (v3 only)")
	fs.BoolVar(&c.pretty, "pretty", false, "indent outer JSON without changing embedded graph bytes")
	if err := fs.Parse(args); err != nil {
		if help != nil {
			*help = errors.Is(err, flag.ErrHelp)
		}
		return 1
	}
	explicit := map[string]bool{}
	fs.Visit(func(f *flag.Flag) { explicit[f.Name] = true })
	grouped := groupBy != "" && groupBy != "none"
	if mode == "slice" && version == "v3" && outputVersion == "" {
		outputVersion = graphprovenance.NativeRecordFormat
	}
	wantsNative := outputVersion == graphprovenance.NativeRecordFormat
	if mode == "slice" && version == "v3" && !wantsNative && outputVersion != retainedmanifest.VersionV2 {
		return fail(fmt.Errorf("embedded mixed output retired; select native-acquisition-record.v1 or native-retained-manifest.v1"))
	}
	if wantsNative && (mode != "slice" || version != "v3" || artifactStorePath == "") {
		return fail(fmt.Errorf("native output requires v3 slice and --artifact-store"))
	}
	if wantsNative && c.pretty {
		return fail(fmt.Errorf("native parent output preserves exact stored bytes; --pretty is unavailable"))
	}
	wantsReference := outputVersion == retainedmanifest.VersionV2
	if wantsReference && (mode != "slice" || version != "v3" || grouped || artifactStorePath == "") {
		return fail(fmt.Errorf("reference output requires acquisition-version v3 slice, --artifact-store and no grouping"))
	}
	if artifactStorePath != "" && !wantsReference && !wantsNative {
		return fail(fmt.Errorf("--artifact-store requires explicit reference output"))
	}
	if groupBy != "" && groupBy != "none" && groupBy != "leiden" {
		return fail(fmt.Errorf("unsupported --group-by %q", groupBy))
	}
	if grouped && (mode != "slice" || version != "v3" || !wantsNative || c.output == "" || !explicit["community-seed"] || pageRankTopK < 1 || hubTopK < 1) {
		return fail(fmt.Errorf("--group-by leiden requires slice acquisition v3, native-acquisition-record.v1, --artifact-store, --output, --community-seed, and positive --pagerank-top-k and --hub-top-k"))
	}
	if !grouped && (explicit["community-seed"] || explicit["pagerank-top-k"] || explicit["hub-top-k"]) {
		return fail(fmt.Errorf("community options require --group-by leiden"))
	}
	discoverSeeds := len(c.fromFiles) > 0
	replaySeeds := len(seedFiles) > 0
	traceSeeds := trace != nil
	inputModes := 0
	for _, active := range []bool{manifestPath != "", discoverSeeds, replaySeeds, traceSeeds} {
		if active {
			inputModes++
		}
	}
	if fs.NArg() != 0 || c.workspace == "" || inputModes != 1 {
		return fail(fmt.Errorf("v2 requires --workspace and exactly one of --seed-manifest, production V5 slice --from-file, or production V5 slice --seed-file with no positional arguments"))
	}
	if replaySeeds && (mode != "slice" || version != "v3" || !wantsNative) {
		return fail(fmt.Errorf("--seed-file replay requires native slice output"))
	}
	if traceSeeds && (mode != "slice" || version != "v3" || !wantsNative) {
		return fail(fmt.Errorf("internal trace acquisition requires native slice v3 output"))
	}
	if !discoverSeeds && (len(c.includes) > 0 || len(c.excludes) > 0) {
		return fail(fmt.Errorf("--include and --exclude require automatic discovery with --from-file"))
	}
	if discoverSeeds && (mode != "slice" || version != "v3" || !wantsNative) {
		return fail(fmt.Errorf("--from-file automatic discovery requires native slice output"))
	}
	requestDiagnosticsRequested := requestDiagnosticRoot != "" || requestDiagnosticSelector != ""
	if requestDiagnosticsRequested && (version != "v3" || requestDiagnosticRoot == "" || requestDiagnosticSelector == "") {
		return fail(fmt.Errorf("private request diagnostics require v3 and one rooted selector pair"))
	}
	if profile.ConfigPath != "" && profile.Name == "" {
		return fail(fmt.Errorf("--config requires --profile"))
	}
	if (diagnosticRoot == "") != (diagnosticSelector == "") {
		return fail(fmt.Errorf("private startup diagnostic root and selector must be supplied together"))
	}
	bindingRequested := bindingRoot != "" || bindingSelector != ""
	if bindingRequested && (version != "v3" || bindingRoot == "" || bindingSelector == "") {
		return fail(fmt.Errorf("private seed binding requires v3 and one rooted selector pair"))
	}
	if validateOnly {
		return 0
	}
	var artifactStore *publication.Root
	if wantsReference || wantsNative {
		var err error
		artifactStore, err = publication.OpenRoot(artifactStorePath)
		if err != nil {
			return fail(err)
		}
		defer artifactStore.Close()
		if err := artifactStore.ValidatePrivate(); err != nil {
			return fail(err)
		}
	}
	if outputVersion != graphprovenance.VersionV5 && !wantsReference && !wantsNative {
		fmt.Fprintf(stderr, "DEPRECATED: Graph Provenance %s production is deprecated; migrate new production to source-qualified Graph Provenance V5. Historical readers, replay, and validation remain supported.\n", strings.ToUpper(version))
	}
	op := acquisitionops.Slice
	if mode == "incoming" {
		op = acquisitionops.Incoming
	}
	if version == "v3" {
		op = acquisitionops.SliceV3
		if mode == "incoming" {
			op = acquisitionops.IncomingV3
		}
	}
	var manifest acquisitionops.Manifest
	var custodySeedFile seedformat.File
	var traceSeedFile seedformat.File
	var requestPolicy []byte
	var sources []resolvedSliceSource
	var discoveryCounts discoveryAccounting
	var err error
	if discoverSeeds {
		_, _, sources, discoveryCounts, err = resolveSliceSourcesWithAccounting(c)
		if err != nil {
			if discoveryCounts.FilesEnumerated > 0 {
				fmt.Fprintln(stderr, formatDiscoveryAccounting(discoveryCounts))
			}
			return fail(err)
		}
		defaults := defaultDiscoveryLimits()
		placeholder := seedformat.File{SchemaVersion: seedformat.Version, CoordinateConvention: seedformat.CoordinateConvention, Seeds: []seedformat.Seed{{Type: seedformat.PositionType, Position: &seedformat.Position{Label: "root", Path: sources[0].path, Line: 1, Column: 1}}}}
		manifest, err = seedformat.Translate(placeholder, seedformat.TranslateOptions{Workspace: c.workspace, Limits: defaults, TopmostSiblings: true})
		if err != nil {
			return fail(err)
		}
	} else if replaySeeds {
		combined := seedformat.File{SchemaVersion: seedformat.Version, CoordinateConvention: seedformat.CoordinateConvention}
		for _, seedPath := range seedFiles {
			seedRoot, openErr := os.OpenRoot(filepath.Dir(seedPath))
			if openErr != nil {
				return fail(fmt.Errorf("read --seed-file: %w", openErr))
			}
			raw, readErr := source.ReadRegularInputBounded(seedRoot, filepath.Base(seedPath), seedformat.MaxInputBytes)
			seedRoot.Close()
			if readErr != nil {
				return fail(fmt.Errorf("read --seed-file: %w", readErr))
			}
			decoded, decodeErr := seedformat.Decode(raw, c.workspace)
			if decodeErr != nil {
				return fail(fmt.Errorf("invalid --seed-file %q: %w", seedPath, decodeErr))
			}
			combined.Seeds = append(combined.Seeds, seedformat.WithEffectiveDepths(decoded)...)
		}
		custodySeedFile = combined
		manifest, err = seedformat.Translate(combined, seedformat.TranslateOptions{Workspace: c.workspace, Limits: defaultDiscoveryLimits(), TopmostSiblings: true})
		if err != nil {
			return fail(fmt.Errorf("invalid --seed-file replay: %w", err))
		}
		requestPolicy, _ = json.Marshal(manifest)
	} else if traceSeeds {
		manifest = trace.manifest
		traceSeedFile = trace.seeds
		requestPolicy, _ = json.Marshal(manifest)
	} else {
		// Bounded regular-file input: no FIFO or unbounded ReadAll, no MCP path analogue.
		manifestRoot, openErr := os.OpenRoot(filepath.Dir(manifestPath))
		if openErr != nil {
			return fail(openErr)
		}
		var readErr error
		requestPolicy, readErr = source.ReadRegularInputBounded(manifestRoot, filepath.Base(manifestPath), acquisitionops.MaxInputBytes)
		manifestRoot.Close()
		if readErr != nil {
			return fail(readErr)
		}
		manifest, err = acquisitionops.DecodeManifest(requestPolicy, op)
		if err != nil {
			return fail(err)
		}
	}
	// Preserve selector presence through preflight. An omitted selector is routed
	// after acquisition: omission-free results use exact V3, while results that
	// carry omissions use V4. Only an explicitly selected legacy format refuses
	// topmost-sibling acquisition before runtime.
	explicitLegacyOutput := outputVersion == graphprovenance.VersionV2 || outputVersion == graphprovenance.VersionV3
	if explicitLegacyOutput && manifest.Expansion.TopmostSiblings {
		return fail(fmt.Errorf("output version %q cannot represent topmost-sibling acquisition omissions", outputVersion))
	}
	if outputVersion == graphprovenance.VersionV5 && (version != "v3" || (!manifest.Expansion.TopmostSiblings && !traceSeeds)) {
		return fail(fmt.Errorf("graph-provenance v5 output requires acquisition-version v3 and expansion.topmost_siblings=true"))
	}
	if outputVersion == graphprovenance.VersionV4 && version != "v3" {
		return fail(fmt.Errorf("graph-provenance v4 output requires acquisition-version v3"))
	}
	effective, err := manifest.Request(op)
	if err != nil {
		return fail(err)
	}
	if err := applySliceProfile(&c, profile, explicitServerFields(fs)); err != nil {
		return fail(err)
	}
	if c.command == "" {
		return fail(fmt.Errorf("--server or --profile is required"))
	}
	for _, entry := range c.env {
		key, _, ok := strings.Cut(entry, "=")
		if !ok || key == "" {
			return fail(fmt.Errorf("invalid --server-env"))
		}
	}
	workspace, err := filepath.Abs(c.workspace)
	if err != nil {
		return fail(err)
	}
	command, err := exec.LookPath(c.command)
	if err != nil {
		if diagnosticRoot == "" {
			return fail(err)
		}
		// Opted-in startup diagnostics require manager-owned attempt identity even
		// when execution is not attempted successfully. Do not claim a start.
		command = c.command
	}
	command, err = filepath.Abs(command)
	if err != nil {
		return fail(err)
	}
	selected, err := runtimeprofile.Validate(runtimeprofile.Selector{TrustDomain: "public-acquisition", Workspace: workspace, Profile: "cli", EnvironmentReference: "cli"})
	if err != nil {
		return fail(err)
	}
	supervisor, err := managedprocess.NewForegroundSupervisor(managedprocess.Options{StderrLimit: 4096, GracePeriod: 100 * time.Millisecond})
	if err != nil {
		return fail(err)
	}
	const privateMaxRecords = 64
	const privateMaxBytes = 64 << 10
	var diagnosticStore *manageddiagnostic.Store
	if diagnosticRoot != "" || requestDiagnosticsRequested {
		diagnosticStore = manageddiagnostic.NewStore(manageddiagnostic.Bounds{MaxRecords: manageddiagnostic.StartupDiagnosticsMaxRecords, MaxBytes: manageddiagnostic.StartupDiagnosticsMaxBytes})
	}
	var binding *seedbinding.Manifest
	var bindingRevision seedbinding.RevisionAuthority
	if bindingRequested {
		bindingBytes, readErr := readPrivateSeedInput(bindingRoot, bindingSelector)
		if readErr != nil {
			return fail(fmt.Errorf("seed binding unavailable"))
		}
		decode := seedbinding.DecodeV2
		if version == "v3" {
			decode = seedbinding.DecodeV3
		}
		decoded, decodeErr := decode(bindingBytes)
		if decodeErr != nil {
			return fail(fmt.Errorf("seed binding invalid"))
		}
		binding = &decoded
		if decoded.CustodyMode != seedbinding.CallerAssertedLocal {
			bindingRevision = seedbinding.HostReceiptAuthority{}
		}
	}
	manager, err := sessionruntime.New(sessionruntime.Config{Limits: sessionruntime.Limits{MaxSessions: 1, MaxRequests: 128, MaxChildren: 2, MaxCancels: 2, MaxTombstones: 128, MaxObservations: 64}, Starter: sessionruntime.ManagedStarter{Manager: supervisor}, Diagnostics: diagnosticStore, SeedRevisionAuthority: bindingRevision})
	if err != nil {
		return fail(err)
	}
	var providerIdentity seedbinding.ProviderIdentity
	if binding != nil {
		providerIdentity = seedbinding.ProviderIdentity{
			Class: binding.Validator.Class, Authority: binding.Validator.Authority, Name: binding.Validator.Name, Version: binding.Validator.Version,
			ExecutableSHA256: binding.Validator.ExecutableSHA256, PayloadSHA256: binding.Validator.PayloadSHA256, ConfigSHA256: binding.Validator.ConfigSHA256,
		}
	}
	runnerConfig := productionInitializedAcquisitionRunnerConfig(effective.Limits.Timeout, effective.Limits.RequestTimeout)
	runnerConfig.manager = manager
	runnerConfig.start = sessionruntime.StartRequest{Profile: runtimeprofile.Resolve(selected), LanguageID: c.languageID, SeedBinding: binding, ProviderIdentity: providerIdentity, Process: managedprocess.Spec{Path: command, Args: c.args, Dir: workspace, Env: append(os.Environ(), c.env...)}}
	runnerConfig.diagnosticRoot, runnerConfig.diagnosticSelector, runnerConfig.stderr = diagnosticRoot, diagnosticSelector, stderr
	return runInitializedAcquisitionSession(runnerConfig, func(ctx context.Context, managed initializedAcquisitionSession) int {
		runtime := managed.(*initializedAcquisitionRuntime)
		privateRuntime := runtime.privateAcquisitionRuntime
		startedSessionID, startedGeneration := managed.SessionID(), managed.Generation()
		var tracePrepared *sessionruntime.DocumentResult
		if traceSeeds && len(traceSeedFile.Seeds) == 1 && traceSeedFile.Seeds[0].Type == seedformat.SymbolType {
			seed := traceSeedFile.Seeds[0].Symbol
			locator := manifest.Root.Locator
			prepared := manager.PrepareDocument(ctx, sessionruntime.DocumentRequest{SessionID: startedSessionID, Generation: startedGeneration, URI: locator.URI, LanguageID: c.languageID, CaptureSupply: true})
			tracePrepared = &prepared
			privateRuntime.retainHandle(prepared.DiagnosticOperation)
			if prepared.Failure != "" {
				return fail(fmt.Errorf("trace symbol document supply: %s", prepared.Failure))
			}
			client := productionDiscoveryClient{runtime: privateRuntime, sessionID: startedSessionID, generation: startedGeneration, timeout: effective.Limits.RequestTimeout}
			var symbols []lsp.DocumentSymbol
			if err := client.call(ctx, "textDocument/documentSymbol", lsp.DocumentSymbolParams{TextDocument: lsp.TextDocumentIdentifier{URI: locator.URI}}, &symbols); err != nil {
				return fail(fmt.Errorf("trace exact symbol lookup: %w", err))
			}
			stack := append([]lsp.DocumentSymbol(nil), symbols...)
			matches := []lsp.DocumentSymbol{}
			for len(stack) > 0 {
				symbol := stack[len(stack)-1]
				stack = stack[:len(stack)-1]
				if symbol.Name == seed.Symbol {
					matches = append(matches, symbol)
				}
				stack = append(stack, symbol.Children...)
			}
			sort.Slice(matches, func(i, j int) bool {
				a, b := matches[i].SelectionRange.Start, matches[j].SelectionRange.Start
				return a.Line < b.Line || (a.Line == b.Line && a.Character < b.Character)
			})
			if len(matches) != 1 {
				shown := len(matches)
				if shown > 8 {
					shown = 8
				}
				fmt.Fprintf(stderr, "trace exact symbol %q: total=%d omitted=%d\n", seed.Symbol, len(matches), len(matches)-shown)
				for _, candidate := range matches[:shown] {
					fmt.Fprintf(stderr, "candidate: %s:%d:%d\n", seed.Path, candidate.SelectionRange.Start.Line+1, candidate.SelectionRange.Start.Character+1)
				}
				if len(matches) > 1 {
					fmt.Fprintln(stderr, "ambiguous exact symbol; use --at PATH:LINE:COLUMN to disambiguate")
				}
				return 1
			}
		}
		if discoverSeeds {
			client := productionDiscoveryClient{runtime: privateRuntime, sessionID: startedSessionID, generation: startedGeneration, timeout: effective.Limits.RequestTimeout}
			discoveries, counts, censusErr := censusSelectedDiscoverySources(sources, discoveryCounts,
				func(sourceFile resolvedSliceSource) error {
					prepared := manager.PrepareDocument(ctx, sessionruntime.DocumentRequest{SessionID: startedSessionID, Generation: startedGeneration, URI: sourceFile.uri, LanguageID: sourceFile.lang})
					privateRuntime.retainHandle(prepared.DiagnosticOperation)
					if prepared.Failure != "" {
						return fmt.Errorf("document supply failed")
					}
					return nil
				},
				func(sourceFile resolvedSliceSource) slicer.Discovery {
					return slicer.Discover(ctx, client, sourceFile.uri, slicer.Options{DownDepth: 0, MaxNodes: 0})
				})
			discoveryCounts = counts
			fmt.Fprintln(stderr, formatDiscoveryAccounting(discoveryCounts))
			if censusErr != nil {
				return fail(censusErr)
			}
			seedFile, _, discoveryErr := canonicalDiscoveredSeeds(c.workspace, sources, discoveries)
			if discoveryErr != nil {
				return fail(discoveryErr)
			}
			custodySeedFile = seedFile
			manifest, discoveryErr = seedformat.Translate(seedFile, seedformat.TranslateOptions{Workspace: c.workspace, Limits: defaultDiscoveryLimits(), TopmostSiblings: true})
			if discoveryErr != nil {
				return fail(discoveryErr)
			}
			requestPolicy, _ = json.Marshal(manifest)
		}
		requestInput := acquisitionops.Input{SessionID: startedSessionID, Generation: startedGeneration, SeedManifest: manifest, OutputVersion: outputVersion}
		input, _ := json.Marshal(requestInput)
		finalizeRequestDiagnostics := func(public []byte) {
			if !requestDiagnosticsRequested {
				return
			}
			handles := privateRuntime.diagnosticHandles()
			sourceSet, certified := manager.DiagnosticSnapshotSetFor(runtime.attemptID, runtime.diagnosticGeneration, handles, requestlifecycle.MaxRecords)
			var privateErr error
			reason := "SOURCE_UNCERTIFIED"
			if !certified {
				privateErr = fmt.Errorf("private lifecycle source unavailable")
			} else {
				reason = "PROJECTION_REJECTED"
				privateRaw, projectionErr := requestlifecycle.ProjectRuntime(sourceSet, public, "")
				privateErr = projectionErr
				if privateErr == nil {
					reason = "PUBLICATION_REJECTED"
					privateErr = manageddiagnostic.PublishHardened(requestDiagnosticRoot, requestDiagnosticSelector, privateRaw, func(raw []byte) error {
						_, verifyErr := requestlifecycle.Verify(raw, public)
						return verifyErr
					})
				}
			}
			if privateErr != nil {
				fmt.Fprintln(stderr, "private request diagnostics unavailable:", reason)
				if reason == "PUBLICATION_REJECTED" {
					fmt.Fprintln(stderr, "private diagnostic publication remediation:", privateErr)
				}
			}
		}
		requestID := "cli-acquisition"
		request := operation.Request{Name: op, RequestID: requestID, Input: input, ArtifactStore: artifactStore}
		var result operation.Result
		var failed *operation.Failure
		if traceSeeds {
			admittedSeeds := traceSeedFile
			admittedSeeds.Seeds = append([]seedformat.Seed(nil), traceSeedFile.Seeds...)
			targets := append([]acquisitionops.Target{manifest.Root}, manifest.RequiredTargets...)
			for i := range admittedSeeds.Seeds {
				if admittedSeeds.Seeds[i].Position != nil {
					position := *admittedSeeds.Seeds[i].Position
					position.Label = targets[i].ID
					admittedSeeds.Seeds[i].Position = &position
				}
			}
			seedSpec, marshalErr := seedformat.EncodeCanonical(admittedSeeds, c.workspace)
			if marshalErr != nil {
				return fail(marshalErr)
			}
			if tracePrepared != nil {
				result, failed = acquisitionorchestration.ExecuteExplicitTracePrepared(ctx, privateRuntime, request, seedSpec, *tracePrepared)
			} else {
				result, failed = acquisitionorchestration.ExecuteExplicitTrace(ctx, privateRuntime, request, seedSpec)
			}
		} else if replaySeeds {
			seedSpec, marshalErr := seedformat.EncodeCanonical(custodySeedFile, c.workspace)
			if marshalErr != nil {
				return fail(marshalErr)
			}
			result, failed = acquisitionorchestration.ExecuteSeedFile(ctx, privateRuntime, request, seedSpec)
		} else if discoverSeeds {
			seedSpec, marshalErr := seedformat.EncodeCanonical(custodySeedFile, c.workspace)
			if marshalErr != nil {
				return fail(marshalErr)
			}
			result, failed = acquisitionorchestration.ExecuteAutomaticFile(ctx, privateRuntime, request, seedSpec)
		} else {
			result, failed = acquisitionorchestration.ExecuteLegacyManifest(ctx, privateRuntime, request)
		}
		if failed != nil {
			projectionFailure := outputVersion == graphprovenance.VersionV5 && failed.Code == "OUTPUT_VALIDATION_FAILED" && failed.Err != nil && failed.Err.Error() == "topmost sibling expansion produced no exact relations"
			if requestDiagnosticsRequested && projectionFailure {
				failureDiagnosticPublished := false
				failureDiagnosticStage := "PUBLIC_ARTIFACT_UNAVAILABLE"
				var failurePublicationErr error
				handles := privateRuntime.diagnosticHandles()
				sourceSet, certified := manager.DiagnosticSnapshotSetFor(runtime.attemptID, runtime.diagnosticGeneration, handles, projectionfailure.MaxRecords)
				if certified {
					privateRaw, projectionErr := projectionfailure.Project(sourceSet, projectionfailure.Request{
						Operation: mode + "-v3", RequestPolicy: requestPolicy,
						Stage: "GRAPH_PROVENANCE_V5_PROJECTION", Code: failed.Code, MismatchReason: "NO_EXACT_TOPMOST_SIBLING_RELATIONS",
					})
					if projectionErr == nil {
						failureDiagnosticStage = "PRIVATE_PUBLICATION_REJECTED"
						projectionErr = manageddiagnostic.PublishHardened(requestDiagnosticRoot, requestDiagnosticSelector, privateRaw, projectionfailure.Validate)
						failurePublicationErr = projectionErr
					} else {
						failureDiagnosticStage = "PRIVATE_PROJECTION_REJECTED"
					}
					failureDiagnosticPublished = projectionErr == nil
				}
				if !failureDiagnosticPublished {
					fmt.Fprintf(stderr, "private request diagnostics unavailable: %s; PUBLIC_ARTIFACT_UNAVAILABLE; lifecycle diagnostics require successful public artifact bytes for integrity binding\n", failureDiagnosticStage)
					if failurePublicationErr != nil {
						fmt.Fprintln(stderr, "private diagnostic publication remediation:", failurePublicationErr)
					}
				}
			} else if len(result.Artifact) > 0 {
				finalizeRequestDiagnostics(result.Artifact)
			} else if requestDiagnosticsRequested {
				fmt.Fprintln(stderr, "private request diagnostics unavailable: PUBLIC_ARTIFACT_UNAVAILABLE; lifecycle diagnostics require successful public artifact bytes for integrity binding")
			}
			return fail(failed)
		}
		data := result.Artifact
		if c.pretty {
			var pretty bytes.Buffer
			if err := json.Indent(&pretty, data, "", "  "); err != nil {
				return fail(err)
			}
			data = append(pretty.Bytes(), '\n')
		}
		if c.output != "" {
			admit := admitAcquisitionV2
			if version == "v3" {
				admit = admitAcquisitionV3
			}
			if outputVersion == graphprovenance.VersionV5 {
				admit = admitAcquisitionV5
			}
			if wantsNative {
				admit = func(raw []byte) error {
					_, err := graphprovenance.OpenNativeRecordBytes(ctx, artifactStore, raw, graphprovenance.NativeRetentionLimits{}, nil)
					return err
				}
			}
			if wantsReference {
				admit = func(raw []byte) error {
					_, err := retainedresolver.NewNativeResolution(ctx, artifactStore, raw, nil, retainedresolver.Dependencies{}, nil)
					return err
				}
			}
			err = publishValidatedBundleContext(ctx, c.output, data, admit)
			if err == nil {
				err = ctx.Err()
			}
		} else {
			// Delivery decision precedes Write; cancellation cannot preempt IO.
			if err = ctx.Err(); err == nil {
				_, err = stdout.Write(data)
			}
		}
		if err != nil {
			return fail(err)
		}
		if grouped {
			if groupErr := deliverAcquisitionGrouping(ctx, programcpresentation.Request{Input: result.Artifact, ArtifactStore: artifactStore, Seed: communitySeed, PageRankTopK: pageRankTopK, HubTopK: hubTopK}, stdout); groupErr != nil {
				return fail(fmt.Errorf("presentation publication: %w", groupErr))
			}
		}
		// Private finalization is secondary. Check cancellation again before the
		// final success decision; already-emitted bytes are not rolled back.
		finalizeRequestDiagnostics(data)
		if err := ctx.Err(); err != nil {
			return fail(err)
		}
		return 0 // Every structurally valid acquisition retains partial outcomes.
	})
}

func readPrivateSeedInput(rootPath, selector string) ([]byte, error) {
	if !filepath.IsAbs(rootPath) || selector == "" || filepath.IsAbs(selector) || filepath.Clean(selector) != selector || selector == ".." || strings.HasPrefix(selector, ".."+string(filepath.Separator)) {
		return nil, fmt.Errorf("unsafe private selector")
	}
	root, err := os.OpenRoot(rootPath)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	return source.ReadRegularInputBounded(root, selector, acquisitionops.MaxInputBytes)
}
