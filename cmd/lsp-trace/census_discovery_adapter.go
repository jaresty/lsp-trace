package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"time"

	"lsp-trace/internal/censusacquisition"
	"lsp-trace/internal/session"
	"lsp-trace/internal/source"
	"lsp-trace/sessionruntime"
)

// censusDiscoveryFailure is the closed package-main error boundary for source
// census discovery. It intentionally carries no wrapped error or path.
type censusDiscoveryFailure struct {
	Stage censusFailureStage
	Code  censusFailureCode
}

func (e censusDiscoveryFailure) Error() string { return string(e.Stage) + ":" + string(e.Code) }

// initializedCensusDiscoverySession is the least-authority initialized-session
// surface needed by the production discovery adapter.
type initializedCensusDiscoverySession interface {
	SessionID() string
	Generation() uint64
	PrepareDocument(context.Context, sessionruntime.DocumentRequest) sessionruntime.DocumentResult
}

const (
	censusMaxDiscoveredEntries = 100000
	censusMaxEnumerationWork   = 200000
	censusMaxSourcePathBytes   = 4096
	censusMaxSourceDepth       = 64
)

type censusWorkspaceEnumerator struct {
	workspace         string
	roots             []string
	filters           censusacquisition.Filters
	maxFiles          int
	prunedDirectories []string
}

func (e censusWorkspaceEnumerator) Enumerate(ctx context.Context) ([]censusacquisition.SourceFile, error) {
	roots := append([]string(nil), e.roots...)
	sort.Slice(roots, func(i, j int) bool { return filepath.ToSlash(roots[i]) < filepath.ToSlash(roots[j]) })
	if len(roots) == 0 {
		return []censusacquisition.SourceFile{}, nil
	}
	return censusacquisition.EnumerateWorkspaceContext(ctx, e.workspace, roots, source.LanguageID, e.filters, source.Limits{
		MaxEntries: censusMaxDiscoveredEntries, MaxAccepted: e.maxFiles,
		MaxWork: censusMaxEnumerationWork, MaxPathBytes: censusMaxSourcePathBytes, MaxDepth: censusMaxSourceDepth,
	}, e.prunedDirectories...)
}

type censusRuntimeDocumentSupplier struct {
	runtime initializedCensusDiscoverySession
}

func (s censusRuntimeDocumentSupplier) Supply(ctx context.Context, file censusacquisition.SourceFile) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	result := s.runtime.PrepareDocument(ctx, sessionruntime.DocumentRequest{
		URI: file.URI, LanguageID: file.LanguageID, CaptureSupply: true,
	})
	switch result.Failure {
	case session.SessionPoisoned:
		return censusacquisition.ErrSessionPoisoned
	case session.LifecycleConflict:
		return &censusacquisition.DocumentSupplyFailure{Cause: censusacquisition.ErrLifecycleConflict, LifecycleSubcause: censusacquisition.LifecycleSubcause(result.LifecycleSubcause)}
	}
	if result.Failure != "" || result.URI != file.URI || result.LanguageID != file.LanguageID {
		return errors.New("document supply failed")
	}
	// CaptureSupply forces the runtime to return an owned immutable observation
	// for a new notification. Cached unchanged documents are also successful.
	if result.Supply != nil {
		if result.Supply.URI != file.URI || result.Supply.SessionID != s.runtime.SessionID() || result.Supply.Generation != s.runtime.Generation() {
			return errors.New("document supply identity mismatch")
		}
		_ = append([]byte(nil), result.Supply.Content...)
	}
	return nil
}

// This supplier exposes only the concrete private enclosure's closed discovery
// surface; it cannot recover Manager or use its supply as native evidence.
type censusPrivateDiscoverySupplier struct {
	s *sessionruntime.PrivateDiscoverySession
}

func (s censusPrivateDiscoverySupplier) SuppliedDigest(uri string) ([32]byte, bool) {
	return s.s.SuppliedDigest(uri)
}

func (s censusPrivateDiscoverySupplier) Supply(ctx context.Context, f censusacquisition.SourceFile) error {
	return s.s.Supply(ctx, f.URI, f.LanguageID)
}

type censusProductionDiscoveryClient struct {
	productionDiscoveryClient
	callHierarchy bool
}

func (c censusProductionDiscoveryClient) SupportsCallHierarchy() bool { return c.callHierarchy }

func newCensusDiscoveryAdapter(options censusCLIOptions, session initializedCensusDiscoverySession, client censusacquisition.DiscoveryClient) (censusacquisition.Discoverer, error) {
	if session == nil || client == nil || session.SessionID() == "" || session.Generation() == 0 {
		return nil, censusDiscoveryFailure{Stage: censusStageDiscovery, Code: censusCodeDiscoveryFailed}
	}
	workspace, err := filepath.Abs(options.Workspace)
	if err != nil {
		return nil, censusDiscoveryFailure{Stage: censusStageDiscovery, Code: censusCodeDiscoveryFailed}
	}
	workspace = filepath.Clean(workspace)
	info, err := os.Stat(workspace)
	if err != nil || !info.IsDir() {
		return nil, censusDiscoveryFailure{Stage: censusStageDiscovery, Code: censusCodeDiscoveryFailed}
	}
	roots := append([]string(nil), options.Sources...)
	if len(roots) == 0 {
		roots = []string{"."}
	}
	return censusacquisition.DiscoveryAdapter{
		Workspace: workspace,
		Filters: censusacquisition.Filters{
			Includes: append([]string(nil), options.Includes...),
			Excludes: append([]string(nil), options.Excludes...),
		},
		Files: censusWorkspaceEnumerator{
			workspace: workspace, roots: roots,
			filters:  censusacquisition.Filters{Includes: append([]string(nil), options.Includes...), Excludes: append([]string(nil), options.Excludes...)},
			maxFiles: censusMaxDiscoveredEntries, prunedDirectories: append([]string(nil), options.PrunedDirectories...),
		},
		Supplier: censusRuntimeDocumentSupplier{runtime: session},
		Client:   client,
	}, nil
}

// newInitializedCensusDiscoverer consumes only parsed options and an already
// initialized caller-owned runtime. It performs no profile or lifecycle work.
func newInitializedCensusDiscoverer(options censusCLIOptions, runtime *initializedAcquisitionRuntime, callHierarchy bool) (censusacquisition.Discoverer, error) {
	if runtime == nil || runtime.privateAcquisitionRuntime == nil {
		return nil, censusDiscoveryFailure{Stage: censusStageDiscovery, Code: censusCodeDiscoveryFailed}
	}
	requestTimeout := options.RequestTimeout
	if requestTimeout <= 0 {
		requestTimeout = runtime.requestTimeout
	}
	if requestTimeout <= 0 {
		requestTimeout = 30 * time.Second
	}
	client := censusProductionDiscoveryClient{
		productionDiscoveryClient: productionDiscoveryClient{
			runtime: runtime.privateAcquisitionRuntime, sessionID: runtime.SessionID(),
			generation: runtime.Generation(), timeout: requestTimeout,
		},
		callHierarchy: callHierarchy,
	}
	return newCensusDiscoveryAdapter(options, runtime, client)
}

// runInitializedCensusDiscovery is the integrated private discovery API. All
// returned failures are closed typed stage/code values without wrapped paths.
func runInitializedCensusDiscovery(ctx context.Context, options censusCLIOptions, runtime *initializedAcquisitionRuntime, callHierarchy bool) (censusacquisition.Discovery, error) {
	discoverer, err := newInitializedCensusDiscoverer(options, runtime, callHierarchy)
	if err != nil {
		return censusacquisition.Discovery{}, err
	}
	discovery, err := discoverer.Discover(ctx, censusacquisition.SessionIdentity{SessionID: runtime.SessionID(), Generation: runtime.Generation()})
	if err != nil {
		var limit *source.LimitError
		if errors.As(err, &limit) {
			return discovery, limit
		}
		return discovery, censusDiscoveryFailure{Stage: censusStageDiscovery, Code: censusCodeDiscoveryFailed}
	}
	return discovery, nil
}
