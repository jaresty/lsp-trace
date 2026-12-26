package censusacquisition

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"

	"lsp-trace/internal/captureset"
	"lsp-trace/internal/census"
	"lsp-trace/internal/censusenumerationprojection"
	"lsp-trace/internal/discoveryfailure"
	"lsp-trace/internal/discoveryfilter"
	"lsp-trace/internal/fileuri"
	"lsp-trace/internal/lsp"
	"lsp-trace/internal/prepareselector"
	"lsp-trace/internal/seedformat"
	"lsp-trace/internal/source"
)

// SourceFile is one canonical workspace-relative source-file census member.
// Disposition is empty for a readable candidate; enumerators use FileUnreadable
// or FileUnsupported when a file cannot be supplied to the initialized session.
type SourceFile struct {
	Path        string
	URI         string
	LanguageID  string
	Disposition census.FileDisposition
}

// FileEnumerator returns the complete bounded source-file denominator. The
// adapter copies, validates, deduplicates, and deterministically orders it.
type FileEnumerator interface {
	Enumerate(context.Context) ([]SourceFile, error)
}

// DocumentSupplier makes one readable file available to the already initialized
// LSP session. It must not initialize, install, restart, or own the session.
type DocumentSupplier interface {
	Supply(context.Context, SourceFile) error
}

// DiscoveryClient is the initialized-session subset used by census discovery.
type DiscoveryClient interface {
	SupportsDocumentSymbols() bool
	SupportsCallHierarchy() bool
	DocumentSymbols(context.Context, lsp.DocumentSymbolParams) ([]lsp.DocumentSymbol, error)
	PrepareCallHierarchy(context.Context, lsp.PrepareCallHierarchyParams) ([]lsp.CallHierarchyItem, error)
}

// DiscoveryLimits bound work without changing the denominator. Zero means no
// additional bound; members beyond a positive bound are retained as incomplete.
type DiscoveryLimits struct {
	MaxPrepareCandidates int // opt-in; counted across files before prepare
	MaxFiles             int
	MaxSymbols           int
	MaxDepth             int
	MaxStringBytes       int
}

// Closed document-supply lifecycle failures carry no session identity or raw error.
var (
	ErrSessionUnavailable = errors.New("census acquisition session unavailable")
	ErrSessionPoisoned    = errors.New("census acquisition session poisoned")
	ErrLifecycleConflict  = errors.New("census acquisition lifecycle conflict")
)

const (
	// FileProcessed and SymbolPrepared are the successful terminal vocabulary
	// written to capture-set ledgers. Other terminals retain census disposition values.
	FileProcessed  = "processed"
	SymbolPrepared = "prepared"

	defaultMaxSymbolNodes = censusenumerationprojection.MaxSymbols
	defaultMaxSymbolDepth = 64
	defaultMaxStringBytes = 1 << 20
)

// DiscoveryAdapter performs only private census discovery in one existing
// session. Inputs are copied before use and are never mutated.
type DiscoveryAdapter struct {
	unbounded bool
	Workspace string
	Filters   Filters
	Files     FileEnumerator
	Supplier  DocumentSupplier
	Client    DiscoveryClient
	Limits    DiscoveryLimits
	// ClaimCandidates, if set, must consume the exact durable predecessor and
	// return its paid half-open interval. Called once, before any prepare.
	ClaimCandidates func(ctx context.Context, set string, count int) (start, end int, err error)
	// ClaimOverflow applies only to the named source when its callable count
	// exceeds the first window. Other files (including go.mod) retain their ledger.
	ClaimOverflow func(context.Context, string, int) (int, int, error)
	OverflowURI   string
	// On resumption even a shortened provider list must pass the original set check.
	RequireBoundInterval bool
	// PartitionCandidateGroups treats MaxPrepareCandidates as a group width
	// under the caller's existing partition context, not as a resume point.
	PartitionCandidateGroups bool
}

// DiscoverUnbounded applies the same identity and selection rules without resource
// admission limits. Cancellation and provider failures remain ledger outcomes.
func (a DiscoveryAdapter) DiscoverUnbounded(ctx context.Context, session SessionIdentity) (Discovery, error) {
	if a.Limits != (DiscoveryLimits{}) || a.ClaimCandidates != nil || a.ClaimOverflow != nil || a.RequireBoundInterval || a.PartitionCandidateGroups {
		return Discovery{}, errors.New("unbounded discovery does not accept budget controls")
	}
	a.unbounded = true
	return a.Discover(ctx, session)
}

func (a DiscoveryAdapter) Discover(ctx context.Context, session SessionIdentity) (Discovery, error) {
	if err := session.Validate(); err != nil {
		return Discovery{Session: session, Workspace: a.Workspace}, err
	}
	// This exported path can invoke a live supplier. Foreign recorded roots are
	// permitted only through the package-private replay entry below.
	if a.Workspace == "" || !filepath.IsAbs(a.Workspace) || filepath.Clean(a.Workspace) != a.Workspace {
		return Discovery{Session: session, Workspace: a.Workspace}, errors.New("canonical absolute workspace required")
	}
	return a.discoverRetained(ctx, session)
}

// discoverRetained is the lexical discovery engine shared with the gated live
// entry. Replay supplies retained observations here; this method grants no local
// filesystem authority and must not be exposed as an acquisition bypass.
func (a DiscoveryAdapter) discoverRetained(ctx context.Context, session SessionIdentity) (Discovery, error) {
	out := Discovery{Session: session, Workspace: a.Workspace}
	if err := session.Validate(); err != nil {
		return out, err
	}
	if _, err := fileuri.RetainedRoot(a.Workspace); err != nil {
		return out, err
	}
	if a.Files == nil || a.Supplier == nil || a.Client == nil {
		return out, errors.New("file enumerator, document supplier, and initialized client required")
	}
	if a.Limits.MaxPrepareCandidates < 0 || a.Limits.MaxFiles < 0 || a.Limits.MaxSymbols < 0 || a.Limits.MaxDepth < 0 || a.Limits.MaxStringBytes < 0 {
		return out, errors.New("discovery limits must be non-negative")
	}
	includes := append([]string(nil), a.Filters.Includes...)
	excludes := append([]string(nil), a.Filters.Excludes...)
	if err := discoveryfilter.ValidatePatterns(includes, excludes); err != nil {
		return out, err
	}
	files, err := a.Files.Enumerate(ctx)
	if err != nil {
		return out, fmt.Errorf("enumerate source files: %w", err)
	}
	files, err = canonicalDiscoveryFiles(a.Workspace, files)
	if err != nil {
		return out, err
	}

	out.Accounting.FileDenominator = len(files)
	out.FileLedger.Denominator = len(files)
	complete := true
	symbolOrdinal := 0
	filesAttempted := 0
	prepareCandidates := 0
	start, end := 0, a.Limits.MaxPrepareCandidates
	if a.PartitionCandidateGroups && (end < 1 || end > 16 || a.ClaimCandidates != nil || a.ClaimOverflow != nil || a.RequireBoundInterval) {
		return out, errors.New("partition groups require a bounded width and no durable candidate interval")
	}
	claimed := false
	if a.ClaimCandidates != nil && (len(files) != 1 || end <= 0 || end > 16) {
		return out, errors.New("candidate claim requires one bounded file")
	}
	var nodeBoundary, depthBoundary, providerIncomplete, timeoutBoundary, byteBoundary bool
	var sourceOmissions uint64
	for fileOrdinal, file := range files {
		fileDisposition := file.Disposition
		if fileDisposition == "" && !selectPath(includes, excludes, file.Path) {
			fileDisposition = census.FileExcluded
		}
		if fileDisposition == "" && ctx.Err() != nil {
			fileDisposition = census.FileIncomplete
			appendFileIncompleteCause(&out, "DISCOVERY", "CANCELED", fileOrdinal)
			timeoutBoundary = errors.Is(ctx.Err(), context.DeadlineExceeded)
			sourceOmissions++
		}
		if fileDisposition == "" && a.Limits.MaxFiles > 0 && filesAttempted >= a.Limits.MaxFiles {
			fileDisposition = census.FileIncomplete
			appendFileIncompleteCause(&out, "DISCOVERY", "FILE_LIMIT", fileOrdinal)
			nodeBoundary = true
			sourceOmissions++
		}
		if fileDisposition != "" {
			appendFile(&out, fileOrdinal, file.Path, fileDisposition)
			switch fileDisposition {
			case census.FileUnreadable:
				appendFileProviderFailure(&out, "DOCUMENT_SUPPLY", "UNAVAILABLE", fileOrdinal)
				providerIncomplete = true
			case census.FileUnsupported:
				appendFileProviderFailure(&out, "DOCUMENT_SYMBOL", "UNSUPPORTED", fileOrdinal)
				providerIncomplete = true
			}
			if fileDisposition != census.FileExcluded {
				complete = false
			}
			continue
		}
		filesAttempted++
		if err := a.Supplier.Supply(ctx, file); err != nil {
			code := "REQUEST_FAILED"
			disposition := census.FileUnreadable
			if errors.Is(err, ErrSessionPoisoned) {
				code = "SESSION_POISONED"
				disposition = census.FileIncomplete
				appendFileIncompleteCause(&out, "DOCUMENT_SUPPLY", code, fileOrdinal)
				sourceOmissions++
			} else if errors.Is(err, ErrLifecycleConflict) {
				code = "LIFECYCLE_CONFLICT"
				disposition = census.FileIncomplete
				var typed *DocumentSupplyFailure
				if errors.As(err, &typed) {
					appendFileIncompleteCauseWithLifecycle(&out, "DOCUMENT_SUPPLY", code, typed.LifecycleSubcause, fileOrdinal)
				} else {
					appendFileIncompleteCause(&out, "DOCUMENT_SUPPLY", code, fileOrdinal)
				}
				sourceOmissions++
			} else if errors.Is(err, ErrSessionUnavailable) {
				code = "SESSION_UNAVAILABLE"
				disposition = census.FileIncomplete
				appendFileIncompleteCause(&out, "DOCUMENT_SUPPLY", code, fileOrdinal)
				sourceOmissions++
			} else if ctx.Err() != nil {
				code = "CANCELED"
				disposition = census.FileIncomplete
				appendFileIncompleteCause(&out, "DISCOVERY", "CANCELED", fileOrdinal)
				timeoutBoundary = errors.Is(ctx.Err(), context.DeadlineExceeded)
				sourceOmissions++
			}
			appendFile(&out, fileOrdinal, file.Path, disposition)
			appendFileProviderFailure(&out, "DOCUMENT_SUPPLY", publicDocumentSupplyFailureCode(code), fileOrdinal)
			complete = false
			providerIncomplete = true
			continue
		}
		if ctx.Err() != nil {
			appendFile(&out, fileOrdinal, file.Path, census.FileIncomplete)
			appendFileIncompleteCause(&out, "ENUMERATION", "CANCELED", fileOrdinal)
			complete = false
			timeoutBoundary = errors.Is(ctx.Err(), context.DeadlineExceeded)
			sourceOmissions++
			continue
		}
		if !a.Client.SupportsDocumentSymbols() {
			appendFile(&out, fileOrdinal, file.Path, census.FileUnsupported)
			appendFileProviderFailure(&out, "DOCUMENT_SYMBOL", "UNSUPPORTED", fileOrdinal)
			complete = false
			providerIncomplete = true
			continue
		}
		// Optional scalar diagnostic context; ordinary clients keep the exact
		// existing interface and request coordinates. No canonical receipt changes.
		documentContext := ctx
		if diagnostics, ok := a.Client.(interface {
			DiscoveryDiagnosticContext(context.Context, int, int) context.Context
		}); ok {
			documentContext = diagnostics.DiscoveryDiagnosticContext(ctx, fileOrdinal, -1)
		}
		symbols, err := a.Client.DocumentSymbols(documentContext, lsp.DocumentSymbolParams{TextDocument: lsp.TextDocumentIdentifier{URI: file.URI}})
		if err != nil || ctx.Err() != nil {
			code := "REQUEST_FAILED"
			disposition := census.FileDocumentSymbolFailed
			if ctx.Err() != nil {
				code = "CANCELED"
				disposition = census.FileIncomplete
				appendFileIncompleteCause(&out, "DISCOVERY", "CANCELED", fileOrdinal)
				timeoutBoundary = errors.Is(ctx.Err(), context.DeadlineExceeded)
				sourceOmissions++
			}
			appendFile(&out, fileOrdinal, file.Path, disposition)
			appendFileProviderFailure(&out, "DOCUMENT_SYMBOL", code, fileOrdinal)
			complete = false
			providerIncomplete = true
			continue
		}
		maxNodes := defaultMaxSymbolNodes
		maxDepth := defaultMaxSymbolDepth
		if a.Limits.MaxDepth > 0 {
			maxDepth = a.Limits.MaxDepth
		}
		maxStrings := defaultMaxStringBytes
		if a.Limits.MaxStringBytes > 0 {
			maxStrings = a.Limits.MaxStringBytes
		}
		if a.unbounded {
			maxNodes, maxDepth, maxStrings = 0, 0, 0
		}
		flat, boundary := flattenDocumentSymbolsBounded(symbols, maxNodes, maxDepth, maxStrings)
		if boundary != "" {
			appendFile(&out, fileOrdinal, file.Path, census.FileIncomplete)
			code := map[string]string{"nodes": "NODE_LIMIT", "depth": "DEPTH_LIMIT", "bytes": "STRING_BYTE_LIMIT"}[boundary]
			appendFileProviderFailure(&out, "DOCUMENT_SYMBOL_FLATTEN", code, fileOrdinal)
			appendFileIncompleteCause(&out, "DOCUMENT_SYMBOL_FLATTEN", code, fileOrdinal)
			complete = false
			sourceOmissions++
			nodeBoundary = nodeBoundary || boundary == "nodes"
			depthBoundary = depthBoundary || boundary == "depth"
			byteBoundary = byteBoundary || boundary == "bytes"
			continue
		}
		sort.SliceStable(flat, func(i, j int) bool { return documentSymbolKey(flat[i]) < documentSymbolKey(flat[j]) })
		claim := a.ClaimCandidates
		if a.RequireBoundInterval {
			if a.ClaimOverflow == nil || a.OverflowURI == "" || a.Limits.MaxPrepareCandidates != 16 {
				return out, errors.New("missing successor interval")
			}
			if file.URI == a.OverflowURI {
				claim = a.ClaimOverflow
			} else {
				for _, v := range flat {
					if callableSymbolKind(v.Kind) {
						return out, errors.New("callable outside successor interval")
					}
				}
			}
		}
		if claim == nil && a.ClaimOverflow != nil && file.URI == a.OverflowURI && end == 16 {
			n := 0
			for i, v := range flat {
				if a.Limits.MaxSymbols > 0 && i >= a.Limits.MaxSymbols {
					break
				}
				if callableSymbolKind(v.Kind) {
					n++
				}
				if n > end {
					claim = a.ClaimOverflow
					break
				}
			}
		}
		if claim != nil {
			owner, ok := a.Supplier.(interface{ SuppliedDigest(string) ([32]byte, bool) })
			if !ok {
				return out, errors.New("missing supplied source owner")
			}
			source, ok := owner.SuppliedDigest(file.URI)
			if !ok || !a.Client.SupportsCallHierarchy() || ctx.Err() != nil {
				return out, errors.New("candidate source or capability unavailable")
			}
			h := sha256.New()
			enc := json.NewEncoder(h)
			_ = enc.Encode("folder-candidate-sequence/v1")
			_ = enc.Encode(file)
			_ = enc.Encode(source)
			count := 0
			for i, v := range flat {
				if a.Limits.MaxSymbols > 0 && i >= a.Limits.MaxSymbols {
					break
				}
				if !callableSymbolKind(v.Kind) {
					continue
				}
				// Legacy ordering is stable, not total. Don't give two equal
				// provider sort keys a durable position based on response order.
				if i > 0 && documentSymbolKey(flat[i-1]) == documentSymbolKey(v) {
					return out, errors.New("ambiguous candidate order")
				}
				v.Children = nil
				if err := enc.Encode(struct {
					Ordinal int
					Symbol  lsp.DocumentSymbol
				}{i, v}); err != nil {
					return out, err
				}
				count++
			}
			start, end, err = claim(ctx, fmt.Sprintf("sha256:%x", h.Sum(nil)), count)
			if err != nil {
				return out, err
			}
			if start < 0 || start >= end || end > count || end-start > a.Limits.MaxPrepareCandidates {
				return out, errors.New("invalid claimed candidate interval")
			}
			claimed = true
		}
		fileComplete := true
		fileCanceled := false
		for _, symbol := range flat {
			if a.PartitionCandidateGroups && prepareCandidates == end {
				start, end = end, end+a.Limits.MaxPrepareCandidates
			}
			ordinal := symbolOrdinal
			symbolOrdinal++
			identity := symbolIdentity(file, symbol, ordinal)
			disposition := census.SymbolIncomplete
			row := EnumerationSymbol{Ordinal: ordinal, FileOrdinal: fileOrdinal, SelectionStart: symbol.SelectionRange.Start, Kind: symbol.Kind, Name: symbol.Name}
			bounded := a.Limits.MaxPrepareCandidates > 0
			if bounded {
				row.DeclarationRange, row.SelectionRange = symbol.Range, symbol.SelectionRange
				row.PrepareOutcome = "NOT_QUERIED"
			}
			if ctx.Err() != nil || (a.Limits.MaxSymbols > 0 && ordinal >= a.Limits.MaxSymbols) {
				fileComplete, complete = false, false
				sourceOmissions++
				code := "SYMBOL_LIMIT"
				if ctx.Err() != nil {
					code = "CANCELED"
					fileCanceled = true
				}
				if bounded {
					row.PrepareReason = code
				}
				appendSymbolIncompleteCause(&out, "DISCOVERY", code, ordinal)
				timeoutBoundary = timeoutBoundary || errors.Is(ctx.Err(), context.DeadlineExceeded)
				nodeBoundary = nodeBoundary || (a.Limits.MaxSymbols > 0 && ordinal >= a.Limits.MaxSymbols)
			} else if !callableSymbolKind(symbol.Kind) {
				disposition = census.SymbolNonCallable
				if bounded {
					row.PrepareReason = "NON_CALLABLE"
				}
			} else if !a.Client.SupportsCallHierarchy() {
				disposition = census.SymbolUnsupported
				if bounded {
					row.PrepareReason = "UNSUPPORTED"
				}
				appendSymbolProviderFailure(&out, "CALL_HIERARCHY_CAPABILITY", "UNSUPPORTED", ordinal)
				fileComplete, complete = false, false
				providerIncomplete = true
			} else if bounded && (prepareCandidates < start || prepareCandidates >= end) {
				prepareCandidates++
				disposition = census.SymbolOmitted
				row.PrepareReason = "CANDIDATE_LIMIT"
			} else {
				if bounded {
					prepareCandidates++
					row.PrepareOutcome = "QUERIED_NOT_CONFIRMED"
				}
				prepareContext := ctx
				if diagnostics, ok := a.Client.(interface {
					DiscoveryDiagnosticContext(context.Context, int, int) context.Context
				}); ok {
					prepareContext = diagnostics.DiscoveryDiagnosticContext(ctx, fileOrdinal, ordinal)
				}
				params := lsp.PrepareCallHierarchyParams{TextDocument: lsp.TextDocumentIdentifier{URI: file.URI}, Position: symbol.SelectionRange.Start}
				match := func(item lsp.CallHierarchyItem) bool { return preparedItemMatches(item, file.URI, symbol) }
				var decision prepareselector.Decision
				var prepareErr error
				var items []lsp.CallHierarchyItem
				selector, supported := a.Client.(interface {
					PrepareSelectorDecision(context.Context, lsp.PrepareCallHierarchyParams, func(lsp.CallHierarchyItem) bool) (prepareselector.Decision, error)
				})
				if supported {
					decision, prepareErr = selector.PrepareSelectorDecision(prepareContext, params, match)
				} else {
					items, prepareErr = a.Client.PrepareCallHierarchy(prepareContext, params)
				}
				canceled := ctx.Err() != nil
				if !canceled && prepareErr == nil && !supported {
					decision = prepareselector.Decide(items, match)
				}
				if bounded {
					switch {
					case canceled:
						row.PrepareReason = "CANCELED"
					case prepareErr != nil:
						row.PrepareReason = "REQUEST_FAILED" // typed detail remains in the ordinal-linked provider failure
					case decision == prepareselector.NoItem:
						row.PrepareReason = "NO_ITEM"
					case decision == prepareselector.Multiple:
						row.PrepareReason = "MULTIPLE"
					case decision == prepareselector.SingletonMismatch:
						row.PrepareReason = "RESULT_MISMATCH"
					case decision == prepareselector.SingletonMatch:
						row.PrepareOutcome = "CONFIRMED"
					default:
						row.PrepareReason = "UNKNOWN"
					}
				}
				switch {
				case canceled:
					disposition = census.SymbolIncomplete
					appendSymbolProviderFailure(&out, "PREPARE_CALL_HIERARCHY", "CANCELED", ordinal)
					// Cancellation governs disposition, not the producer's known cause.
					cause, category := discoveryfailure.DetailsFromError(prepareErr)
					if cause == discoveryfailure.Unknown {
						cause, category = discoveryfailure.DetailsFromError(ctx.Err())
					}
					out.ProviderFailures[len(out.ProviderFailures)-1].PrepareCause = cause
					out.ProviderFailures[len(out.ProviderFailures)-1].ServerCodeCategory = category
					appendSymbolIncompleteCause(&out, "DISCOVERY", "CANCELED", ordinal)
					fileCanceled = true
					fileComplete, complete = false, false
					providerIncomplete = true
					timeoutBoundary = timeoutBoundary || errors.Is(ctx.Err(), context.DeadlineExceeded)
					sourceOmissions++
				case prepareErr != nil:
					disposition = census.SymbolPreparationFailed
					code := "REQUEST_FAILED"
					if ctx.Err() != nil {
						code = "CANCELED"
					}
					appendSymbolProviderFailure(&out, "PREPARE_CALL_HIERARCHY", code, ordinal)
					cause, category := discoveryfailure.DetailsFromError(prepareErr)
					out.ProviderFailures[len(out.ProviderFailures)-1].PrepareCause = cause
					out.ProviderFailures[len(out.ProviderFailures)-1].ServerCodeCategory = category
				case decision == prepareselector.NoItem:
					disposition = census.SymbolPrepareMissing
					appendSymbolProviderFailure(&out, "PREPARE_CALL_HIERARCHY", "UNAVAILABLE", ordinal)
				case decision != prepareselector.SingletonMatch:
					disposition = census.SymbolIncomplete
					appendSymbolProviderFailure(&out, "PREPARE_CALL_HIERARCHY", "RESULT_MISMATCH", ordinal)
					appendSymbolIncompleteCause(&out, "PREPARE_CALL_HIERARCHY", "RESULT_MISMATCH", ordinal)
					fileComplete, complete = false, false
					providerIncomplete = true
					sourceOmissions++
				default:
					seed, seedErr := canonicalPositionSeed(a.Workspace, file.Path, ordinal, symbol.SelectionRange.Start)
					switch {
					case seedErr != nil:
						disposition = census.SymbolIncomplete
						appendSymbolIncompleteCause(&out, "DISCOVERY", "COORDINATE_OVERFLOW", ordinal)
						fileComplete, complete = false, false
						sourceOmissions++
					case !a.unbounded && len(out.Targets) >= captureset.MaxTargets:
						disposition = census.SymbolIncomplete
						appendSymbolIncompleteCause(&out, "DISCOVERY", "TARGET_LIMIT", ordinal)
						fileComplete, complete = false, false
						sourceOmissions++
					default:
						disposition = census.SymbolSelected
						out.Targets = append(out.Targets, PreparedTarget{CensusOrdinal: ordinal, CanonicalSeedV2: seed, URI: file.URI, LanguageID: file.LanguageID, Name: symbol.Name, Kind: symbol.Kind, Range: symbol.Range, SelectionRange: symbol.SelectionRange, SymbolIdentity: identity})
					}
				}
			}
			out.Accounting.Symbols = append(out.Accounting.Symbols, census.SymbolEntry{Ordinal: ordinal, Disposition: disposition})
			row.Disposition = disposition
			out.EnumerationSymbols = append(out.EnumerationSymbols, row)
			ledgerDisposition := string(disposition)
			if disposition == census.SymbolSelected {
				ledgerDisposition = SymbolPrepared
			}
			out.SymbolLedger.Entries = append(out.SymbolLedger.Entries, captureset.LedgerEntry{Ordinal: ordinal, Identity: identity, Disposition: ledgerDisposition})
		}
		if fileComplete {
			appendFile(&out, fileOrdinal, file.Path, census.FileSelected)
		} else {
			appendFile(&out, fileOrdinal, file.Path, census.FileIncomplete)
			if fileCanceled {
				appendFileIncompleteCause(&out, "DISCOVERY", "CANCELED", fileOrdinal)
			} else {
				appendFileIncompleteCause(&out, "DISCOVERY", "CHILD_INCOMPLETE", fileOrdinal)
			}
		}
	}
	if (a.ClaimCandidates != nil || a.RequireBoundInterval) && !claimed {
		return out, errors.New("candidate enumeration unavailable")
	}
	out.Accounting.SymbolDenominator = symbolOrdinal
	out.SymbolLedger.Denominator = symbolOrdinal
	if ctx.Err() != nil {
		complete = false
		timeoutBoundary = timeoutBoundary || errors.Is(ctx.Err(), context.DeadlineExceeded)
	}
	accountingErr := out.Accounting.Validate()
	discoveryErr := validateDiscoveryKind(out, a.unbounded)
	_, _, canonicalErr := canonicalTargetsKind(out, a.unbounded)
	out.Complete = complete && len(out.Targets) > 0 && accountingErr == nil && discoveryErr == nil && canonicalErr == nil
	if complete && len(out.ProviderFailures) == 0 && len(out.IncompleteCauses) == 0 && accountingErr == nil && discoveryErr == nil && canonicalErr == nil {
		out.Closure = DiscoveryClosureSuccessful
	}
	if !out.Complete {
		out.Observations = discoveryObservations(a.Limits, uint64(filesAttempted+symbolOrdinal), sourceOmissions, nodeBoundary, depthBoundary, providerIncomplete, timeoutBoundary, byteBoundary)
	}
	return cloneDiscovery(out), nil
}

func appendFileIncompleteCause(out *Discovery, stage, code string, ordinal int) {
	appendFileIncompleteCauseWithLifecycle(out, stage, code, "", ordinal)
}
func appendFileIncompleteCauseWithLifecycle(out *Discovery, stage, code string, subcause LifecycleSubcause, ordinal int) {
	value := ordinal
	out.IncompleteCauses = append(out.IncompleteCauses, IncompleteCause{Scope: "FILE", Stage: stage, Code: code, LifecycleSubcause: subcause, FileOrdinal: &value})
}
func appendSymbolIncompleteCause(out *Discovery, stage, code string, ordinal int) {
	value := ordinal
	out.IncompleteCauses = append(out.IncompleteCauses, IncompleteCause{Scope: "SYMBOL", Stage: stage, Code: code, SymbolOrdinal: &value})
}

func publicDocumentSupplyFailureCode(code string) string {
	switch code {
	case "SESSION_POISONED", "LIFECYCLE_CONFLICT":
		return "REQUEST_FAILED"
	case "SESSION_UNAVAILABLE":
		return "UNAVAILABLE"
	case "REQUEST_FAILED", "CANCELED":
		return code
	default:
		return "REQUEST_FAILED"
	}
}

func appendFileProviderFailure(out *Discovery, stage, code string, ordinal int) {
	value := ordinal
	out.ProviderFailures = append(out.ProviderFailures, ProviderFailure{Stage: stage, Code: code, FileOrdinal: &value})
}
func appendSymbolProviderFailure(out *Discovery, stage, code string, ordinal int) {
	value := ordinal
	out.ProviderFailures = append(out.ProviderFailures, ProviderFailure{Stage: stage, Code: code, SymbolOrdinal: &value})
}

func appendFile(out *Discovery, ordinal int, identity string, disposition census.FileDisposition) {
	out.Accounting.Files = append(out.Accounting.Files, census.FileEntry{Ordinal: ordinal, Disposition: disposition})
	ledgerDisposition := string(disposition)
	if disposition == census.FileSelected {
		ledgerDisposition = FileProcessed
	}
	out.FileLedger.Entries = append(out.FileLedger.Entries, captureset.LedgerEntry{Ordinal: ordinal, Identity: identity, Disposition: ledgerDisposition})
}

// SelectedSourceFiles returns metadata candidates for bounded acquisition planning,
// not execution authority. Keep the original files for discovery's denominator:
// exclusions and unavailable/unsupported dispositions must not disappear. Selection
// shares discovery's canonical validation and exact exclusion-first matcher.
func SelectedSourceFiles(workspace string, files []SourceFile, filters Filters) ([]SourceFile, error) {
	selection, err := PrepareSourceSelection(workspace, filters)
	if err != nil {
		return nil, err
	}
	canonical, err := canonicalDiscoveryFiles(workspace, files)
	if err != nil {
		return nil, err
	}
	selected := make([]SourceFile, 0, len(canonical))
	for _, file := range canonical {
		if selection.selected(file) {
			selected = append(selected, file)
		}
	}
	return selected, nil
}

// PreparedSourceSelection owns an immutable filter snapshot. It is metadata
// selection, never acquisition authority; Select still validates every identity.
// The zero value is invalid. Collection ordering/deduplication belongs to
// SelectedSourceFiles, not to this single-file operation.
type PreparedSourceSelection struct {
	workspace          string
	includes, excludes []string
}

func PrepareSourceSelection(workspace string, filters Filters) (*PreparedSourceSelection, error) {
	includes := append([]string(nil), filters.Includes...)
	excludes := append([]string(nil), filters.Excludes...)
	if err := discoveryfilter.ValidatePatterns(includes, excludes); err != nil {
		return nil, err
	}
	if _, err := fileuri.RetainedRoot(workspace); err != nil {
		return nil, err
	}
	return &PreparedSourceSelection{workspace: workspace, includes: includes, excludes: excludes}, nil
}

func (s *PreparedSourceSelection) Select(file SourceFile) (bool, error) {
	if s == nil || s.workspace == "" {
		return false, errors.New("canonical absolute workspace required")
	}
	if err := validateSourceFile(file, s.workspace); err != nil {
		return false, fmt.Errorf("source file 0: %w", err)
	}
	return s.selected(file), nil
}

func (s *PreparedSourceSelection) selected(file SourceFile) bool {
	return file.Disposition == "" && selectPath(s.includes, s.excludes, file.Path)
}

func canonicalDiscoveryFiles(workspace string, files []SourceFile) ([]SourceFile, error) {
	if _, err := fileuri.RetainedRoot(workspace); err != nil {
		return nil, err
	}
	files = append([]SourceFile(nil), files...)
	for i := range files {
		if err := validateSourceFile(files[i], workspace); err != nil {
			return nil, fmt.Errorf("source file %d: %w", i, err)
		}
	}
	sort.Slice(files, func(i, j int) bool { return sourceFileKey(files[i]) < sourceFileKey(files[j]) })
	for i := 1; i < len(files); i++ {
		if files[i-1].Path == files[i].Path {
			return nil, errors.New("duplicate canonical source-file identity")
		}
	}
	return files, nil
}

func validateSourceFile(f SourceFile, workspace string) error {
	if !validSourceRelativePath(f.Path) {
		return errors.New("canonical workspace-relative slash path required")
	}
	if _, err := canonicalWorkspaceRelativePath(workspace, f.URI); err != nil {
		return err
	} else if rel, _ := canonicalWorkspaceRelativePath(workspace, f.URI); rel != f.Path {
		return errors.New("path and URI identity mismatch")
	}
	switch f.Disposition {
	case "", census.FileUnreadable, census.FileUnsupported:
		return nil
	default:
		return errors.New("enumerator supplied invalid pre-disposition")
	}
}

func validSourceRelativePath(value string) bool {
	if value == "" || !utf8.ValidString(value) || strings.ContainsRune(value, 0) || strings.Contains(value, "\\") || strings.HasPrefix(value, "/") || strings.HasPrefix(value, "//") || path.IsAbs(value) || path.Clean(value) != value {
		return false
	}
	for i, part := range strings.Split(value, "/") {
		if part == "" || part == "." || part == ".." || i == 0 && strings.Contains(part, ":") {
			return false
		}
	}
	return true
}

// Retained identities are exact canonical slash paths, independent of the
// host OS or the present filesystem. Live acquisition checks actual aliases.
func sourceFileKey(f SourceFile) string {
	return f.Path + "\x00" + f.URI + "\x00" + f.LanguageID
}

func selectPath(includes, excludes []string, candidate string) bool {
	for _, p := range excludes {
		if matchPattern(p, candidate) {
			return false
		}
	}
	if len(includes) == 0 {
		return true
	}
	for _, p := range includes {
		if matchPattern(p, candidate) {
			return true
		}
	}
	return false
}

func matchPattern(pattern, candidate string) bool {
	pattern = strings.TrimSpace(strings.ReplaceAll(pattern, "\\", "/"))
	candidate = strings.TrimPrefix(strings.ReplaceAll(candidate, "\\", "/"), "./")
	anchored := strings.HasPrefix(pattern, "/")
	pattern = strings.TrimPrefix(pattern, "/")
	if !strings.Contains(pattern, "/") && !anchored {
		ok, _ := path.Match(pattern, path.Base(candidate))
		return ok
	}
	if strings.HasSuffix(pattern, "/") {
		pattern += "**"
	}
	return matchSegments(strings.Split(pattern, "/"), strings.Split(candidate, "/"))
}
func matchSegments(patterns, candidates []string) bool {
	if len(patterns) == 0 {
		return len(candidates) == 0
	}
	if patterns[0] == "**" {
		return matchSegments(patterns[1:], candidates) || (len(candidates) > 0 && matchSegments(patterns, candidates[1:]))
	}
	if len(candidates) == 0 {
		return false
	}
	ok, _ := path.Match(patterns[0], candidates[0])
	return ok && matchSegments(patterns[1:], candidates[1:])
}

func flattenDocumentSymbols(in []lsp.DocumentSymbol, maxNodes, maxDepth, maxStringBytes int) ([]lsp.DocumentSymbol, bool) {
	out, boundary := flattenDocumentSymbolsBounded(in, maxNodes, maxDepth, maxStringBytes)
	return out, boundary == ""
}

func flattenDocumentSymbolsBounded(in []lsp.DocumentSymbol, maxNodes, maxDepth, maxStringBytes int) ([]lsp.DocumentSymbol, string) {
	type frame struct {
		symbols []lsp.DocumentSymbol
		depth   int
	}
	if maxNodes > 0 && len(in) > maxNodes {
		return nil, "nodes"
	}
	stack := []frame{{symbols: in, depth: 1}}
	out := make([]lsp.DocumentSymbol, 0, len(in))
	stringsSeen := 0
	for len(stack) > 0 {
		last := len(stack) - 1
		f := stack[last]
		stack = stack[:last]
		if maxDepth > 0 && f.depth > maxDepth {
			return nil, "depth"
		}
		if maxNodes > 0 && len(f.symbols) > maxNodes-len(out) {
			return nil, "nodes"
		}
		for i := len(f.symbols) - 1; i >= 0; i-- {
			s := f.symbols[i]
			if maxStringBytes > 0 && len(s.Name) > maxStringBytes-stringsSeen {
				return nil, "bytes"
			}
			if maxStringBytes > 0 {
				stringsSeen += len(s.Name)
			}
			if maxStringBytes > 0 && len(s.Detail) > maxStringBytes-stringsSeen {
				return nil, "bytes"
			}
			if maxNodes > 0 && len(out) >= maxNodes {
				return nil, "nodes"
			}
			if maxStringBytes > 0 {
				stringsSeen += len(s.Detail)
			}
			children := s.Children
			s.Children = nil
			out = append(out, s)
			if len(children) > 0 {
				stack = append(stack, frame{symbols: children, depth: f.depth + 1})
			}
		}
	}
	return out, ""
}

func discoveryObservations(limits DiscoveryLimits, observed, omitted uint64, node, depth, provider, timeout, bytes bool) []DiscoveryObservation {
	unknown := func(d DiscoveryDimension) DiscoveryObservation { return DiscoveryObservation{Dimension: d} }
	known := func(d DiscoveryDimension, observed, limit, omitted *uint64) DiscoveryObservation {
		return DiscoveryObservation{Dimension: d, Known: true, Observed: observed, Limit: limit, Omitted: omitted}
	}
	obs := observed
	omit := omitted
	out := []DiscoveryObservation{unknown(DiscoveryNodeCeiling), unknown(DiscoveryDepthBoundary), unknown(DiscoveryTargetSourceOmissions), unknown(DiscoveryProviderCompleteness), unknown(DiscoveryTimeoutRequestBudget), unknown(DiscoveryMessageByteBudget)}
	if node {
		limit := uint64(defaultMaxSymbolNodes)
		if limits.MaxSymbols > 0 && limits.MaxSymbols < int(limit) {
			limit = uint64(limits.MaxSymbols)
		}
		if limits.MaxFiles > 0 && limits.MaxFiles < int(limit) {
			limit = uint64(limits.MaxFiles)
		}
		out[0] = known(DiscoveryNodeCeiling, &obs, &limit, &omit)
	}
	if depth {
		limit := uint64(defaultMaxSymbolDepth)
		if limits.MaxDepth > 0 {
			limit = uint64(limits.MaxDepth)
		}
		out[1] = known(DiscoveryDepthBoundary, nil, &limit, &omit)
	}
	if omitted > 0 {
		out[2] = known(DiscoveryTargetSourceOmissions, nil, nil, &omit)
	}
	if provider {
		out[3] = known(DiscoveryProviderCompleteness, nil, nil, &omit)
	}
	if timeout {
		out[4] = known(DiscoveryTimeoutRequestBudget, nil, nil, &omit)
	}
	if bytes {
		limit := uint64(defaultMaxStringBytes)
		if limits.MaxStringBytes > 0 {
			limit = uint64(limits.MaxStringBytes)
		}
		out[5] = known(DiscoveryMessageByteBudget, nil, &limit, &omit)
	}
	return out
}
func documentSymbolKey(s lsp.DocumentSymbol) string {
	return fmt.Sprintf("%010d:%010d:%05d:%s:%s", s.SelectionRange.Start.Line, s.SelectionRange.Start.Character, s.Kind, s.Name, s.Detail)
}
func callableSymbolKind(kind int) bool { return kind == 6 || kind == 9 || kind == 12 }
func preparedItemMatches(item lsp.CallHierarchyItem, sourceURI string, symbol lsp.DocumentSymbol) bool {
	return item.URI == sourceURI && preparedItemNameMatches(item.Name, symbol.Name) && callableSymbolKind(item.Kind) && callableSymbolKind(symbol.Kind) && item.SelectionRange.Start == symbol.SelectionRange.Start && validRange(item.Range) && validRange(item.SelectionRange) && rangeContains(symbol.Range, item.Range)
}

func preparedItemNameMatches(itemName, symbolName string) bool {
	if itemName == symbolName {
		return true
	}
	if itemName == "" || !strings.HasPrefix(symbolName, "(") {
		return false
	}
	boundary := strings.Index(symbolName, ").")
	return boundary > 1 && boundary+2 < len(symbolName) && symbolName[boundary+2:] == itemName && !strings.Contains(symbolName[boundary+2:], ").")
}
func rangeContains(outer, inner lsp.Range) bool {
	beforeOrEqual := func(a, b lsp.Position) bool {
		return a.Line < b.Line || (a.Line == b.Line && a.Character <= b.Character)
	}
	return validRange(outer) && validRange(inner) && beforeOrEqual(outer.Start, inner.Start) && beforeOrEqual(inner.End, outer.End)
}
func validRange(r lsp.Range) bool {
	return r.Start.Line < r.End.Line || (r.Start.Line == r.End.Line && r.Start.Character <= r.End.Character)
}
func symbolIdentity(file SourceFile, symbol lsp.DocumentSymbol, ordinal int) string {
	return fmt.Sprintf("%s#%d:%d:%d:%s:%d", file.Path, symbol.SelectionRange.Start.Line, symbol.SelectionRange.Start.Character, symbol.Kind, symbol.Name, ordinal)
}
func canonicalPositionSeed(workspace, filePath string, ordinal int, position lsp.Position) ([]byte, error) {
	if position.Line == math.MaxUint32 || position.Character == math.MaxUint32 {
		return nil, errors.New("zero-based coordinate cannot convert to canonical one-based uint32")
	}
	return seedformat.EncodeCanonicalRetained(seedformat.File{SchemaVersion: seedformat.Version, CoordinateConvention: seedformat.CoordinateConvention, Seeds: []seedformat.Seed{{Type: seedformat.PositionType, Position: &seedformat.Position{Label: fmt.Sprintf("census-%06d", ordinal), Path: filePath, Line: uint64(position.Line) + 1, Column: uint64(position.Character) + 1}}}}, workspace)
}
func cloneSlice[T any](values []T) []T {
	if values == nil {
		return nil
	}
	clone := make([]T, len(values))
	copy(clone, values)
	return clone
}

func cloneDiscovery(d Discovery) Discovery {
	d.Accounting.Files = cloneSlice(d.Accounting.Files)
	d.Accounting.Symbols = cloneSlice(d.Accounting.Symbols)
	d.FileLedger.Entries = cloneSlice(d.FileLedger.Entries)
	d.SymbolLedger.Entries = cloneSlice(d.SymbolLedger.Entries)
	d.Targets = cloneSlice(d.Targets)
	for i := range d.Targets {
		d.Targets[i] = cloneTarget(d.Targets[i])
	}
	d.EnumerationSymbols = cloneSlice(d.EnumerationSymbols)
	d.ProviderFailures = cloneSlice(d.ProviderFailures)
	for i := range d.ProviderFailures {
		if d.ProviderFailures[i].FileOrdinal != nil {
			v := *d.ProviderFailures[i].FileOrdinal
			d.ProviderFailures[i].FileOrdinal = &v
		}
		if d.ProviderFailures[i].SymbolOrdinal != nil {
			v := *d.ProviderFailures[i].SymbolOrdinal
			d.ProviderFailures[i].SymbolOrdinal = &v
		}
	}
	d.IncompleteCauses = cloneSlice(d.IncompleteCauses)
	for i := range d.IncompleteCauses {
		if d.IncompleteCauses[i].FileOrdinal != nil {
			v := *d.IncompleteCauses[i].FileOrdinal
			d.IncompleteCauses[i].FileOrdinal = &v
		}
		if d.IncompleteCauses[i].SymbolOrdinal != nil {
			v := *d.IncompleteCauses[i].SymbolOrdinal
			d.IncompleteCauses[i].SymbolOrdinal = &v
		}
	}
	d.Observations = cloneSlice(d.Observations)
	for i := range d.Observations {
		if d.Observations[i].Observed != nil {
			v := *d.Observations[i].Observed
			d.Observations[i].Observed = &v
		}
		if d.Observations[i].Limit != nil {
			v := *d.Observations[i].Limit
			d.Observations[i].Limit = &v
		}
		if d.Observations[i].Omitted != nil {
			v := *d.Observations[i].Omitted
			d.Observations[i].Omitted = &v
		}
	}
	return d
}

// StaticFiles is a convenient immutable FileEnumerator for callers that already
// hold a bounded canonical denominator.
type StaticFiles []SourceFile

func (s StaticFiles) Enumerate(context.Context) ([]SourceFile, error) {
	return append([]SourceFile(nil), s...), nil
}

// EnumerateWorkspace converts the shared root-confined source discovery records
// into canonical source-file entries. Directories are not denominator members.
func EnumerateWorkspace(workspace string, roots []string, language func(string) string) ([]SourceFile, error) {
	records, err := source.Discover(source.Request{Base: workspace, Inputs: append([]string(nil), roots...)})
	if err != nil {
		return nil, err
	}
	return workspaceSourceFiles(workspace, records, language), nil
}

// EnumerateWorkspaceContext performs context-aware, traversal-bounded discovery.
// MaxAccepted counts only readable regular files surviving exclusion-first filters.
func EnumerateWorkspaceContext(ctx context.Context, workspace string, roots []string, language func(string) string, filters Filters, limits source.Limits, prunedDirectories ...string) ([]SourceFile, error) {
	request := source.Request{Base: workspace, Inputs: append([]string(nil), roots...), AllowDot: true, PrunedDirectories: append([]string(nil), prunedDirectories...)}
	request.Accept = func(record source.Record) bool {
		return record.Kind == source.SourceRegularFile && record.Inclusion == source.Included && selectPath(filters.Includes, filters.Excludes, record.Name)
	}
	records, err := source.DiscoverContext(ctx, request, limits)
	if err != nil {
		return nil, err
	}
	return workspaceSourceFiles(workspace, records, language), nil
}

// EnumerateWorkspaceUnbounded enumerates the selected roots until done or canceled.
func EnumerateWorkspaceUnbounded(ctx context.Context, workspace string, roots []string, language func(string) string, filters Filters, prunedDirectories ...string) ([]SourceFile, error) {
	records, err := source.DiscoverUnboundedContext(ctx, source.Request{Base: workspace, Inputs: append([]string(nil), roots...), AllowDot: true, PrunedDirectories: append([]string(nil), prunedDirectories...)})
	if err != nil {
		return nil, err
	}
	return workspaceSourceFiles(workspace, records, language), nil
}

// PreparedWorkspaceFiles adapts a caller's already verified traversal without
// re-enumeration. These remain metadata; discovery must still validate identities,
// apply filters, and supply each document through its owned runtime.
func PreparedWorkspaceFiles(workspace string, records []source.Record) []SourceFile {
	return workspaceSourceFiles(workspace, records, source.LanguageID)
}

func workspaceSourceFiles(workspace string, records []source.Record, language func(string) string) []SourceFile {
	out := make([]SourceFile, 0, len(records))
	for _, record := range records {
		if record.Kind == source.SourceDirectory {
			continue
		}
		entry := SourceFile{Path: record.Name}
		absolute := filepath.Join(workspace, filepath.FromSlash(record.Name))
		entry.URI = fileuri.FromPath(absolute)
		if language != nil {
			entry.LanguageID = language(record.Name)
		}
		if record.Inclusion == source.Unavailable {
			entry.Disposition = census.FileUnreadable
		}
		if record.Inclusion != source.Included && record.Inclusion != source.Unavailable {
			entry.Disposition = census.FileUnsupported
		}
		out = append(out, entry)
	}
	return out
}
