//go:build darwin

package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"lsp-trace/internal/acquisition"
	"os"
	"os/signal"
	"sort"
	"syscall"
	"time"

	"lsp-trace/internal/acquisition/sessionclient"
	"lsp-trace/internal/acquisitionmanifest"
	ai "lsp-trace/internal/applicationinventory"
	"lsp-trace/internal/captureset"
	"lsp-trace/internal/censusacquisition"
	"lsp-trace/internal/censussourceplan"
	"lsp-trace/internal/discoveryfailure"
	"lsp-trace/internal/inventorysuccessor"
	"lsp-trace/internal/lsp"
	"lsp-trace/internal/prepareselector"
	product "lsp-trace/internal/privatehostproductv3"
	"lsp-trace/internal/publication"
	"lsp-trace/sessionruntime"
)

// Acquisition-only normal-folder lane. Preparation records are metadata, not
// provider authority. Exactly one existing bounded partition enclosure is funded
// here; larger scopes refuse before runtime construction rather than resetting
// cumulative balances per partition. No result is promoted to an inventory.
func runCensusFolderAcquisition(o censusCLIOptions, cfg censusCoreConfig, stderr io.Writer, output ...io.Writer) int {
	return runCensusFolderAcquisitionTo(o, cfg, stderr, runCensusFolderController, output...)
}

type folderControllerSink func(context.Context, censusCLIOptions, product.InventoryNativeInputsV3, []product.InventoryTargetV3, []ai.Lead, io.Writer, product.ApplicationGrant, string, inventorysuccessor.DiscoveryProducer, inventorysuccessor.DiscoveryCompletion) error

func runCensusFolderAcquisitionTo(o censusCLIOptions, cfg censusCoreConfig, stderr io.Writer, controller folderControllerSink, output ...io.Writer) int {
	stdout := io.Discard
	if len(output) == 1 {
		stdout = output[0]
	}
	fail := func(stage censusFailureStage, err error) int {
		return writeCensusFailure(stderr, stage, o.Machine, err)
	}
	p := cfg.folderPreparation
	if p == nil || p.workspace != o.Workspace || p.runRoot != o.PublicationRoot || cfg.folderStarter == nil || len(p.records) > censusMaxDiscoveredEntries {
		return fail(censusStageConfig, errors.New("folder preparation binding unavailable"))
	}
	if !o.FolderInvocation && (o.DownDepth > 1 || o.UpDepth > 1) {
		return fail(censusStageDiscovery, errNativeCatalogBoundReached)
	}
	files := censusacquisition.PreparedWorkspaceFiles(o.Workspace, p.records)
	// Partition only acquisition candidates. The paid preparation records and
	// full discovery denominator remain intact, including excluded/unavailable
	// entries. This metadata selection grants no runtime or original custody.
	selected, err := censusacquisition.SelectedSourceFiles(o.Workspace, files, censusacquisition.Filters{Includes: o.Includes, Excludes: o.Excludes})
	if err != nil {
		return fail(censusStageDiscovery, err)
	}
	plan, err := censussourceplan.Build(selected, o.Workspace, censusNativeSourcePartitionSize)
	if err != nil {
		return fail(censusStageDiscovery, err)
	}
	if err := censussourceplan.Validate(plan, censusNativeSourcePartitionSize); err != nil {
		return fail(censusStageDiscovery, err)
	}
	if len(plan.Partitions) != 1 {
		return fail(censusStageDiscovery, errNativeCatalogBoundReached)
	}
	// Hash bounded metadata using the existing checked marshal. This binding is
	// neither a source-content revision nor a claim of filesystem completeness.
	prepared, err := censusInventoryMarshal(p.records, 4<<20)
	if err != nil {
		return fail(censusStageDiscovery, err)
	}
	// One shared window is conservatively no longer than either caller timeout;
	// no per-request refresh can renew it.
	deadline := time.Now().Add(min(o.Timeout, o.RequestTimeout, 15*time.Second))
	if o.DurableDescribe || o.DurableInventory {
		if o.durableDeadline.IsZero() || !time.Now().Before(o.durableDeadline) {
			return fail(censusStageConfig, errNativeCatalogDeadlineReached)
		}
		if o.durableDeadline.Before(deadline) {
			deadline = o.durableDeadline
		}
	}
	parent, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	ctx, cancel := context.WithDeadline(parent, deadline)
	defer cancel()
	start := cfg.runner.start
	start.Deadline = deadline
	construction := sessionruntime.PrivateDiscoveryConstruction{FrozenCensusTraffic: true, CaptureOwnedMethods: true, NewStarter: cfg.folderStarter, Start: start, Limits: censusPrivateDiscoveryLimits(), Deadline: deadline}
	// Automatic inventory has broad structural scope. Legacy query depths do
	// not silently remove a direction; the original one-hop/resource caps remain.
	construction.CaptureCallDirections = sessionruntime.PrivateCallsIncoming | sessionruntime.PrivateCallsOutgoing
	if o.FolderInvocation {
		construction.FolderDepths = sessionruntime.FolderMixedDepths{Enabled: true, Down: o.DownDepth, Up: o.UpDepth}
	}
	for _, f := range plan.Files {
		construction.Members = append(construction.Members, sessionruntime.PrivateDiscoveryMember{Path: f.Path, URI: f.URI, LanguageID: f.LanguageID})
	}
	members, runtime := inventorysuccessor.PrivateDiscoveryConstructionIdentityV2(construction)
	binding := inventorysuccessor.PrivateDiscoveryBindingV2{Revision: censusInventorySourceRevision, PlanIdentity: censusInventoryDigest([]byte(plan.Identity)), DenominatorDigest: censusInventoryDigest(prepared), MemberDigest: members, Workspace: o.Workspace, RuntimeFingerprint: runtime, Deadline: deadline, Limits: construction.Limits}
	attempt := censusInventoryDigest([]byte(o.PublicationRoot))
	binding.BindFrozenCensusWork(construction, attempt)
	path, err := censusOwnedDirectory(o.PublicationRoot, "folder-acquisition", true)
	if err != nil {
		return fail(censusStageConfig, err)
	}
	root, err := publication.OpenRoot(path)
	if err != nil {
		return fail(censusStageConfig, err)
	}
	op, err := inventorysuccessor.OpenLocalFolderDiscoveryV1(ctx, root, binding, attempt)
	if err != nil {
		return fail(censusStageAcquisition, errors.Join(err, root.Close()))
	}
	return executeFirstFolder(ctx, o, files, op, root, construction, stdout, controller, fail)
}
func executeFirstFolder(ctx context.Context, o censusCLIOptions, files []censusacquisition.SourceFile, op inventorysuccessor.PrivateDiscoveryOperationV2, root *publication.Root, construction sessionruntime.PrivateDiscoveryConstruction, stdout io.Writer, controller folderControllerSink, fail func(censusFailureStage, error) int) int {
	deadline := construction.Deadline
	// Execute cannot invoke NewStarter until Reserve and independent readback
	// have succeeded. Its concrete runtime retains custody through cleanup.
	// The completed owner, not this closure, releases the result.
	callback := censusFolderDiscovery(o, files)
	if o.FolderInvocation {
		callback = censusMixedFolderDiscovery(o, files)
	}
	err := op.Execute(ctx, construction, callback)
	// Complete records FAILED/INDETERMINATE without refund when execution fails;
	// successful readback is required before considering acquisition closed.
	completion := op.Complete(ctx)
	if err := errors.Join(err, completion, root.Close()); err != nil {
		return fail(censusStageAcquisition, err)
	}
	if !op.OwnedMethods().Available() {
		return fail(censusStageAcquisition, errors.New("folder owned method originals unavailable"))
	}
	if !o.FolderInvocation && construction.CaptureCallDirections != 0 && !op.OwnedMethods().NativeCallsAvailable() {
		return fail(censusStageAcquisition, errors.New("folder directional originals unavailable"))
	}
	// Every retained callable gets its own one-shot, separately bounded native
	// conversion. Discovery credit is not reused and no provider is started.
	var natives []inventorysuccessor.PrivateRetainedNativeCallsV1
	for index := 0; index < op.OwnedMethods().NativeCallCount(); index++ {
		path, err := censusOwnedDirectory(o.PublicationRoot, fmt.Sprintf("folder-native-%03d", index), true)
		if err != nil {
			return fail(censusStageAssembly, err)
		}
		nativeRoot, err := publication.OpenRoot(path)
		if err != nil {
			return fail(censusStageAssembly, err)
		}
		native, transferErr := inventorysuccessor.TransferLocalFolderNativeCallsV1(ctx, nativeRoot, op, index)
		if err := errors.Join(transferErr, nativeRoot.Close()); err != nil {
			return fail(censusStageAssembly, err)
		}
		natives = append(natives, native)
	}
	// The controller alone schedules M/P/S while the original selected roots are
	// held. Never eagerly prepare and then replay those one-shot owners.
	var terminal bytes.Buffer
	consume := func(inputs product.InventoryNativeInputsV3, targets []product.InventoryTargetV3, leads []ai.Lead) error {
		grant, err := product.InventoryLocalGrantV3(deadline, uint64(len(leads)+2), applicationCoordinatorQuote(1, 16))
		if err != nil {
			return err
		}
		path, err := censusOwnedDirectory(o.PublicationRoot, "folder-controller", true)
		if err != nil {
			return err
		}
		root, err := publication.OpenRoot(path)
		if err != nil {
			return err
		}
		b := grant.Ceiling
		bounds := [14]uint64{b.LogicalBytes, b.ReadHashBytes, b.WriteBytes, b.Records, b.ParserBytes, b.ProviderRequests, b.ProviderMessages, b.Work, b.ActiveNS, b.Calls, b.RequestBytes, b.ResponseBytes, b.WireBytes, b.OutputBytes}
		completion := op.CompletionEvidence()
		err = inventorysuccessor.WithBoundFolderControllerV1(ctx, root, op, bounds, func(admitted [14]uint64, producer string, expected inventorysuccessor.DiscoveryProducer) error {
			if admitted != bounds {
				return product.ErrInvalid
			}
			return controller(ctx, o, inputs, targets, leads, &terminal, grant, producer, expected, completion)
		})
		return errors.Join(err, root.Close())
	}
	if o.FolderInvocation {
		sel, _, ok := op.OwnedMethods().FolderSelections()
		if !ok {
			return fail(censusStageAssembly, errors.New("frozen mixed selections required"))
		}
		leads := make([]ai.Lead, len(sel))
		for i, id := range sel {
			leads[i] = ai.Lead{ID: id, Provenance: "selected by the completed single-window mixed acquisition; no completeness or semantic acceptance"}
		}
		err = consume(nil, nil, leads)
	} else {
		err = withCensusFolderRetained(ctx, o, op, natives, consume)
	}
	if err != nil {
		return fail(censusStageAssembly, err)
	}
	// Cleanup is part of success: do not expose the terminal until retained roots
	// have closed, including errors joined by withCensusFolderRetained.
	if _, err := stdout.Write(terminal.Bytes()); err != nil {
		return fail(censusStageAssembly, err)
	}
	return 0
}

// censusFolderDiscovery is the provider callback, not authorization to open a
// session. Its full static view can include plan members with no language ID.
func censusFolderDiscovery(o censusCLIOptions, files []censusacquisition.SourceFile) func(context.Context, *sessionruntime.PrivateDiscoverySession) error {
	return censusFolderDiscoveryWithGaps(o, files, nil)
}
func censusFolderDiscoveryWithGaps(o censusCLIOptions, files []censusacquisition.SourceFile, unavailable func(string, lsp.Position) error) func(context.Context, *sessionruntime.PrivateDiscoverySession) error {
	return censusFolderDiscoveryTo(o, files, unavailable, nil)
}

func censusMixedFolderDiscovery(o censusCLIOptions, files []censusacquisition.SourceFile) func(context.Context, *sessionruntime.PrivateDiscoverySession) error {
	return censusScopedMixedDiscovery(o, files, false)
}

// The ordered cursor supplies this range only. Canonical URI sorting is for
// restrict-only membership lookup; it never reorders the frozen plan.
// groupedFolderRequest keeps acquisition's total node budget independent of
// the number of roots in each provider group.
func groupedFolderRequest(m acquisitionmanifest.Manifest, o censusCLIOptions) (acquisition.Request, error) {
	m.Limits.MaxNodes = &o.MaxNodes
	return m.FolderRequestPrivate(min(o.MaxBatchTargets, 64))
}

func censusScopedMixedDiscovery(o censusCLIOptions, files []censusacquisition.SourceFile, restricted bool) func(context.Context, *sessionruntime.PrivateDiscoverySession) error {
	return censusFolderDiscoveryTo(o, files, nil, func(ctx context.Context, s *sessionruntime.PrivateDiscoverySession, d censusacquisition.Discovery) error {
		mark := func(check sessionruntime.FolderSelectedCheck, err error) error {
			if !o.PartitionOnlyRecovery {
				return err
			}
			return check.Wrap(err)
		}
		if len(d.Targets) == 0 || len(d.Targets) > o.MaxNodes || (!o.PartitionOnlyRecovery && len(d.Targets) > o.MaxBatchTargets) {
			return mark(sessionruntime.FolderTargetCount, errNativeCatalogBoundReached)
		}
		b := censusacquisition.BatchRequest{Session: d.Session, Targets: d.Targets, UpDepth: o.UpDepth, DownDepth: o.DownDepth}
		frame := 65536
		m := b.AcquisitionManifest(acquisitionmanifest.Limits{MaxResponseBytes: &frame})
		var q acquisition.Request
		var e error
		if o.PartitionOnlyRecovery && len(d.Targets) > min(o.MaxBatchTargets, 64) {
			q, e = groupedFolderRequest(m, o)
		} else {
			q, e = m.Request(acquisitionmanifest.SliceV3)
		}
		if e != nil {
			return mark(sessionruntime.FolderRequestBuild, e)
		}
		if restricted {
			uris := make([]string, len(files))
			for i, f := range files {
				uris[i] = f.URI
			}
			sort.Strings(uris)
			decl, e := acquisition.NewFrozenQueryDeclarationPrivateV2(uris)
			if e != nil {
				return mark(sessionruntime.FolderFrozenDeclaration, e)
			}
			q, e = q.WithFrozenQueryDeclarationPrivateV2(decl)
			if e != nil {
				return mark(sessionruntime.FolderFrozenBinding, e)
			}
		}
		q.Context = s.FolderAcquisitionContext()
		if q.Context.SessionID != d.Session.SessionID || q.Context.Generation != d.Session.Generation {
			return mark(sessionruntime.FolderSessionBinding, sessionruntime.ErrPrivateDiscovery)
		}
		return mark(sessionruntime.FolderMixedAcquisition, sessionclient.AcquireFolderMixed(ctx, s, q))
	})
}

type mixedFolderDiscovery struct {
	*sessionruntime.PrivateDiscoverySession
}

func (m mixedFolderDiscovery) PrepareCallHierarchy(ctx context.Context, p lsp.PrepareCallHierarchyParams) ([]lsp.CallHierarchyItem, error) {
	return m.FolderDiscoveryPrepare(ctx, p)
}

// Only the mixed wrapper opts into the discovery adapter's decision path.
func (m mixedFolderDiscovery) PrepareSelectorDecision(ctx context.Context, p lsp.PrepareCallHierarchyParams, match func(lsp.CallHierarchyItem) bool) (prepareselector.Decision, error) {
	return m.FolderPrepareDecision(ctx, p, match)
}

func censusFolderDiscoveryTo(o censusCLIOptions, files []censusacquisition.SourceFile, unavailable func(string, lsp.Position) error, selected func(context.Context, *sessionruntime.PrivateDiscoverySession, censusacquisition.Discovery) error) func(context.Context, *sessionruntime.PrivateDiscoverySession) error {
	return func(ctx context.Context, s *sessionruntime.PrivateDiscoverySession) error {
		var client censusacquisition.DiscoveryClient = s
		candidateLimit := 0
		if selected != nil {
			candidateLimit = min(o.MaxBatchTargets, o.MaxNodes, captureset.MaxTargets)
			client = mixedFolderDiscovery{s}
		}
		uri, claim := inventorysuccessor.FirstCandidateInterval(ctx)
		discovery, err := (censusacquisition.DiscoveryAdapter{PartitionCandidateGroups: selected != nil && o.PartitionOnlyRecovery, RequireBoundInterval: inventorysuccessor.CandidateContinuationRequired(ctx), ClaimOverflow: claim, OverflowURI: uri, Workspace: o.Workspace, Filters: censusacquisition.Filters{Includes: o.Includes, Excludes: o.Excludes}, Files: censusacquisition.StaticFiles(files), Supplier: censusPrivateDiscoverySupplier{s: s}, Client: client, Limits: censusacquisition.DiscoveryLimits{MaxPrepareCandidates: candidateLimit, MaxFiles: censusNativeSourcePartitionSize, MaxSymbols: o.MaxNodes, MaxDepth: censusMaxSourceDepth, MaxStringBytes: 1 << 20}}).Discover(ctx, censusacquisition.SessionIdentity{SessionID: s.SessionID(), Generation: s.Generation()})
		if err != nil {
			return err
		}
		stop := sessionruntime.FolderDiscoveryIncomplete
		if selected != nil {
			rows := make([]sessionruntime.FolderCandidate, 0)
			partial := !discovery.Complete
			ordinary := o.PartitionOnlyRecovery && s.OrdinaryPartitionCandidateCapture()
			for _, r := range discovery.EnumerationSymbols {
				if r.Kind != 6 && r.Kind != 9 && r.Kind != 12 {
					continue
				}
				if !ordinary && len(rows) == sessionruntime.MaxFolderCandidateRows {
					partial = true
					break
				}
				if r.FileOrdinal < 0 || r.FileOrdinal >= len(discovery.FileLedger.Entries) {
					return sessionruntime.ErrPrivateDiscovery
				}
				path := discovery.FileLedger.Entries[r.FileOrdinal].Identity
				var uri string
				for _, f := range files {
					if f.Path == path {
						uri = f.URI
						break
					}
				}
				if uri == "" {
					return sessionruntime.ErrPrivateDiscovery
				}
				rows = append(rows, sessionruntime.FolderCandidate{Ordinal: r.Ordinal, FileOrdinal: r.FileOrdinal, Kind: r.Kind, Path: path, URI: uri, Name: r.Name, Outcome: r.PrepareOutcome, Reason: r.PrepareReason, Declaration: r.DeclarationRange, Selection: r.SelectionRange})
			}
			if ordinary {
				if !candidateTraversalMatches(rows, discovery, files) {
					return sessionruntime.ErrPrivateDiscovery
				}
			}
			if err := s.StageFolderCandidates(rows, partial); err != nil {
				return err
			}
			// A successfully supplied range can contain callable rows yet have no
			// target. Preserve its observed negative results without acquiring a
			// batch or treating document, transport, or deadline failures as empty.
			if len(discovery.Targets) == 0 && len(rows) > 0 && ctx.Err() == nil && len(discovery.IncompleteCauses) == 0 {
				negativeOnly := true
				for _, f := range discovery.FileLedger.Entries {
					negativeOnly = negativeOnly && f.Disposition == censusacquisition.FileProcessed
				}
				for _, f := range discovery.ProviderFailures {
					negativeOnly = negativeOnly && f.Stage == "PREPARE_CALL_HIERARCHY" && f.Code == "UNAVAILABLE"
				}
				for _, r := range discovery.EnumerationSymbols {
					if r.Kind == 6 || r.Kind == 9 || r.Kind == 12 {
						negativeOnly = negativeOnly && (r.PrepareReason == "NO_ITEM" || r.PrepareReason == "CANDIDATE_LIMIT")
					}
				}
				if negativeOnly {
					return nil
				}
				if ordinary {
					stop = folderPrepareBlock(discovery, rows)
					if stop == "" {
						return nil
					}
				}
			}
		}
		if !discovery.Complete {
			// A partition with successful enumeration but zero returned symbols has
			// no relation work. Do not reinterpret it as semantic completeness.
			if (unavailable != nil || selected != nil) && discovery.Closure == censusacquisition.DiscoveryClosureSuccessful && discovery.Accounting.SymbolDenominator == 0 && len(discovery.Targets) == 0 && ctx.Err() == nil {
				return nil
			}
			err := incompleteFolderDiscoveryError(discovery)
			if selected != nil && o.PartitionOnlyRecovery {
				return stop.Wrap(err)
			}
			return err
		}
		if selected != nil {
			err := selected(ctx, s, discovery)
			if o.PartitionOnlyRecovery {
				return sessionruntime.FolderSelectedAcquisitionFailed.Wrap(err)
			}
			return err
		}
		var missing func(string, lsp.Position) (bool, error)
		if unavailable != nil {
			local := make(map[string]bool, len(files))
			for _, f := range files {
				local[f.URI] = true
			}
			missing = func(uri string, pos lsp.Position) (bool, error) {
				if local[uri] {
					return false, nil
				}
				return true, unavailable(uri, pos)
			}
		}
		return acquireCensusFolderRelationsWithGaps(ctx, s, discovery, o.MaxNodes, true, true, missing)
	}
}

// Called only after staging candidates, with no targets, cancellation or incomplete causes.
func folderPrepareBlock(d censusacquisition.Discovery, rows []sessionruntime.FolderCandidate) sessionruntime.FolderStopCondition {
	if len(rows) == 0 || len(rows) != len(d.ProviderFailures) {
		return sessionruntime.FolderDiscoveryIncomplete
	}
	for _, file := range d.FileLedger.Entries {
		if file.Disposition != censusacquisition.FileProcessed {
			return sessionruntime.FolderDiscoveryIncomplete
		}
	}
	// Both slices are emitted in traversal order. Refuse a missing, duplicate or reordered ordinal.
	for i, r := range rows {
		f := d.ProviderFailures[i]
		if f.SymbolOrdinal == nil || *f.SymbolOrdinal != r.Ordinal || f.FileOrdinal != nil || (i > 0 && r.Ordinal <= rows[i-1].Ordinal) || f.Stage != "PREPARE_CALL_HIERARCHY" {
			return sessionruntime.FolderDiscoveryIncomplete
		}
		if r.Reason == "NO_ITEM" && f.Code == "UNAVAILABLE" {
			return sessionruntime.FolderNoItemInFailureCheck
		}
		if r.Outcome != "QUERIED_NOT_CONFIRMED" || r.Reason != "REQUEST_FAILED" || f.Code != "REQUEST_FAILED" || f.PrepareCause != discoveryfailure.RPCServer {
			return sessionruntime.FolderDiscoveryIncomplete
		}
		// Do not turn cancellation, invalid protocol state or changed content into coverage.
		switch f.ServerCodeCategory {
		case discoveryfailure.InvalidParams, discoveryfailure.RequestFailed, discoveryfailure.ServerCodeOther:
		default:
			return sessionruntime.FolderServerCategoryNotAdmitted
		}
	}
	return ""
}
func incompleteFolderDiscoveryError(d censusacquisition.Discovery) error {
	for _, row := range d.EnumerationSymbols {
		if row.PrepareOutcome == "QUERIED_NOT_CONFIRMED" && row.PrepareReason == "MULTIPLE" {
			return sessionruntime.ErrFolderPrepareMultiple
		}
	}
	return errors.New("folder discovery incomplete; structural evidence unavailable")
}

// candidateTraversalMatches walks the original, not the staged row count. Noncallables
// can separate callable ordinals, so comparing just a contiguous ordinal range is insufficient.
func candidateTraversalMatches(rows []sessionruntime.FolderCandidate, d censusacquisition.Discovery, files []censusacquisition.SourceFile) bool {
	if len(d.EnumerationSymbols) != d.Accounting.SymbolDenominator {
		return false
	}
	i := 0
	for _, r := range d.EnumerationSymbols {
		if r.Kind != 6 && r.Kind != 9 && r.Kind != 12 {
			continue
		}
		if i >= len(rows) || r.FileOrdinal < 0 || r.FileOrdinal >= len(d.FileLedger.Entries) {
			return false
		}
		path := d.FileLedger.Entries[r.FileOrdinal].Identity
		got := rows[i]
		var uri string
		for _, f := range files {
			if f.Path == path {
				uri = f.URI
				break
			}
		}
		if uri == "" || got != (sessionruntime.FolderCandidate{Ordinal: r.Ordinal, FileOrdinal: r.FileOrdinal, Kind: r.Kind, Path: path, URI: uri, Name: r.Name, Outcome: r.PrepareOutcome, Reason: r.PrepareReason, Declaration: r.DeclarationRange, Selection: r.SelectionRange}) {
			return false
		}
		i++
	}
	return i == len(rows)
}

func acquireCensusFolderRelations(ctx context.Context, s *sessionruntime.PrivateDiscoverySession, d censusacquisition.Discovery, maxTargets int, outgoingEnabled, incomingEnabled bool) error {
	return acquireCensusFolderRelationsWithGaps(ctx, s, d, maxTargets, outgoingEnabled, incomingEnabled, nil)
}
func acquireCensusFolderRelationsWithGaps(ctx context.Context, s *sessionruntime.PrivateDiscoverySession, d censusacquisition.Discovery, maxTargets int, outgoingEnabled, incomingEnabled bool, missing func(string, lsp.Position) (bool, error)) error {
	if maxTargets < 1 || len(d.Targets) > maxTargets {
		return errNativeCatalogBoundReached
	}
	type positionKey struct {
		uri      string
		position lsp.Position
	}
	definitions := make(map[positionKey]bool)
	definition := func(uri string, position lsp.Position) error {
		key := positionKey{uri, position}
		if definitions[key] {
			return nil
		}
		if len(definitions) >= maxTargets {
			return errNativeCatalogBoundReached
		}
		// The runtime independently rejects an unsupplied/out-of-scope URI. A
		// foreign occurrence is unavailable, never silently an empty relation.
		if missing != nil {
			if absent, e := missing(uri, position); absent || e != nil {
				definitions[key] = true
				return e
			}
		}
		if _, err := s.Definition(ctx, uri, position); err != nil {
			return err
		}
		definitions[key] = true
		return nil
	}
	for _, target := range d.Targets {
		if err := ctx.Err(); err != nil {
			return err
		}
		references, err := s.References(ctx, target.URI, target.Position())
		if err != nil {
			return err
		}
		if len(references) > maxTargets {
			return errNativeCatalogBoundReached
		}
		for _, location := range references {
			if location.Range == nil {
				return errors.New("reference location unavailable")
			}
			if err := definition(location.URI, location.Range.Start); err != nil {
				return err
			}
		}
		items, err := s.PrepareCallHierarchy(ctx, lsp.PrepareCallHierarchyParams{TextDocument: lsp.TextDocumentIdentifier{URI: target.URI}, Position: target.Position()})
		if err != nil {
			return err
		}
		if len(items) > maxTargets {
			return errNativeCatalogBoundReached
		}
		for _, item := range items {
			var outgoing []lsp.CallHierarchyOutgoingCall
			if outgoingEnabled {
				outgoing, err = s.OutgoingCalls(ctx, item)
				if err != nil {
					return err
				}
			}
			if len(outgoing) > maxTargets {
				return errNativeCatalogBoundReached
			}
			for _, call := range outgoing {
				if len(call.FromRanges) > maxTargets {
					return errNativeCatalogBoundReached
				}
				for _, from := range call.FromRanges {
					if err := definition(item.URI, from.Start); err != nil {
						return err
					}
				}
			}
			if incomingEnabled {
				if _, err := s.IncomingCalls(ctx, item); err != nil {
					return err
				}
			}
		}
		// Definitions of unreferenced declarations are still observations; null
		// remains the provider's observed-empty result, not inferred absence.
		if len(references) == 0 {
			if err := definition(target.URI, target.Position()); err != nil {
				return err
			}
		}
	}
	return nil
}
