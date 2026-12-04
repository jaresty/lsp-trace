//go:build darwin || linux

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"syscall"
	"time"

	"lsp-trace/internal/censusacquisition"
	pilot "lsp-trace/internal/censuslineagepilot"
	product "lsp-trace/internal/privatehostproductv3"
	"lsp-trace/internal/publication"
	"lsp-trace/internal/session"
	"lsp-trace/sessionruntime"
)

// Private, unadvertised, deliberately distinct from old inventory config/wire.
// RuntimeGrantSHA256 is an explicit current caller grant, NOT authentication.
// Neither setup nor preview creates original claims or starts any provider.
type hostProductRequestV3 struct {
	Schema                                                             string
	Configuration                                                      product.Config
	CensusArguments                                                    []string
	Policy                                                             pilot.ScopeEffectivePolicyPrivateV2
	RevisionAssertion, AuxiliaryRoot, ServerSHA256, RuntimeGrantSHA256 string
	ApplicationAllowance, BootstrapAllowance                           pilot.PageCostPrivateV3
	PayloadBytes, ComputationUnitBytes                                 uint64
	OperationTimeoutMS, ExchangeTimeoutMS                              int
	FileDenominator                                                    int
}

func hostProductRequestDigestV3(r hostProductRequestV3) string {
	r.RuntimeGrantSHA256 = ""
	b, _ := json.Marshal(r)
	return pilot.Digest(b)
}
func hostProductProducerDigestV3(r hostProductRequestV3) string {
	b, _ := json.Marshal(struct {
		Args             []string
		Policy           pilot.ScopeEffectivePolicyPrivateV2
		Revision, Server string
	}{r.CensusArguments, r.Policy, r.RevisionAssertion, r.ServerSHA256})
	return pilot.Digest(b)
}
func readHostProductRequestV3(path string) (hostProductRequestV3, error) {
	var r hostProductRequestV3
	raw, e := readHostProductRequestRawV3(path)
	if e != nil {
		return r, e
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if d.Decode(&r) != nil {
		return r, product.ErrInvalid
	}
	b, _ := json.Marshal(r)
	if !bytes.Equal(raw, b) || r.Schema != "private-existing-host-request.v3.1" || product.ValidateConfig(r.Configuration) != nil || r.Configuration.ProducerConfigSHA256 != hostProductProducerDigestV3(r) || r.OperationTimeoutMS < 1 || r.OperationTimeoutMS > 3600000 || r.ExchangeTimeoutMS < 1 || r.ExchangeTimeoutMS > r.OperationTimeoutMS || r.FileDenominator < 1 || r.PayloadBytes < 1 || r.PayloadBytes > 1<<20 || r.ComputationUnitBytes < 1 || r.ComputationUnitBytes > 16<<20 || r.ApplicationAllowance.LogicalBytes == 0 || r.ApplicationAllowance.ReadHashBytes == 0 || r.ApplicationAllowance.WriteBytes == 0 || r.ApplicationAllowance.Work == 0 || r.BootstrapAllowance.LogicalBytes == 0 || r.BootstrapAllowance.ReadHashBytes == 0 || r.BootstrapAllowance.Work == 0 {
		return r, product.ErrInvalid
	}
	o, e := parseCensusCLIOptions(r.CensusArguments)
	if e != nil || !o.PrivateEnumerationProjection || o.Profile != "" || o.ConfigPath != "" || o.Server == "" || !filepath.IsAbs(o.Server) || o.PrivateInventoryConfigPath != "" || o.PrivateProviderProbePath != "" || o.PrivateAcquisitionDiagnosticPath != "" || o.PrivateControlFlowDiagnosticPath != "" || o.Catalog || o.EnumerationPreflight || o.Resume != "" || hostProductLexicalRelatedV3(o.Workspace, r.AuxiliaryRoot) || hostProductLexicalRelatedV3(o.Workspace, r.Configuration.Store) || hostProductLexicalRelatedV3(r.AuxiliaryRoot, r.Configuration.Store) {
		return r, product.ErrInvalid
	}
	if r.Policy.Planning.MaxBatchTargets != o.MaxBatchTargets || r.Policy.MaxNodes != o.MaxNodes || r.Policy.TimeoutMS != int(o.Timeout.Milliseconds()) || r.Policy.RequestTimeoutMS != int(o.RequestTimeout.Milliseconds()) || r.Policy.Planning.DownDepth != o.DownDepth || r.Policy.Planning.UpDepth != o.UpDepth {
		return r, product.ErrInvalid
	}
	return r, nil
}
func hostProductMailboxV3(r hostProductRequestV3) product.Mailbox {
	return product.Mailbox{Directory: filepath.Join(r.AuxiliaryRoot, fmt.Sprintf("mailbox-%08d", r.Configuration.AllowanceRevision)), MaxRequestBytes: r.Configuration.MaxRequestBytes, MaxResponseBytes: r.Configuration.MaxResponseBytes, ExchangeTimeout: time.Duration(r.ExchangeTimeoutMS) * time.Millisecond}
}
func setupHostProductV3(r hostProductRequestV3) error {
	// Root must already be private and canonical before provider creation. Only
	// this explicit setup creates owned child directories, never global resources.
	o, e := parseCensusCLIOptions(r.CensusArguments)
	if e != nil {
		return e
	}
	for _, root := range []string{r.AuxiliaryRoot, r.Configuration.Store, o.PublicationRoot} {
		if !filepath.IsAbs(root) || filepath.Clean(root) != root {
			return product.ErrInvalid
		}
		if e := os.Mkdir(root, 0700); e != nil && !os.IsExist(e) {
			return e
		}
		actual, e := filepath.EvalSymlinks(root)
		st, se := os.Lstat(root)
		if e != nil || se != nil || actual != root || !st.IsDir() || st.Mode().Perm() != 0700 {
			return product.ErrInvalid
		}
	}
	roots := []string{o.Workspace, r.AuxiliaryRoot, r.Configuration.Store, o.PublicationRoot}
	for i := range roots {
		for j := i + 1; j < len(roots); j++ {
			if censusInventoryRelatedPathsPrivate(roots[i], roots[j]) {
				return product.ErrInvalid
			}
		}
	}
	if e := product.Initialize(r.Configuration); e != nil {
		return e
	}
	return product.PrepareMailbox(hostProductMailboxV3(r).Directory)
}
func hostProductPreviewV3(ctx context.Context, r hostProductRequestV3) (pilot.FrozenScopePrivateV2, error) {
	o, e := parseCensusCLIOptions(r.CensusArguments)
	if e != nil {
		return pilot.FrozenScopePrivateV2{}, e
	}
	files, e := enumerateCensusPreflightContextPrivate(ctx, o)
	if e != nil {
		return pilot.FrozenScopePrivateV2{}, e
	}
	if len(files) != r.FileDenominator || len(files) > r.Policy.MaxNominationFiles {
		return pilot.FrozenScopePrivateV2{}, product.ErrInvalid
	}
	// This bounded source unit starts from the native Census enumerator, not graph
	// membership. Larger total application staging remains an explicit limitation.
	return pilot.FreezeCensusScopePrivateV2(ctx, o.Workspace, r.RevisionAssertion, files, r.Policy)
}
func hostProductServerPinV3(r hostProductRequestV3) error {
	o, e := parseCensusCLIOptions(r.CensusArguments)
	if e != nil {
		return e
	}
	f, e := os.OpenFile(o.Server, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if e != nil {
		return e
	}
	defer f.Close()
	st, e := f.Stat()
	if e != nil || !st.Mode().IsRegular() || st.Size() > 64<<20 {
		return product.ErrInvalid
	}
	raw, e := io.ReadAll(io.LimitReader(f, 64<<20+1))
	if e != nil || len(raw) > 64<<20 || pilot.Digest(raw) != r.ServerSHA256 {
		return product.ErrInvalid
	}
	return nil
}
func encodeHostProductV3(out io.Writer, v any) int {
	if json.NewEncoder(out).Encode(v) != nil {
		return 1
	}
	return 0
}
func acquireHostProductWithCleanupV3(ctx context.Context, r hostProductRequestV3, frozen pilot.FrozenScopePrivateV2, o censusCLIOptions, c censusCoreConfig, out, errout io.Writer, cleanupGrace time.Duration) int {
	return acquireHostProductWithHookV3(ctx, r, frozen, o, c, out, errout, cleanupGrace, nil)
}

// Application-only hook binds the native observed denominator. The legacy
// helper supplies nil and retains its exact request/grant/wire behavior.
func acquireHostProductWithHookV3(ctx context.Context, r hostProductRequestV3, frozen pilot.FrozenScopePrivateV2, o censusCLIOptions, c censusCoreConfig, out, errout io.Writer, cleanupGrace time.Duration, discovered func(*hostProductRequestV3, pilot.EnumerationOriginPrivateV2) error) (resultCode int) {
	var err error
	phase := "ORIGINAL_RETENTION_ROOTS"
	failure := newApplicationFailure(r) // before discovery changes Requested/config
	rootIdentity, _ := os.Lstat(r.AuxiliaryRoot)
	var sessionCode *int
	stops, joins := 0, 0
	cleanupOK, startupOwned := false, false
	defer func() {
		if resultCode != 0 {
			if discovered != nil && publishApplicationFailure(ctx, r, rootIdentity, failure, phase, err, sessionCode, stops, joins, cleanupOK, startupOwned) != nil {
				fmt.Fprintln(errout, "private application: SafeDiagnosticStatus=UNAVAILABLE")
			}
			product.DeliverEarlyFailure(r.Configuration, phase, pilot.ScopeFailureClassPrivateV2(err))
		}
	}()
	var pair [2]*publication.ContentRetentionRoot
	for i := range pair {
		path := filepath.Join(r.AuxiliaryRoot, fmt.Sprintf("raw-%d", i))
		if err = os.Mkdir(path, 0700); err != nil {
			return 1
		}
		pair[i], err = publication.OpenContentRetentionRoot(ctx, path)
		if err != nil {
			return 1
		}
		defer pair[i].Close()
	}
	source, err := publication.OpenSourceProtectionRootPrivateV2(ctx, o.Workspace)
	if err != nil {
		return 1
	}
	defer source.Close()
	roots, err := pilot.NewProducerPacketRootsPrivateV2(ctx, pair, source, nil)
	if err != nil {
		return 1
	}
	ledgerPath := filepath.Join(r.AuxiliaryRoot, "ledger")
	if os.Mkdir(ledgerPath, 0700) != nil {
		return 1
	}
	ledger, err := pilot.CreatePageLedgerPrivateV3(ctx, ledgerPath, r.Configuration.Application, r.ApplicationAllowance)
	if err != nil {
		return 1
	}
	defer ledger.Close()
	current := c.runner
	if discovered != nil && current.diagnosticRoot == "" && current.diagnosticSelector == "" {
		current.diagnosticRoot, current.diagnosticSelector = r.AuxiliaryRoot, applicationStartupSelector
	}
	startupOwned = current.diagnosticRoot == r.AuxiliaryRoot && current.diagnosticSelector == applicationStartupSelector
	current.parent = ctx
	current.shutdownManagedByCaller = true
	var id censusacquisition.SessionIdentity
	current.observeStart = func(s sessionruntime.StartResult) {
		failure.StartupAttemptID = string(s.AttemptID)
		id = censusacquisition.SessionIdentity{SessionID: s.SessionID, Generation: s.Generation}
	}
	current.observeStop = func(s session.LifecycleResult) { stops++; cleanupOK = string(s.Failure) == "" }
	current.joinAfterStop = func() {
		joins++
		done, cancel := context.WithTimeout(context.Background(), cleanupGrace)
		defer cancel()
		if current.manager.Shutdown(done) != nil {
			cleanupOK = false
		}
	}
	var transfer product.Transfer
	terminalReason := ""
	phase = "ORIGINAL_SESSION_START"
	code := productionCensusCoreDependencies().runSession(current, func(live context.Context, runtime *initializedAcquisitionRuntime) int {
		if runtime == nil || runtime.manager != current.manager {
			return 1
		}
		phase = "ORIGINAL_SESSION_LEASE"
		err = current.manager.WithReadySessionLease(live, sessionruntime.SessionLeaseRequest{SessionID: id.SessionID, Generation: id.Generation, Workspace: o.Workspace}, func(leased context.Context) error {
			phase = "ORIGINAL_CENSUS_DISCOVERY"
			var origin pilot.EnumerationOriginPrivateV2
			var report pilot.ScopeDiscoveryReportPrivateV2
			var e error
			if discovered == nil {
				origin, report, e = pilot.DiscoverScopePrivateV2(leased, frozen, runtime.manager, id)
				failure.observeScopeFailure(report.FailureObservationPrivateV2())
			} else {
				var terminal pilot.TerminalDiscoveryOutcomePrivateV2
				origin, terminal, report, e = pilot.DiscoverScopeOutcomePrivateV2(leased, frozen, runtime.manager, id)
				failure.observeScopeFailure(report.FailureObservationPrivateV2())
				terminalReason = terminal.Reason()
			}
			if e != nil {
				return e
			}
			if terminalReason != "" {
				return nil
			}
			if discovered != nil {
				phase = "ORIGINAL_DISCOVERY_BINDING"
				if e = discovered(&r, origin); e != nil {
					if e == errApplicationUnitSemanticPolicy {
						terminalReason = "UNIT_SEMANTIC_POLICY_PAUSE"
						return nil
					}
					return e
				}
			}
			captures := make([]pilot.OpaqueSuccessfulV2Capture, 0, origin.BatchCount())
			for i := 0; i < origin.BatchCount(); i++ {
				b, e := origin.Batch(i)
				if e != nil {
					return e
				}
				phase = "ORIGINAL_CAPTURE_BATCH"
				v, e := pilot.AcquireScopeBatchPrivateV2(leased, runtime.manager, origin, b)
				if e != nil {
					return e
				}
				captures = append(captures, v)
			}
			phase = "ORIGINAL_PAGED_OWNER"
			pages, e := pilot.NewProducerPagesPrivateV3(ctx, frozen, origin, captures, roots, pilot.PagePolicyPrivateV3{PayloadBytes: r.PayloadBytes, ComputationUnitBytes: r.ComputationUnitBytes, ConfigSHA256: r.Configuration.ProducerConfigSHA256}, ledger)
			if e != nil {
				return e
			}
			phase = "ORIGINAL_PAGES"
			revision, _, e := pages.Advance(ctx, 1, r.Configuration.Exchange, "")
			if e != nil {
				return e
			}
			phase = "ORIGINAL_CHECKPOINT_EXPORT"
			raw, e := pages.ExportRetainedCheckpointPrivateV3(ctx, revision, pilot.Digest([]byte(r.Configuration.Application+"/existing-host-retained")), r.Configuration.Exchange)
			if e != nil {
				return e
			}
			var spec pilot.ScopeSpecPrivateV2
			if json.Unmarshal(frozen.SpecBytes(), &spec) != nil {
				return product.ErrInvalid
			}
			transfer = product.Transfer{Manifest: raw, Spec: spec, LedgerPath: ledgerPath}
			return nil
		})
		if err != nil {
			return 1
		}
		return 0
	})
	sessionCode = &code
	if code != 0 || err != nil || stops != 1 || joins != 1 || !cleanupOK {
		return 1
	}
	if terminalReason != "" {
		raw, _ := json.Marshal(struct {
			Reason, ScopeSHA256                  string
			Authority                            int
			Accepted                             bool
			SourceCompleteness, AbsenceInference string
		}{terminalReason, pilot.Digest(frozen.ManifestBytes()), 0, false, "UNKNOWN", "PROHIBITED"})
		if os.WriteFile(filepath.Join(r.AuxiliaryRoot, "application-terminal-discovery.json"), raw, 0600) != nil {
			return 1
		}
		return 0
	}
	phase = "ORIGINAL_TRANSFER"
	transfer.Cleanup = product.Lifecycle{OriginalStopCalls: stops, OriginalJoinCalls: joins, InnerGraceful: cleanupOK, RoleCleanup: "UNOBSERVED_HOST_ROLE_RETURN"}
	if product.WriteTransfer(filepath.Join(r.AuxiliaryRoot, "transfer.json"), transfer) != nil {
		return 1
	}
	return encodeHostProductV3(out, struct{ Profile, Status string }{product.Profile, "ORIGINAL_PAGES_EXPORTED_CLEANUP_VERIFIED"})
}
