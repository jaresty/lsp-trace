//go:build darwin || linux

package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	ai "lsp-trace/internal/applicationinventory"
	cc "lsp-trace/internal/censuscontinuation"
	is "lsp-trace/internal/inventorysuccessor"
	"lsp-trace/internal/lsp"
	"lsp-trace/internal/managedprocess"
	cat "lsp-trace/internal/provisionalfeaturecatalog"
	"lsp-trace/internal/publication"
	"lsp-trace/internal/retainedprojection"
	"lsp-trace/internal/runtimeprofile"
	"lsp-trace/internal/scopejob"
	"lsp-trace/internal/sourceprojection"
	tp "lsp-trace/internal/targetpacket"
	"lsp-trace/internal/v5sourcesnapshotv3"
	"lsp-trace/sessionruntime"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"syscall"
	"time"
)

// This command adapter has no second execution ledger/controller. Storage
// reservations are independent of execution authority. All effects and exact
// transitions belong to the existing inventory owner. The constructor callback
// is process-local dependency injection, never a caller DTO or exported handle.
type censusInventoryConstruction func(ai.InventoryNativeBatchV1, time.Time, *managedprocess.OrdinaryLinuxPreparationV1) (sessionruntime.PrivateDiscoveryConstruction, error)

// These caller-only diagnostics never enter retained serialization or an owner
// allocation. Rendering is bounded and never invokes the underlying Error method;
// Unwrap preserves existing refusal classification without exposing cause text.
type censusRetainedAcquireStage uint8

const (
	censusAcquireNativeBatch censusRetainedAcquireStage = iota
	censusAcquireJobStatus
	censusAcquireConstruction
	censusAcquireReserve
	censusAcquireOpen
	censusAcquireExecuteRetained
	censusAcquireStatusAfterRetained
	censusAcquireCompleteRetained
	censusAcquirePrepareRetained
)

type censusRetainedAcquireError struct {
	stage censusRetainedAcquireStage
	cause error
}

func censusRetainedAcquireFailure(stage censusRetainedAcquireStage, cause error) error {
	if cause == nil {
		return nil
	}
	return &censusRetainedAcquireError{stage: stage, cause: cause}
}

func (e *censusRetainedAcquireError) Error() string {
	switch e.stage {
	case censusAcquireNativeBatch:
		return "retained acquire native-batch"
	case censusAcquireJobStatus:
		return "retained acquire job-status"
	case censusAcquireConstruction:
		return "retained acquire construction"
	case censusAcquireReserve:
		return "retained acquire reserve"
	case censusAcquireOpen:
		return "retained acquire open"
	case censusAcquireExecuteRetained:
		return "retained acquire execute-retained"
	case censusAcquireStatusAfterRetained:
		return "retained acquire status-after-retained"
	case censusAcquireCompleteRetained:
		return "retained acquire complete-retained"
	case censusAcquirePrepareRetained:
		return "retained acquisition completed; preparation did not complete"
	default:
		return "retained acquire unknown-stage"
	}
}

func (e *censusRetainedAcquireError) Unwrap() error { return e.cause }

type censusOwnerView struct {
	AcquisitionFunding                                           *ai.AcquisitionFundingStatus `json:",omitempty"`
	FirstFolderLink                                              *ai.FirstFolderLink          `json:",omitempty"`
	FirstFolderClaim                                             *is.InventoryNativeClaimV1   `json:",omitempty"`
	RetainedInput                                                *is.RetainedPreparerClaim    `json:",omitempty"`
	StoragePolicy                                                string
	Storage                                                      *publication.StorageStatus `json:",omitempty"`
	Schema, Store, RunID, Head, TaskID, Phase, Status, JobExpiry string
	Used, Limit, Packets                                         uint64
	Admissions                                                   int
	Enumeration                                                  *ai.InventoryEnumerationStatus   `json:",omitempty"`
	NextOperationBudget                                          *ai.InventoryOperationBudget     `json:",omitempty"`
	Acquisition                                                  *ai.InventoryRetainedAcquisition `json:",omitempty"`
	InspectionBudget                                             *ai.InventoryOperationBudget     `json:",omitempty"`
	Capability, Qualification                                    string
	Operations                                                   map[string][]string
}

const censusOwnerQualification = "BOUNDED_17_MEMBER_16_PLUS_1_PROFILE; two query-side R admissions only; exactly one Function/Method in each batch's first sorted member; revision labels are not fresh Git attestation; D and CALLS not acquired here; all other feature meaning and provider/whole-repository completeness UNKNOWN; nested Enumeration flags describe the metadata-only layer, not command availability; storage quota when present is owned-store file-content lengths plus live-copy reservations, not allocated blocks or machine resources; operation eligibility is not a capacity grant; actor labels are not authenticated independence"

func censusOwnerStatus(s ai.DurableStore, ctx context.Context, run string) (censusOwnerView, error) {
	st, e := s.JobStatus(ctx, run)
	if e != nil {
		return censusOwnerView{}, e
	}
	return censusOwnerViewFromStatus(s, ctx, st)
}
func censusOwnerViewFromStatus(s ai.DurableStore, ctx context.Context, st ai.InventoryJobStatus) (censusOwnerView, error) {
	run := st.RunID
	var e error
	v := censusOwnerView{Schema: "lsp-trace.census-owner.v1", Store: s.Directory, RunID: st.RunID, Head: st.Head, TaskID: st.TaskID, Phase: st.Phase, Status: st.Status, JobExpiry: st.JobExpiry, Used: st.Used, Limit: st.Limit, Packets: st.Packets, Admissions: st.Admissions, Enumeration: st.Enumeration, Capability: "UNSUPPORTED_SCOPE_OR_PROFILE", Qualification: censusOwnerQualification, Operations: map[string][]string{"status": censusOwnerArgv(s.Directory, "status", run)}}
	v.AcquisitionFunding = st.AcquisitionFunding
	v.NextOperationBudget = st.NextOperationBudget
	v.Acquisition = st.Acquisition
	v.RetainedInput = st.RetainedInput
	v.InspectionBudget = st.InspectionBudget
	v.StoragePolicy = "HISTORICAL_NO_STORAGE_QUOTA"
	v.Storage, e = publication.ReadStorageStatus(ctx, s.Root)
	if v.Storage != nil {
		v.StoragePolicy = "OWNED_STORE_CONTENT_LENGTH_V1"
	}
	if e != nil {
		return censusOwnerView{}, e
	}
	if st.Phase == "FirstFolderPartitionsV2" {
		v.Capability = "SPENT_OR_IN_PROGRESS_NO_REPLAY"
		v.Qualification = "Partition reservation is not authority to replay or evidence of publication."
		if st.CandidateSealReady {
			v.Status = "READY_CANDIDATE_SEAL"
			v.Capability = "EXACT_CANDIDATE_SEAL"
			v.Operations["seal"] = censusOwnerArgv(s.Directory, "seal", run, st.Head)
		} else if s.PreparedOrdinalReady(ctx, run, st.Head) {
			v.Status = "READY_PREPARED_RANGE"
			v.Capability = "EXACT_PREPARED_RANGE"
			v.Qualification = "Exact-head admission; service may refuse after paid lookup. No replay or publication."
			v.Operations["prepared-range"] = censusOwnerArgv(s.Directory, "prepared-range", run, st.Head)
		} else if action := preparedTerminalAction(ctx, s, run, st.Head); action != "" {
			v.Status = "READY_PREPARED_TERMINAL_STEP"
			v.Capability = action
			v.Operations[action] = censusOwnerArgv(s.Directory, action, run, st.Head)
		} else if s.NativePrepReady(ctx, run, st.Head) {
			v.Status = "READY_PREPARE_SOURCE_PAGE"
			v.Capability = "SOURCE_PREPARATION_ONLY"
			v.Operations["prepare-source-page"] = censusOwnerArgv(s.Directory, "prepare-source-page", run, st.Head)
		} else if s.FolderVerifyReady(ctx, run, st.Head) {
			v.Status = "VERIFY_FROZEN_PREFIX"
			v.Capability = "VERIFY_ONLY"
			v.Operations["verify-ranges"] = censusOwnerArgv(s.Directory, "verify-ranges", run, st.Head)
		} else if s.FolderRangeReady(ctx, run, st.Head) {
			v.Status = "READY_NEXT_RANGE"
			v.Capability = "EXACT_NEXT_RANGE"
			v.Operations["next-range"] = censusOwnerArgv(s.Directory, "next-range", run, st.Head)
		}
		if st.FirstFolderLink != nil {
			v.FirstFolderLink = st.FirstFolderLink
			v.Capability = "PARTITION_REVIEW_WORKFLOW_LINKED"
		}
		return v, nil
	}
	if st.Phase == "FirstFolderDiscovery" {
		v.FirstFolderClaim = st.Native
		v.FirstFolderLink = st.FirstFolderLink
		v.Capability = "SPENT_OR_IN_PROGRESS_NO_REPLAY"
		if st.FirstFolderLink != nil {
			v.Capability = "FIRST_DESCRIBE_LINKED"
		}
		v.Qualification = "Discovery reservation belongs to this owner. Controller accounting is separate. This status neither starts discovery nor grants a semantic operation."
		return v, nil
	}
	if st.Schema == "lsp-trace.inventory-retained-status.v1" || st.Schema == "lsp-trace.inventory-retained-linux-status.v1" {
		v.Capability = "RETAINED_ACQUISITION_CONTINUATION_UNAVAILABLE"
		if st.InspectionBudget != nil && st.InspectionBudget.Shortfall == 0 {
			v.Operations["inspect-retained"] = censusOwnerArgv(s.Directory, "inspect-retained", run, st.Head)
		}
		v.Qualification = "Retained acquisition only; no aggregate graph, semantic admission, review, publication, or native qualification. Unattempted families are not observed-empty. Reopened claims are uncertain-spent and cannot be replayed. Status and batch previews do not verify retained history; acquire must first pay and pass the independent prefix check."
		if st.Admissions == 2 && st.TaskID != "" && (st.Phase == "Describe" || st.Phase == "AwaitingReview") {
			v.Capability = "ORDINARY_CALLER_DESCRIBE"
			v.Qualification = "Two verified ordinary admissions; caller judgments only. Review and publication remain separate and unavailable."
			v.Operations["task"] = censusOwnerArgv(s.Directory, "task", run, st.TaskID)
			return v, nil
		}
		if st.Status == "INPUT_ADMITTED" && st.TaskID != "" {
			v.Capability = "PREPARED_DESCRIBE_INPUT_AVAILABLE"
			v.Qualification = "One same-run ordinary prepared input; read only. No worker lease, Seal, review or publication."
			v.Operations["task"] = censusOwnerArgv(s.Directory, "task", run, st.TaskID)
			return v, nil
		}
		if st.Status == "INPUT_RETAINED" && st.RetainedInput != nil {
			v.Capability = "HISTORICAL_GROUPING_EVALUATED"
			v.Qualification = "One same-run historical grouping evaluation is retained. No source admission or Describe task has been issued."
			return v, nil
		}
		if st.Status == "PARTIAL_UNCERTAIN" {
			v.Capability = "SPENT_OR_IN_PROGRESS_NO_REPLAY"
			return v, nil
		}
		if st.NextOperationBudget != nil && st.NextOperationBudget.Shortfall != 0 {
			v.Capability = "PAUSED_BUDGET_SHORTFALL"
			return v, nil
		}
		if st.Enumeration != nil && st.Enumeration.RouteDisposition != "" && st.Enumeration.RouteDisposition != "MATCHED" {
			v.Capability = st.Enumeration.RouteDisposition
			return v, nil
		}
		if st.Enumeration != nil && st.Enumeration.Closed && st.Enumeration.Counts.Selected > 0 && (st.Acquisition == nil || !st.Acquisition.Done) {
			v.Capability = "RETAINED_ACQUISITION_READY"
			if st.Acquisition != nil && st.Acquisition.Retained > 0 {
				v.Capability = "RETAINED_PREFIX_CHECK_REQUIRED"
			}
			v.Operations["acquire"] = censusOwnerArgv(s.Directory, "acquire", run, st.Head)
		}
		return v, nil
	}
	if st.Status == "PARTIAL_UNCERTAIN" {
		v.Capability = "SPENT_OR_IN_PROGRESS_NO_REPLAY"
		return v, nil
	}
	if st.TaskID != "" {
		v.Capability = "SEMANTIC_OR_PUBLICATION"
		v.Operations["task"] = censusOwnerArgv(s.Directory, "task", run, st.TaskID)
		return v, nil
	}
	if st.Limit != cat.InventoryReferenceLimitV1 {
		return v, nil
	}
	if st.Phase == "Admitted" && st.Status == "PARTIAL" && st.Admissions == 2 {
		v.Capability = "READY_TO_SEAL"
		v.Operations["seal"] = censusOwnerArgv(s.Directory, "seal", run, st.Head)
		return v, nil
	}
	if st.Phase == "ReadyForAcquisition" && st.Status == "READY" && st.Enumeration != nil && st.Enumeration.Closed && !st.Enumeration.UnknownRemainder && st.Enumeration.Counts.Selected == 17 {
		if st.NextOperationBudget != nil && st.NextOperationBudget.Shortfall != 0 {
			v.Capability = "PAUSED_BUDGET_SHORTFALL"
			return v, nil
		}
		v.Capability = "BOUNDED_ACQUISITION_READY"
		v.Operations["acquire"] = censusOwnerArgv(s.Directory, "acquire", run, st.Head)
	}
	return v, nil
}
func runCensusOwnerStart(o censusCLIOptions, out, diagnostic io.Writer) int {
	return o.startWithConstruction(out, diagnostic, censusProductionInventoryConstruction)
}
func (o censusCLIOptions) startWithConstruction(out, diagnostic io.Writer, construct censusInventoryConstruction) int {
	fail := func(e error) int { return writeCensusFailure(diagnostic, censusStageConfig, true, e) }
	if runtime.GOOS == "linux" && !managedprocess.OrdinaryLinuxSupportedV1() {
		return fail(errCensusCallerHostUnavailable)
	}
	if o.StorageBytes < 128<<10 || o.StorageBytes > 1<<50 {
		return fail(publication.ErrStorageIntegrity)
	}
	if o.OwnedLegacyControls {
		return fail(errors.New("bounded owner uses frozen limits and external semantic tasks; legacy acquisition/catalog controls require explicit --workspace route"))
	}
	if o.InventoryInterpreter == "" || o.InventoryReviewer == "" || o.InventoryInterpreter == o.InventoryReviewer {
		return fail(ai.ErrDurableInventory)
	}
	workspace, e := filepath.Abs(o.Workspace)
	if e != nil {
		return fail(e)
	}
	workspace, e = filepath.EvalSymlinks(workspace)
	if e != nil {
		return fail(e)
	}
	if o.FolderInvocation && slices.Equal(o.Sources, []string{"."}) {
		root, scope, err := censusFolderWorkspace(workspace)
		if err != nil {
			return fail(err)
		}
		workspace, o.Workspace, o.Sources = root, root, []string{scope}
	}
	var routes []ai.OrdinaryLanguageRoute
	var automatic *scopejob.SelectionPolicy
	selectedName := o.Profile
	if selectedName == "" && o.Server == "" {
		var err error
		routes, automatic, err = censusTrustedSelection(workspace)
		if errors.Is(err, errCensusProviderRequired) {
			_ = json.NewEncoder(diagnostic).Encode(map[string]any{"schema_version": "lsp-trace.census-diagnostic.v1", "status": "FAILED", "stage": "config", "code": "PROVIDER_CONFIGURATION_REQUIRED", "action": "Define a trusted user profile with an absolute command and explicit language_ids in lsp-trace/config.toml under XDG_CONFIG_HOME (default ~/.config).", "retry": false})
			return 1
		}
		if err != nil {
			return fail(err)
		}
		if len(routes) > 0 {
			if runtime.GOOS == "darwin" {
				selectedName = "automatic"
			} else if len(routes) == 1 && routes[0].Provider.Name == "gopls" && slices.Equal(routes[0].Languages, []string{"go"}) {
				// Keep Linux's paid preparation rather than passing a Darwin route.
				routes = nil
				selectedName = "gopls"
			} else {
				return fail(ordinaryProfileErrorV1())
			}
		}
	}
	profile, selection := selectedName, automatic
	ordinary := o.Server == "" && o.ConfigPath == "" && len(o.ServerArgs) == 0
	var route *ai.OrdinaryProviderRoute
	if ordinary && o.Profile != "" {
		var named []ai.OrdinaryLanguageRoute
		named, selection, e = censusTrustedRoutes(workspace, o.Profile)
		if e != nil {
			return fail(e)
		}
		if runtime.GOOS == "linux" {
			if o.Profile != "gopls" || !slices.Equal(selection.LanguageIDs, []string{"go"}) {
				return fail(ordinaryProfileErrorV1())
			}
		} else {
			route = &named[0].Provider
		}
	}
	if selection == nil {
		profile, selection, e = freezeCensusSelection(workspace, selectedName)
	}
	if e != nil {
		return fail(e)
	}
	enumeration, e := scopejob.Canonical(scopejob.Config{Workspace: workspace, Roots: o.Sources, Includes: o.Includes, Excludes: o.Excludes, Prunes: o.PrunedDirectories, Profile: profile, Language: selection.DefaultLanguage, Selection: selection, Budget: scopejob.DefaultBudget()})
	if e != nil {
		return fail(e)
	}
	config, e := ai.EnumerationConfig(enumeration)
	if e != nil {
		return fail(e)
	}
	if ordinary && (automatic != nil || route != nil || profile == "gopls") {
		queries := o.AcquisitionQueries
		if queries == 0 {
			queries = 16
		}
		logical := o.AcquisitionBytes
		if logical == 0 {
			logical = 64 << 20
		}
		limits := ai.InventoryAcquisitionLimits{LanguageRoutes: routes, Provider: route, MaxQueriesPerOperation: queries, MaxOperations: max(uint64(1), o.AcquisitionBatches), Vector: is.NewInventoryNativeProfileV1().Allocation}
		if o.AcquisitionBatches > 0 {
			_, allocation, ok := is.InventoryRetainedBatchQuoteV1(queries)
			if !ok || o.AcquisitionBatches > 1<<20 {
				return fail(ai.ErrDurableInventory)
			}
			for i, n := range allocation {
				if n != 0 && o.AcquisitionBatches > ^uint64(0)/n {
					return fail(ai.ErrDurableInventory)
				}
				limits.Vector[i] = n * o.AcquisitionBatches
			}
		}
		// Two configured batches need capacity for one paid prefix check before
		// the second launch. This is not a debit or an increase to the caller's
		// logical byte limit; reservation still quotes the actual retained prefix.
		if runtime.GOOS == "darwin" && len(routes) > 1 && o.AcquisitionBatches == 2 {
			limits.CallerGrouping = true
			limits.CallerReview = true
			limits.LocalInventory = true
			limits.PortableInventory = true
			limits.AttributedInventory = true
			// Preserve the unique live transfer within each paid batch. This does
			// not authorize staging, admission or publication.
			limits.SelectMixedPair = true
			_, stageVector := is.RetainedPreparerQuote()
			for i, n := range stageVector {
				if n > (^uint64(0)-limits.Vector[i])/2 {
					return fail(ai.ErrDurableInventory)
				}
				limits.Vector[i] += 2 * n // capacity only; each live member must fund its own stage
			}
			_, history, ok := is.InventoryRetainedHistoryQuoteV1(1, 1<<20, 32)
			if !ok {
				return fail(ai.ErrDurableInventory)
			}
			for i, n := range history {
				if n > ^uint64(0)-limits.Vector[i] {
					return fail(ai.ErrDurableInventory)
				}
				limits.Vector[i] += n
			}
		}
		if runtime.GOOS != "linux" {
			// Capacity only: charge this optional stage only after the actual single
			// member and its sole nonempty D/R+C pair are known. Default native
			// bounds and existing stored configs remain unchanged.
			if o.AcquisitionBatches == 1 {
				limits.PrepareFirst = true
				_, v := is.RetainedPreparerQuote()
				// Capacity, not spending: one bounded ordinary prefix inspection.
				_, inspection, ok := is.InventoryRetainedInspectionQuoteV1(1, 1<<20, 32)
				if !ok {
					return fail(ai.ErrDurableInventory)
				}
				for i, n := range v {
					if n > ^uint64(0)-inspection[i] {
						return fail(ai.ErrDurableInventory)
					}
					n += inspection[i]
					if n > ^uint64(0)-limits.Vector[i] {
						return fail(ai.ErrDurableInventory)
					}
					limits.Vector[i] += n
				}
			}
		}
		if o.FolderInvocation && runtime.GOOS == "darwin" && !o.SemanticFlagsExplicit && !o.AcquisitionBytesExplicit && !o.AcquisitionQueriesExplicit && !o.AcquisitionBatchesExplicit && len(limits.LanguageRoutes) == 1 {
			// The indexed owner uses one frozen provider across its partitions.
			limits.Provider = &limits.LanguageRoutes[0].Provider
			limits.LanguageRoutes = nil
		}
		config, e = ai.RetainedAcquisitionConfig(enumeration, logical, limits)
		if e == nil {
			// This ordinary path constructs scopejob.DefaultBudget above. A caller's
			// acquisition flag is not an explicitly supplied scope-job budget.
			config, e = ai.OrdinaryEnumerationFunding(config, false, o.AcquisitionBytesExplicit)
			if e == nil && runtime.GOOS == "darwin" && !o.AcquisitionBytesExplicit && !o.AcquisitionQueriesExplicit && !o.AcquisitionBatchesExplicit {
				h, vector, ok := is.InventoryRetainedBatchQuoteV1(1)
				if !ok || h > config.BudgetBytes {
					return fail(ai.ErrDurableInventory)
				}
				l := config.AcquisitionLimits
				l.DefaultUnit = is.InventoryFirstUnitV1
				l.MaxOperations = 1
				l.MaxQueriesPerOperation = 1
				l.Vector = vector
			}
			if e == nil && runtime.GOOS == "linux" {
				config, e = ai.WithRetainedLinuxPolicy(config, censusOrdinaryLinuxPolicyV1())
			}
		}
		if e != nil {
			return fail(e)
		}
	}
	if l := config.AcquisitionLimits; l != nil && l.DefaultUnit == is.InventoryFirstUnitV1 && !o.SemanticFlagsExplicit && len(l.LanguageRoutes) == 0 && (l.Provider == nil || o.FolderInvocation) {
		l.FirstFolder = true
		l.PartitionCursorV2 = true
		config, e = ai.BindFolderEnumerationFunding(config, enumeration.Budget)
		config.PreparedOperationOnly = !o.TimeoutExplicit
		config.AcquisitionLifetime = new(uint64) // zero: per-operation funding; nil is reserved for historical jobs
		if e != nil {
			return fail(e)
		}
	}
	if o.TimeoutExplicit && (config.AcquisitionLimits == nil || !config.AcquisitionLimits.FirstFolder) {
		return fail(errors.New("ordinary timeout requires first-folder route"))
	}
	if (o.CompletionByteLimit != 0 || o.CompletionPacketLimit != 0) && (config.AcquisitionLimits == nil || !config.AcquisitionLimits.FirstFolder) {
		return fail(errors.New("completion limit requires the first-folder completion route"))
	}
	dir, _, e := preflightCensusQuotaStore(workspace, o.PublicationRoot)
	if e != nil {
		return fail(e)
	}
	root, e := publication.OpenRoot(dir)
	if e != nil {
		return fail(e)
	}
	defer root.Close()
	s := ai.DurableStore{Root: root, Directory: dir}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	if e = publication.ConfigureStorage(ctx, root, o.StorageBytes); e != nil {
		return fail(e)
	}
	st, e := s.Create(ctx, config)
	if st.RunID != "" {
		_ = json.NewEncoder(diagnostic).Encode(struct {
			Schema, RunID, Store string
			StatusOperation      []string
		}{"lsp-trace.census-owner-start.v1", st.RunID, dir, censusOwnerArgv(dir, "status", st.RunID)})
	}
	if e == nil {
		st, e = s.Enumerate(ctx, st.RunID, st.Head)
	}
	if e != nil {
		return fail(e)
	}
	var v censusOwnerView
	if st.HasLiveFolderIndex() {
		v, e = censusOwnerViewFromStatus(s, ctx, st)
	} else {
		v, e = censusOwnerStatus(s, ctx, st.RunID)
	}
	if e == nil && config.AcquisitionLimits != nil && config.AcquisitionLimits.DefaultUnit == is.InventoryFirstUnitV1 && v.Capability == "RETAINED_ACQUISITION_READY" {
		if config.AcquisitionLimits.FirstFolder {
			folderConstruct := construct
			if provider := config.AcquisitionLimits.Provider; provider != nil {
				folderConstruct = bindFolderProvider(construct, provider, selection)
			}
			if selected, code := firstFolderStart(ctx, o, s, st, folderConstruct, out, diagnostic); selected {
				return code
			}
		}
		if o.TimeoutExplicit {
			return fail(errors.New("explicit folder timeout cannot authorize alternate acquisition"))
		}
		if o.CompletionByteLimit != 0 || o.CompletionPacketLimit != 0 {
			return fail(errors.New("completion limit requires the first-folder completion route"))
		}
		// Start alone drives this one step. Never execute a projected argv or loop
		// on status: preview, exact-head reservation and permit consumption revalidate.
		if e = censusAcquireInventoryBatch(ctx, s, st.RunID, v.Head, construct, s); e != nil {
			return fail(e)
		}
		v, e = censusOwnerStatus(s, ctx, st.RunID)
	}
	e = errors.Join(e, root.Close())
	if e != nil {
		return fail(e)
	}
	if e = json.NewEncoder(out).Encode(v); e != nil {
		return fail(e)
	}
	return 0
}

// writeRangeTransferRefusal deliberately does not search a joined error chain:
// a capacity cause mixed with uncertainty is not a confirmed refusal.
func writeRangeTransferRefusal(diagnostic io.Writer, e error) bool {
	type cursorCheckpoint interface {
		Unwrap() error
		CursorCheckpoint() (string, uint64, uint64)
	}
	type cursorState struct {
		Phase string `json:"phase"`
		Next  uint64 `json:"next"`
		Spent uint64 `json:"spent"`
	}
	var cursor *cursorState
	if c, ok := e.(cursorCheckpoint); ok {
		phase, next, spent := c.CursorCheckpoint()
		cursor = &cursorState{phase, next, spent}
		e = c.Unwrap()
	}
	refusal, ok := e.(*ai.RangeTransferByteRefusal)
	if !ok {
		return false
	}
	m := refusal.ByteMetrics()
	_ = json.NewEncoder(diagnostic).Encode(struct {
		Schema                string       `json:"schema"`
		Status                string       `json:"status"`
		Stage                 string       `json:"stage"`
		Ordinal               int          `json:"ordinal"`
		Scope                 string       `json:"scope"`
		RequestedBytes        uint64       `json:"requested_bytes"`
		LimitBytes            uint64       `json:"limit_bytes"`
		ScopeSpentBytes       uint64       `json:"scope_spent_bytes"`
		Cursor                *cursorState `json:"last_verified_cursor,omitempty"`
		CaptureClaimAttempted bool         `json:"capture_claim_attempted"`
		Retry                 bool         `json:"retry"`
	}{"lsp-trace.census-range-transfer-refusal.v1", ai.CapacityBytes, "FolderRangeCapture.transfer", refusal.Ordinal, refusal.Scope, m.Protected, m.Limit, m.Spent, cursor, false, false})
	return true
}

func writeCensusOwnerFailure(diagnostic io.Writer, e error) int {
	if writeRangeTransferRefusal(diagnostic, e) {
		return 1
	}
	status := "REFUSED_OR_UNCERTAIN"
	if errors.Is(e, publication.ErrStorageCapacity) {
		status = "STORAGE_CAPACITY_REFUSED_OR_UNCERTAIN"
	}
	var shortfall *ai.InventoryBudgetShortfall
	if errors.As(e, &shortfall) {
		_ = json.NewEncoder(diagnostic).Encode(struct {
			Schema, Status string
			Budget         ai.InventoryOperationBudget
		}{"lsp-trace.census-owner-refusal.v1", "PAUSED_BUDGET_SHORTFALL", shortfall.Budget})
		return 1
	}
	_ = json.NewEncoder(diagnostic).Encode(struct{ Schema, Status, Reason string }{"lsp-trace.census-owner-refusal.v1", status, "Configuration, custody, integrity, lease or accounting refused/unconfirmed. Observe the previously returned status/current-task operation and Storage accounting; exhaustion may preserve an accepted prefix or leave an attempt spent. No replay, reset, capacity extension or automatic retry."})
	return 1
}

func runCensusOwnerOperation(args []string, input io.Reader, out, diagnostic io.Writer) int {
	return runCensusOwnerOperationWithFactory(args, input, out, diagnostic, censusProductionInventoryConstruction)
}
func runCensusOwnerOperationWithFactory(args []string, input io.Reader, out, diagnostic io.Writer, construct censusInventoryConstruction) int {
	if len(args) == 0 || (args[0] != "status" && args[0] != "acquire" && args[0] != "seal" && args[0] != "inspect-retained" && args[0] != "next-range" && args[0] != "prepared-range" && args[0] != "verify-prepared" && args[0] != "terminal-prepared" && args[0] != "prepare-describe" && args[0] != "prepare-source-page" && args[0] != "verify-ranges") {
		return runCensusDurable(args, input, out, diagnostic)
	}
	fail := func(e error) int {
		if args[0] == "prepare-describe" && errors.Is(e, ai.ErrPreparedDescribeLinkBusy) {
			_ = json.NewEncoder(diagnostic).Encode(struct{ Schema, Status, Reason string }{"lsp-trace.census-owner-refusal.v1", "HANDOFF_SPENT_LINK_BUSY", ai.ErrPreparedDescribeLinkBusy.Error()})
			return 1
		}
		if args[0] == "prepare-describe" && errors.Is(e, ai.ErrPreparedDescribeAcceptanceBusy) {
			_ = json.NewEncoder(diagnostic).Encode(struct{ Schema, Status, Reason string }{"lsp-trace.census-owner-refusal.v1", "HANDOFF_SPENT_ACCEPTANCE_BUSY", ai.ErrPreparedDescribeAcceptanceBusy.Error()})
			return 1
		}
		if args[0] == "prepare-describe" && errors.Is(e, ai.ErrPreparedDescribeTaskBusy) {
			_ = json.NewEncoder(diagnostic).Encode(struct{ Schema, Status, Reason string }{"lsp-trace.census-owner-refusal.v1", "HANDOFF_SPENT_TASK_BUSY", ai.ErrPreparedDescribeTaskBusy.Error()})
			return 1
		}
		if args[0] == "prepare-describe" && errors.Is(e, is.ErrPreparedDescribeObservedBusy) {
			_ = json.NewEncoder(diagnostic).Encode(struct{ Schema, Status, Reason string }{"lsp-trace.census-owner-refusal.v1", "HANDOFF_SPENT_CONTROLLER_BUSY", e.Error()})
			return 1
		}
		if args[0] == "prepare-describe" && errors.Is(e, publication.ErrBoundFileBusy) {
			_ = json.NewEncoder(diagnostic).Encode(struct{ Schema, Status, Reason string }{"lsp-trace.census-owner-refusal.v1", "HANDOFF_CLAIM_BUSY", "The claim lock wait expired before this invocation could change the head or spend the grant. Read status before retrying."})
			return 1
		}
		return writeCensusOwnerFailure(diagnostic, e)
	}
	// Closed public grammar. No caller manifest, executable, capability or source
	// object is accepted. All non-status mutation requires the exact head token.
	n := len(args)
	if n < 4 || args[n-2] != "--store" || args[n-1] == "" || (args[0] == "status" && n != 4) || (args[0] != "status" && n != 5 && !(args[0] == "inspect-retained" && n == 7)) {
		return fail(ai.ErrDurableInventory)
	}
	root, dir, e := openSelectedCensusStore("", args[n-1])
	if e != nil {
		return fail(e)
	}
	defer root.Close()
	s := ai.DurableStore{Root: root, Directory: dir}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	run := args[1]
	switch args[0] {
	case "verify-prepared", "terminal-prepared", "prepare-describe":
		return consumePreparedTerminal(ctx, s, run, args[2], args[0], construct, out, fail)
	case "prepared-range":
		return consumePreparedOrdinal(ctx, s, run, args[2], construct, out, fail)
	case "prepare-source-page":
		return prepareAdvertisedPage(ctx, s, run, args[2], out, fail)
	case "verify-ranges":
		return verifyAdvertisedRanges(ctx, s, run, args[2], out, fail)
	case "next-range":
		return consumeAdvertisedRange(ctx, s, run, args[2], construct, out, diagnostic, fail)
	case "inspect-retained":
		requested := publication.StoredObject{}
		if n == 7 {
			size, err := strconv.Atoi(args[4])
			if err != nil {
				return fail(err)
			}
			requested = publication.StoredObject{ID: args[3], Bytes: size}
			if !requested.Valid() {
				return fail(ai.ErrDurableInventory)
			}
		}
		data, err := s.InspectRetainedAcquisition(ctx, run, args[2], requested)
		err = errors.Join(err, root.Close())
		if err != nil {
			return fail(err)
		}
		operations := map[string][]string{"status": censusOwnerArgv(dir, "status", run)}
		if data.Previous.Valid() {
			operations["inspect-previous"] = censusOwnerArgv(dir, "inspect-retained", run, data.Head, data.Previous.ID, strconv.Itoa(data.Previous.Bytes))
		}
		if err = json.NewEncoder(out).Encode(struct {
			Inspection is.InventoryRetainedInspectionDataV1
			Operations map[string][]string
		}{data, operations}); err != nil {
			return fail(err)
		}
		return 0
	case "acquire":
		e = censusAcquireInventoryBatch(ctx, s, run, args[2], construct, s)
	case "seal":
		if handled, code := sealCandidateRange(ctx, s, run, args[2], out, fail); handled {
			return code
		}
		var task ai.DurableTask
		task, e = s.Seal(ctx, run, args[2])
		e = errors.Join(e, root.Close())
		if e != nil {
			return fail(e)
		}
		if e = json.NewEncoder(out).Encode(censusOwnerTask(task, dir)); e != nil {
			return fail(e)
		}
		return 0
	}
	v, statusErr := censusOwnerStatus(s, ctx, run)
	if statusErr == nil {
		if err := json.NewEncoder(out).Encode(v); err != nil {
			e = errors.Join(e, err)
		}
	}
	e = errors.Join(e, statusErr, root.Close())
	if e != nil {
		return fail(e)
	}
	return 0
}

// Only post-acquisition operations are available here: completion cannot retry or reserve.
type censusRetainedFinisher interface {
	CompleteRetainedAcquisition(context.Context, string, string, is.InventoryRetainedResultV1) (ai.InventoryJobStatus, error)
	StageMixedPreparerInput(context.Context, string, string, is.InventoryRetainedResultV1) (publication.StoredObject, error)
	StageRetainedPreparerInput(context.Context, string, string, is.InventoryRetainedResultV1) (publication.StoredObject, error)
	JobStatus(context.Context, string) (ai.InventoryJobStatus, error)
	Seal(context.Context, string, string) (ai.DurableTask, error)
}

func censusFinishRetained(ctx context.Context, s censusRetainedFinisher, run, head string, result is.InventoryRetainedResultV1, mixed, ordinary func() bool) error {
	st, err := s.CompleteRetainedAcquisition(ctx, run, head, result)
	if err != nil {
		return censusRetainedAcquireFailure(censusAcquireCompleteRetained, err)
	}
	switch {
	case mixed():
		_, err = s.StageMixedPreparerInput(ctx, run, st.Head, result)
		if err == nil && st.Acquisition.Retained == 2 {
			var ready ai.InventoryJobStatus
			ready, err = s.JobStatus(ctx, run)
			if err == nil {
				_, err = s.Seal(ctx, run, ready.Head)
			}
		}
	case ordinary():
		_, err = s.StageRetainedPreparerInput(ctx, run, st.Head, result)
	}
	return censusRetainedAcquireFailure(censusAcquirePrepareRetained, err)
}

func censusAcquireInventoryBatch(ctx context.Context, s ai.DurableStore, run, expected string, construct censusInventoryConstruction, finish censusRetainedFinisher) error {
	batch, e := s.NativeDiscoveryBatchV1(ctx, run, expected)
	if e != nil {
		return censusRetainedAcquireFailure(censusAcquireNativeBatch, e)
	}
	if construct == nil {
		return errors.New("native provider construction unavailable")
	}
	for _, m := range batch.Members {
		if batch.Provider == nil && m.LanguageID != "go" {
			return errors.New("bounded command backend supports Go only; paid population not reduced")
		}
	}
	deadline := time.Now().Add(15 * time.Second)
	status, e := s.JobStatus(ctx, run)
	if e != nil {
		return censusRetainedAcquireFailure(censusAcquireJobStatus, e)
	}
	if status.Schema == "lsp-trace.inventory-retained-linux-status.v1" {
		return censusAcquireOrdinaryLinuxV1(ctx, s, run, expected, batch, deadline, construct)
	}
	if runtime.GOOS == "linux" {
		return ai.ErrDurableInventory
	} // no legacy Linux grant reinterpretation
	c, e := construct(batch, deadline, nil)
	if e != nil {
		return censusRetainedAcquireFailure(censusAcquireConstruction, e)
	}
	ctx, cancel := context.WithDeadline(ctx, c.Deadline)
	defer cancel()
	permit, e := s.ReserveNativeDiscoveryV1(ctx, run, expected, c)
	if e != nil {
		return censusRetainedAcquireFailure(censusAcquireReserve, e)
	}
	discovery, e := is.OpenInventoryFundedDiscoveryV1(ctx, permit, c)
	if e != nil {
		return censusRetainedAcquireFailure(censusAcquireOpen, e)
	}
	if batch.Retained {
		result, err := is.AcquireRetainedInventoryBatchV1(ctx, discovery, c)
		if err != nil {
			return censusRetainedAcquireFailure(censusAcquireExecuteRetained, err)
		}
		st, err := s.JobStatus(ctx, run)
		if err != nil {
			return censusRetainedAcquireFailure(censusAcquireStatusAfterRetained, err)
		}
		return censusFinishRetained(ctx, finish, run, st.Head, result, result.HasMixedPreparerInput, result.HasRetainedPreparerInput)
	}
	var queryURI string
	e = discovery.Execute(ctx, c, func(ctx context.Context, r *sessionruntime.PrivateDiscoverySession) error {
		for i, m := range batch.Members {
			if err := r.Supply(ctx, m.URI, m.LanguageID); err != nil {
				return err
			}
			symbols, err := r.DocumentSymbols(ctx, lsp.DocumentSymbolParams{TextDocument: lsp.TextDocumentIdentifier{URI: m.URI}})
			if err != nil {
				return err
			}
			if i == 0 {
				// No name literals, fixture rows or caller-provided offsets. Ambiguity is
				// refused rather than normalizing a selection into native authority.
				if len(symbols) != 1 || (symbols[0].Kind != 12 && symbols[0].Kind != 6) {
					return errors.New("first member must have exactly one Function (12) or Method (6) in bounded profile")
				}
				queryURI = m.URI
				if _, err = r.References(ctx, m.URI, symbols[0].SelectionRange.Start); err != nil {
					return err
				}
			}
		}
		return nil
	})
	complete := discovery.Complete(ctx)
	if e = errors.Join(e, complete); e != nil {
		return e
	}
	methods := discovery.OwnedMethods()
	index := -1
	for i := 0; i < methods.GroupingQueryCount(); i++ {
		q, ok := methods.GroupingQuery(i)
		if ok && q.Method == "textDocument/references" && q.URI == queryURI {
			if index != -1 {
				return errors.New("ambiguous original query")
			}
			index = i
		}
	}
	if index < 0 {
		return errors.New("original reference query unavailable")
	}
	st, e := s.JobStatus(ctx, run)
	if e != nil {
		return e
	}
	config, e := censusInventorySelectedPolicy(run, batch.DenominatorDigest)
	if e != nil {
		return e
	}
	_, e = s.ContinueSelectedAdmissionV1(ctx, run, st.Head, discovery, index, config)
	return e
}
func censusInventorySelectedPolicy(run, denominator string) (is.PrivateSelectedConfigurationV2, error) {
	d := cat.NativeDigestV3([]byte("ordinary-census-original-R-policy.v1; declarations not execution authentication"))
	input := cc.ContractInput{ContinuationID: d, ProfileID: d, WorkerPinID: d, ProgramCSeed: 9, CaptureLimits: v5sourcesnapshotv3.Limits{MaxArtifactBytes: 8 << 20, MaxParentBytes: 8 << 20, MaxReceipts: 100, MaxSourceBytes: 1 << 20, MaxTotalSourceBytes: 8 << 20, MaxBindings: 1000, MaxWork: 10000}, PacketSourcePolicy: sourceprojection.Policy{PolicyID: "census-source-v1", BodyRequested: true, MaxBytes: 1 << 20, MaxRanges: 100, MaxObjects: 100, MaxWork: 1000, EnforceLimits: true}, PacketResolveLimits: retainedprojection.ResolveLimits{MaxDistinctObjects: 100, MaxUniqueSourceBytes: 8 << 20, MaxLogicalSelections: 100}, PacketMaxResponseBytes: 1 << 20, DescribeDeadlineMS: 1000, RetryPolicy: cc.RetryPolicy{MaxAttemptsPerRequest: 1}}
	contract, e := cc.NewContinuationContract(input)
	if e != nil {
		return is.PrivateSelectedConfigurationV2{}, e
	}
	return is.PrivateSelectedConfigurationV2{RunID: run, SeedNamespace: "inventory-selected-v1", Lineage: "ordinary-census-owned", Mode: "R", Seed: 7, Attempts: [3]string{cat.NativeDigestV3([]byte(run + "/M")), cat.NativeDigestV3([]byte(run + "/P")), cat.NativeDigestV3([]byte(run + "/S"))}, Contract: contract, ContractInput: input, SourceLimits: tp.PrivateSourceLimits{MaxDocumentBytes: 1 << 20, MaxTotalBytes: 8 << 20, MaxObjects: 1000, MaxWork: 10000}, ExpectedSourceAuthorization: denominator}, nil
}

// bindFolderProvider passes the start's frozen route to the indexed owner. It
// never reselects a profile from the workspace or launches for unbound members.
func bindFolderProvider(base censusInventoryConstruction, route *ai.OrdinaryProviderRoute, selection *scopejob.SelectionPolicy) censusInventoryConstruction {
	return func(b ai.InventoryNativeBatchV1, deadline time.Time, preparation *managedprocess.OrdinaryLinuxPreparationV1) (sessionruntime.PrivateDiscoveryConstruction, error) {
		if selection == nil || !b.FirstFolder || len(b.Members) == 0 || b.Provider != nil || route == nil || !route.IsolatedEnvironment {
			return sessionruntime.PrivateDiscoveryConstruction{}, ai.ErrDurableInventory
		}
		for _, m := range b.Members {
			resolved, err := selection.Resolve(m.Path)
			if err != nil || resolved != m.LanguageID || (resolved != "" && !slices.Contains(selection.LanguageIDs, resolved)) {
				return sessionruntime.PrivateDiscoveryConstruction{}, ai.ErrDurableInventory
			}
		}
		b.Provider = route
		b.FolderProviderLanguage = selection.DefaultLanguage
		return base(b, deadline, preparation)
	}
}

func censusProductionInventoryConstruction(batch ai.InventoryNativeBatchV1, deadline time.Time, preparation *managedprocess.OrdinaryLinuxPreparationV1) (sessionruntime.PrivateDiscoveryConstruction, error) {
	var profile resolvedProfile
	var snapshot []string
	var e error
	name, language := "gopls", "go" // configs predating frozen routes
	if r := batch.Provider; r != nil {
		// Old explicit routes were built from merged declarations. They carry
		// no trusted-source evidence; do not replay them as repaired routes.
		if !r.IsolatedEnvironment || runtime.GOOS != "darwin" || !filepath.IsAbs(r.Executable) || r.Name == "" || len(batch.Members) == 0 || (!batch.FirstFolder && len(batch.Members) != 1) {
			return sessionruntime.PrivateDiscoveryConstruction{}, ai.ErrDurableInventory
		}
		decl := serverProfile{Command: &r.Executable, Args: &r.Args, Environment: &r.Environment}
		if !ordinaryProfileShapeV1(decl) {
			return sessionruntime.PrivateDiscoveryConstruction{}, ordinaryProfileErrorV1()
		}
		name, language = r.Name, batch.Members[0].LanguageID
		if batch.FirstFolder {
			language = batch.FolderProviderLanguage
		}
		if language == "" {
			return sessionruntime.PrivateDiscoveryConstruction{}, ai.ErrDurableInventory
		}
		profile = resolvedProfile{Command: r.Executable, Args: r.Args}
	} else if preparation != nil {
		profile, snapshot, e = loadOrdinaryProfileV1(batch.Workspace, preparation, os.Environ)
	} else if runtime.GOOS == "linux" {
		return sessionruntime.PrivateDiscoveryConstruction{}, ai.ErrDurableInventory
	} else {
		return sessionruntime.PrivateDiscoveryConstruction{}, errCensusProviderRequired
	}
	if e != nil {
		return sessionruntime.PrivateDiscoveryConstruction{}, e
	}
	command := profile.Command
	if command == "" {
		return sessionruntime.PrivateDiscoveryConstruction{}, errCensusProviderRequired
	}
	if preparation != nil {
		command, e = ordinaryLookPathV1(command, snapshot)
	} else {
		command, e = exec.LookPath(command)
	}
	if e != nil {
		return sessionruntime.PrivateDiscoveryConstruction{}, e
	}
	command, e = filepath.Abs(command)
	if e != nil {
		return sessionruntime.PrivateDiscoveryConstruction{}, e
	}
	if preparation != nil && len(command) > 4096 {
		return sessionruntime.PrivateDiscoveryConstruction{}, ordinaryProfileErrorV1()
	}
	selected, e := runtimeprofile.Validate(runtimeprofile.Selector{TrustDomain: "public-acquisition", Workspace: batch.Workspace, Profile: name, EnvironmentReference: "cli"})
	if e != nil {
		return sessionruntime.PrivateDiscoveryConstruction{}, e
	}
	var directions sessionruntime.PrivateCallDirections
	if batch.Retained || batch.FirstFolder {
		directions = sessionruntime.PrivateCallsIncoming | sessionruntime.PrivateCallsOutgoing
	}
	// Only the historical, unconfigured Darwin Go route inherits the caller.
	env := []string{"PATH=/usr/bin:/bin"}
	starter := productionCensusRunnerDependencies().newStarter
	if runtime.GOOS == "linux" {
		starter = censusOrdinaryLinuxStarterV1
	} else {
		env, e = configuredCensusEnvironment(batch, env)
		if e != nil {
			return sessionruntime.PrivateDiscoveryConstruction{}, e
		}
	}
	return sessionruntime.PrivateDiscoveryConstruction{CaptureOwnedMethods: true, CaptureCallDirections: directions, Members: batch.Members, Limits: is.NewInventoryNativeProfileV1().Limits, Deadline: deadline, Start: sessionruntime.StartRequest{Profile: runtimeprofile.Resolve(selected), LanguageID: language, Process: managedprocess.Spec{Path: command, Args: profile.Args, Dir: batch.Workspace, Env: env}, Deadline: deadline}, NewStarter: starter}, nil
}
