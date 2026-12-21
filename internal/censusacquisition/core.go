// Package censusacquisition coordinates a private, unpublished census acquisition.
// It owns no session lifecycle, filesystem traversal, public operation, or production publication.
package censusacquisition

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/url"
	"path"
	"path/filepath"
	"runtime"
	"strings"

	"lsp-trace/internal/acquisition"
	"lsp-trace/internal/acquisitionmanifest"
	"lsp-trace/internal/captureset"
	"lsp-trace/internal/census"
	"lsp-trace/internal/censusenumerationprojection"
	"lsp-trace/internal/discoveryfailure"
	"lsp-trace/internal/graphprovenance"
	"lsp-trace/internal/lsp"
	"lsp-trace/internal/seedformat"
)

var ErrDiscoveryIncomplete = errors.New("discovery accounting incomplete")

type DiscoveryDimension string

type DiscoveryObservation struct {
	Dimension DiscoveryDimension
	Known     bool
	Observed  *uint64
	Limit     *uint64
	Omitted   *uint64
}

const (
	DiscoveryNodeCeiling           DiscoveryDimension = "NODE_CEILING"
	DiscoveryDepthBoundary         DiscoveryDimension = "DEPTH_BOUNDARY"
	DiscoveryTargetSourceOmissions DiscoveryDimension = "TARGET_SOURCE_OMISSIONS"
	DiscoveryProviderCompleteness  DiscoveryDimension = "PROVIDER_COMPLETENESS"
	DiscoveryTimeoutRequestBudget  DiscoveryDimension = "TIMEOUT_REQUEST_BUDGET"
	DiscoveryMessageByteBudget     DiscoveryDimension = "MESSAGE_BYTE_BUDGET"
)

type DiscoveryIncompleteError struct{ Observations []DiscoveryObservation }

func (e *DiscoveryIncompleteError) Error() string { return ErrDiscoveryIncomplete.Error() }
func (e *DiscoveryIncompleteError) Unwrap() error { return ErrDiscoveryIncomplete }

const (
	CensusPolicy          = "closed-file-document-symbol-preparation-v1"
	DuplicatePolicy       = "reject-canonical-seed-v2-identity-and-census-ordinal-v1"
	IDDomain              = "lsp-trace:census-acquisition:v1"
	maxCensusBatchTargets = 63
)

type SessionIdentity struct {
	SessionID  string
	Generation uint64
}

func (s SessionIdentity) Validate() error {
	if strings.TrimSpace(s.SessionID) == "" || s.Generation == 0 {
		return errors.New("initialized session identity required")
	}
	return nil
}

type Filters struct{ Includes, Excludes []string }

func (f Filters) Select(path string, match func(string, string) bool) bool {
	for _, p := range f.Excludes {
		if match(p, path) {
			return false
		}
	}
	if len(f.Includes) == 0 {
		return true
	}
	for _, p := range f.Includes {
		if match(p, path) {
			return true
		}
	}
	return false
}

type PreparedTarget struct {
	CensusOrdinal   int
	CanonicalSeedV2 []byte
	URI             string
	LanguageID      string
	SelectionRange  lsp.Range
	Name            string
	Kind            int
	Range           lsp.Range
	SymbolIdentity  string
}

func (t PreparedTarget) Position() lsp.Position { return t.SelectionRange.Start }

type EnumerationSymbol struct {
	// Candidate-first discovery only. Outcome describes adapter invocation, not wire dispatch.
	// Ordinal joins the run-local ledger and (only when established) PreparedTarget.CensusOrdinal.
	PrepareOutcome, PrepareReason    string
	DeclarationRange, SelectionRange lsp.Range
	Ordinal, FileOrdinal             int
	SelectionStart                   lsp.Position
	Kind                             int
	Name                             string
	Disposition                      census.SymbolDisposition
}

type ProviderFailure struct {
	Stage         string
	Code          string
	FileOrdinal   *int
	SymbolOrdinal *int
	// PrepareCause is diagnostic-only. Unknown is omitted so old receipt bytes
	// and identities are unchanged; known causes naturally affect new hashes.
	PrepareCause       discoveryfailure.Cause              `json:"PrepareCause,omitempty"`
	ServerCodeCategory discoveryfailure.ServerCodeCategory `json:"ServerCodeCategory,omitempty"`
}

// Validate constrains diagnostic metadata only; it grants no authority.
func (f ProviderFailure) Validate() error {
	if !f.PrepareCause.Valid() || !f.ServerCodeCategory.Valid() ||
		f.PrepareCause != discoveryfailure.Unknown && (f.Stage != "PREPARE_CALL_HIERARCHY" || f.Code != "REQUEST_FAILED" && f.Code != "CANCELED") ||
		f.ServerCodeCategory != discoveryfailure.ServerCodeUnknown && f.PrepareCause != discoveryfailure.RPCServer {
		return errors.New("invalid prepare failure metadata")
	}
	return nil
}

func (f ProviderFailure) MarshalJSON() ([]byte, error) {
	if err := f.Validate(); err != nil {
		return nil, err
	}
	type plain ProviderFailure
	return json.Marshal(plain(f))
}
func (f *ProviderFailure) UnmarshalJSON(raw []byte) error {
	type plain ProviderFailure
	var value plain
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&value); err != nil {
		return errors.New("invalid prepare failure metadata")
	}
	// json.Unmarshal rejects trailing values; call it on the alias as well so
	// direct method use has the same strict single-value boundary.
	if err := json.Unmarshal(raw, &value); err != nil {
		return errors.New("invalid prepare failure metadata")
	}
	next := ProviderFailure(value)
	if err := next.Validate(); err != nil {
		return err
	}
	*f = next
	return nil
}

// IncompleteCause is the normalized, closed reason for one incomplete ledger member.
// Exactly one ordinal is populated and Scope agrees with it.
type LifecycleSubcause string

const (
	LifecycleSubcauseManagerClosed      LifecycleSubcause = "MANAGER_CLOSED"
	LifecycleSubcauseSessionNotReady    LifecycleSubcause = "SESSION_NOT_READY"
	LifecycleSubcauseProtocolOwned      LifecycleSubcause = "PROTOCOL_OWNED"
	LifecycleSubcauseLeaseClosing       LifecycleSubcause = "LEASE_CLOSING"
	LifecycleSubcauseLeaseTokenMismatch LifecycleSubcause = "LEASE_TOKEN_MISMATCH"
	LifecycleSubcauseLanguageIDConflict LifecycleSubcause = "LANGUAGE_ID_CONFLICT"
)

type DocumentSupplyFailure struct {
	Cause             error
	LifecycleSubcause LifecycleSubcause
}

func (e *DocumentSupplyFailure) Error() string { return e.Cause.Error() }
func (e *DocumentSupplyFailure) Unwrap() error { return e.Cause }

// IncompleteCause is internal typed custody; fields are not public JSON.
type IncompleteCause struct {
	Scope             string
	Stage             string
	Code              string
	LifecycleSubcause LifecycleSubcause
	FileOrdinal       *int
	SymbolOrdinal     *int
}

type DiscoveryClosure uint8

const (
	DiscoveryClosureUnknown DiscoveryClosure = iota
	DiscoveryClosureSuccessful
)

type Discovery struct {
	Session                  SessionIdentity
	Workspace                string
	Accounting               census.Accounting
	FileLedger, SymbolLedger captureset.Ledger
	Targets                  []PreparedTarget
	EnumerationSymbols       []EnumerationSymbol
	ProviderFailures         []ProviderFailure
	IncompleteCauses         []IncompleteCause
	Complete                 bool
	Closure                  DiscoveryClosure
	Observations             []DiscoveryObservation
}
type Discoverer interface {
	Discover(context.Context, SessionIdentity) (Discovery, error)
}
type BatchRequest struct {
	Session                     SessionIdentity
	CensusID, BatchID           string
	Ordinal, DownDepth, UpDepth int
	Targets                     []PreparedTarget
	CanonicalSeedsV2            []byte
}

func (b BatchRequest) AcquisitionManifest(limits acquisitionmanifest.Limits) acquisitionmanifest.Manifest {
	ts := make([]acquisitionmanifest.Target, len(b.Targets))
	for i, t := range b.Targets {
		line, ch := t.Position().Line, t.Position().Character
		down, up := b.DownDepth, b.UpDepth
		id := batchTargetID(i, t)
		ts[i] = acquisitionmanifest.Target{ID: id, Locator: acquisition.Locator{URI: t.URI, Line: &line, Character: &ch, LanguageID: t.LanguageID}, DownDepth: &down, UpDepth: &up}
	}
	requiredTargets := make([]acquisitionmanifest.Target, len(ts)-1)
	copy(requiredTargets, ts[1:])
	return acquisitionmanifest.Manifest{SchemaVersion: acquisitionmanifest.ManifestVersion, CoordinateConvention: "zero-based-session", Root: ts[0], RequiredTargets: requiredTargets, Limits: limits}
}

type AcquiredV5 struct {
	Session SessionIdentity
	Raw     []byte
}
type Acquirer interface {
	AcquireV5(context.Context, BatchRequest) (AcquiredV5, error)
}
type Constituent struct {
	BatchID  string
	Ordinal  int
	Raw      []byte
	Identity captureset.Constituent
}

type Projection struct {
	Session       SessionIdentity
	CensusID      string
	Batches       []BatchRequest
	Constituents  []Constituent
	Manifest      captureset.Manifest
	ManifestBytes []byte
	Workspace     string
}

// PlanningConfig is authority-neutral input fixed before batch identities are
// minted. A nil configuration preserves the legacy depth defaults.
type PlanningConfig struct {
	DownDepth       int
	UpDepth         int
	MaxBatchTargets int
}

type Phase string

const (
	PhaseInput          Phase = "INPUT"
	PhaseDiscovery      Phase = "DISCOVERY"
	PhasePlanning       Phase = "PLANNING"
	PhaseBatchAcquire   Phase = "BATCH_ACQUIRE"
	PhaseBatchAdmission Phase = "BATCH_ADMISSION"
	PhaseManifest       Phase = "MANIFEST"
)

type Core struct {
	Discoverer   Discoverer
	Acquirer     Acquirer
	Planning     *PlanningConfig
	OnErrorPhase func(Phase)
}

type batchAcquisitionFailure struct {
	ordinal int
	err     error
}

func (f *batchAcquisitionFailure) Error() string     { return f.err.Error() }
func (f *batchAcquisitionFailure) Unwrap() error     { return f.err }
func (f *batchAcquisitionFailure) BatchOrdinal() int { return f.ordinal }

func failBatch(ordinal int, err error) error {
	return &batchAcquisitionFailure{ordinal: ordinal + 1, err: err}
}

// Run performs authority-neutral discovery, batch acquisition, and exact
// validation. Its result is data, not a completion or publication capability.
func (c Core) Run(ctx context.Context, s SessionIdentity) (projection Projection, runErr error) {
	phase := PhaseInput
	defer func() {
		if runErr != nil && c.OnErrorPhase != nil {
			c.OnErrorPhase(phase)
		}
	}()
	if err := s.Validate(); err != nil {
		return Projection{}, err
	}
	planning, err := resolvePlanning(c.Planning)
	if err != nil {
		return Projection{}, err
	}
	if c.Discoverer == nil || c.Acquirer == nil {
		return Projection{}, errors.New("discoverer and acquirer required")
	}
	phase = PhaseDiscovery
	d, err := c.Discoverer.Discover(ctx, s)
	if err != nil {
		return Projection{}, fmt.Errorf("discovery: %w", err)
	}
	if d.Session != s {
		return Projection{}, errors.New("session identity drift during discovery")
	}
	if !d.Complete {
		observations := append([]DiscoveryObservation(nil), d.Observations...)
		if len(observations) > 6 {
			observations = observations[:6]
		}
		return Projection{}, &DiscoveryIncompleteError{Observations: observations}
	}
	if err = validateDiscovery(d); err != nil {
		return Projection{}, err
	}
	if err = d.Accounting.Validate(); err != nil {
		return Projection{}, fmt.Errorf("discovery accounting: %w", err)
	}
	targets, prepared, err := canonicalTargets(d)
	if err != nil {
		return Projection{}, err
	}
	phase = PhasePlanning
	plan, err := planTargets(targets, planning.MaxBatchTargets)
	if err != nil {
		return Projection{}, err
	}
	cid := stableID("census", planningIdentity(joinTargetBytes(targets), planning))
	batches := make([]BatchRequest, len(plan.Batches))
	for i, b := range plan.Batches {
		pt := make([]PreparedTarget, len(b.Targets))
		for j, t := range b.Targets {
			pt[j] = cloneTarget(prepared[t.CensusOrdinal])
		}
		seedBytes, err := combineSeedsForPlanning(pt, d.Workspace, planning)
		if err != nil {
			return Projection{}, failBatch(i, fmt.Errorf("batch %d seeds: %w", i, err))
		}
		batchIdentity := []byte(fmt.Sprintf("%s\x00%d\x00%s", cid, i, joinTargetBytes(b.Targets)))
		bid := stableID("batch", planningIdentity(batchIdentity, planning))
		batches[i] = BatchRequest{s, cid, bid, i, planning.DownDepth, planning.UpDepth, pt, seedBytes}
		if err := ValidateBatchSeeds(batches[i], d.Workspace); err != nil {
			return Projection{}, failBatch(i, fmt.Errorf("batch %d planning: %w", i, err))
		}
	}
	cs := make([]Constituent, len(batches))
	meta := make([]captureset.Constituent, len(batches))
	for i := range batches {
		req := batches[i]
		phase = PhaseBatchAcquire
		got, e := c.Acquirer.AcquireV5(ctx, cloneBatchRequest(req))
		if e != nil {
			return Projection{}, failBatch(i, fmt.Errorf("acquire batch %d: %w", i, e))
		}
		phase = PhaseBatchAdmission
		if got.Session != s {
			return Projection{}, failBatch(i, fmt.Errorf("session identity drift during batch %d", i))
		}
		identity, e := admit(got.Raw, req)
		if e != nil {
			return Projection{}, failBatch(i, fmt.Errorf("batch %d V5 admission: %w", i, e))
		}
		meta[i] = identity
		cs[i] = Constituent{req.BatchID, i, append([]byte(nil), got.Raw...), identity}
	}
	phase = PhaseManifest
	manifestBatches := make([]captureset.Batch, len(plan.Batches))
	start := 0
	for i, batch := range plan.Batches {
		manifestBatches[i] = captureset.Batch{Ordinal: i, TargetStart: start, TargetCount: len(batch.Targets), ConstituentIndex: i}
		start += len(batch.Targets)
	}
	m, err := captureset.PrepareWithBatches(targets, meta, manifestBatches, d.FileLedger, d.SymbolLedger, CensusPolicy, DuplicatePolicy)
	if err != nil {
		return Projection{}, fmt.Errorf("manifest preparation: %w", err)
	}
	m, err = captureset.AssociateBatches(m, meta)
	if err != nil {
		return Projection{}, fmt.Errorf("manifest association: %w", err)
	}
	raw, err := captureset.EncodeCanonical(m)
	if err != nil {
		return Projection{}, fmt.Errorf("manifest encoding: %w", err)
	}
	p := Projection{Session: s, CensusID: cid, Batches: batches, Constituents: cs, Manifest: m, ManifestBytes: raw, Workspace: d.Workspace}
	if err = validateProjection(p); err != nil {
		return Projection{}, fmt.Errorf("projection accounting: %w", err)
	}
	return cloneProjection(p), nil
}

// TerminalDiscoveryOutcome derives the closed private terminal class from the
// retained discovery evidence. It does not mint authority or completeness.
func TerminalDiscoveryOutcome(d Discovery) string {
	for _, cause := range d.IncompleteCauses {
		if cause.Code == "LIFECYCLE_CONFLICT" {
			return "REFUSED"
		}
	}
	for _, cause := range d.IncompleteCauses {
		if cause.Code == "SESSION_POISONED" {
			return "FAILED"
		}
	}
	if d.Complete && d.Closure == DiscoveryClosureSuccessful && len(d.Targets) > 0 && len(d.ProviderFailures) == 0 && len(d.IncompleteCauses) == 0 && len(d.Observations) == 0 {
		return "COMPLETE_NONEMPTY"
	}
	if d.Closure == DiscoveryClosureSuccessful && len(d.Targets) == 0 {
		return "SUCCESSFUL_EMPTY"
	}
	if len(d.Targets) > 0 {
		return "PARTIAL"
	}
	return "UNKNOWN"
}

// ValidateTerminalDiscovery applies the package-owned semantic contract used by
// continuation receipts. It validates nested accounting and requires the
// asserted outcome to equal the class derived from that custody.
func ValidateTerminalDiscovery(d Discovery, outcome string) error {
	if err := validateDiscovery(d); err != nil {
		return err
	}
	if err := d.Accounting.Validate(); err != nil {
		return fmt.Errorf("discovery accounting: %w", err)
	}
	if _, _, err := canonicalTargets(d); err != nil {
		return err
	}
	if d.Closure != DiscoveryClosureUnknown && d.Closure != DiscoveryClosureSuccessful {
		return errors.New("invalid discovery closure")
	}
	if d.Complete && len(d.ProviderFailures) > 0 {
		if err := validateCompleteProviderFailures(d); err != nil {
			return err
		}
	}
	if d.Complete && (len(d.Targets) == 0 || len(d.IncompleteCauses) != 0 || len(d.Observations) != 0 || (len(d.ProviderFailures) == 0 && d.Closure != DiscoveryClosureSuccessful)) {
		return errors.New("complete discovery contradiction")
	}
	if d.Closure == DiscoveryClosureSuccessful && (len(d.ProviderFailures) != 0 || len(d.IncompleteCauses) != 0 || len(d.Targets) > 0 && len(d.Observations) != 0) {
		return errors.New("successful discovery closure contradiction")
	}
	derived := TerminalDiscoveryOutcome(d)
	if outcome != derived {
		return fmt.Errorf("discovery terminal outcome mismatch: got %q want %q", outcome, derived)
	}
	return nil
}

func validateCompleteProviderFailures(d Discovery) error {
	expected := make(map[int]string)
	for _, entry := range d.Accounting.Symbols {
		switch entry.Disposition {
		case census.SymbolPrepareMissing:
			expected[entry.Ordinal] = "UNAVAILABLE"
		case census.SymbolPreparationFailed:
			expected[entry.Ordinal] = "REQUEST_FAILED"
		}
	}
	if len(d.ProviderFailures) != len(expected) {
		return errors.New("complete discovery provider failure accounting mismatch")
	}
	seen := make(map[int]struct{}, len(d.ProviderFailures))
	for _, failure := range d.ProviderFailures {
		if failure.Stage != "PREPARE_CALL_HIERARCHY" || failure.SymbolOrdinal == nil || failure.FileOrdinal != nil {
			return errors.New("invalid complete discovery provider failure scope")
		}
		ordinal := *failure.SymbolOrdinal
		code, ok := expected[ordinal]
		if !ok || failure.Code != code {
			return errors.New("complete discovery provider failure disposition mismatch")
		}
		if _, duplicate := seen[ordinal]; duplicate {
			return errors.New("duplicate complete discovery provider failure")
		}
		seen[ordinal] = struct{}{}
	}
	return nil
}

func validateDiscovery(d Discovery) error { return validateDiscoveryKind(d, false) }
func validateDiscoveryKind(d Discovery, unbounded bool) error {
	for _, failure := range d.ProviderFailures {
		if err := failure.Validate(); err != nil {
			return err
		}
	}
	if d.Accounting.FileDenominator < 0 || d.Accounting.SymbolDenominator < 0 || !unbounded && (d.Accounting.FileDenominator > captureset.MaxResources || d.Accounting.SymbolDenominator > censusenumerationprojection.MaxSymbols || len(d.Targets) > captureset.MaxTargets) {
		return errors.New("discovery bounds exceeded")
	}
	if d.FileLedger.Denominator != d.Accounting.FileDenominator || d.SymbolLedger.Denominator != d.Accounting.SymbolDenominator || len(d.FileLedger.Entries) != d.FileLedger.Denominator || len(d.SymbolLedger.Entries) != d.SymbolLedger.Denominator {
		return errors.New("ledger accounting mismatch")
	}
	acc := map[int]census.SymbolDisposition{}
	for _, e := range d.Accounting.Symbols {
		acc[e.Ordinal] = e.Disposition
	}
	led := map[int]string{}
	identities := map[string]struct{}{}
	for _, e := range d.SymbolLedger.Entries {
		if e.Ordinal < 0 || e.Ordinal >= d.SymbolLedger.Denominator {
			return errors.New("symbol ledger ordinal out of bounds")
		}
		if _, exists := led[e.Ordinal]; exists {
			return errors.New("duplicate symbol ledger ordinal")
		}
		if e.Identity == "" || strings.TrimSpace(e.Identity) != e.Identity {
			return errors.New("malformed symbol ledger identity")
		}
		if _, exists := identities[e.Identity]; exists {
			return errors.New("duplicate symbol ledger identity")
		}
		wantDisposition := string(acc[e.Ordinal])
		if acc[e.Ordinal] == census.SymbolSelected {
			wantDisposition = SymbolPrepared
		}
		if e.Disposition != wantDisposition {
			return errors.New("malformed symbol ledger disposition")
		}
		led[e.Ordinal] = e.Disposition
		identities[e.Identity] = struct{}{}
	}
	eligible := 0
	for i := 0; i < d.Accounting.SymbolDenominator; i++ {
		want := acc[i] == census.SymbolSelected
		if want != (led[i] == SymbolPrepared) {
			return errors.New("symbol disposition ledgers disagree")
		}
		if want {
			eligible++
		}
	}
	if eligible != len(d.Targets) {
		return errors.New("selected prepared symbol target mismatch")
	}
	fileIncomplete := map[int]bool{}
	for _, e := range d.Accounting.Files {
		fileIncomplete[e.Ordinal] = e.Disposition == census.FileIncomplete
	}
	symbolIncomplete := map[int]bool{}
	for _, e := range d.Accounting.Symbols {
		symbolIncomplete[e.Ordinal] = e.Disposition == census.SymbolIncomplete
	}
	fileCauses, symbolCauses := map[int]int{}, map[int]int{}
	for _, cause := range d.IncompleteCauses {
		if cause.Scope == "FILE" && cause.FileOrdinal != nil && cause.SymbolOrdinal == nil && *cause.FileOrdinal >= 0 && *cause.FileOrdinal < d.Accounting.FileDenominator && validDiscoveryCause(cause) {
			fileCauses[*cause.FileOrdinal]++
		} else if cause.Scope == "SYMBOL" && cause.SymbolOrdinal != nil && cause.FileOrdinal == nil && *cause.SymbolOrdinal >= 0 && *cause.SymbolOrdinal < d.Accounting.SymbolDenominator && validDiscoveryCause(cause) {
			symbolCauses[*cause.SymbolOrdinal]++
		} else {
			return errors.New("invalid incomplete cause")
		}
	}
	for i := 0; i < d.Accounting.FileDenominator; i++ {
		if fileIncomplete[i] != (fileCauses[i] == 1) {
			return errors.New("file incomplete cause mismatch")
		}
	}
	for i := 0; i < d.Accounting.SymbolDenominator; i++ {
		if symbolIncomplete[i] != (symbolCauses[i] == 1) {
			return errors.New("symbol incomplete cause mismatch")
		}
	}
	return nil
}
func validDiscoveryCause(c IncompleteCause) bool {
	if c.Scope == "FILE" {
		return c.Stage == "DISCOVERY" && (c.Code == "CANCELED" || c.Code == "FILE_LIMIT" || c.Code == "CHILD_INCOMPLETE") || c.Stage == "ENUMERATION" && c.Code == "CANCELED" || c.Stage == "DOCUMENT_SYMBOL_FLATTEN" && (c.Code == "NODE_LIMIT" || c.Code == "DEPTH_LIMIT" || c.Code == "STRING_BYTE_LIMIT") || c.Stage == "DOCUMENT_SUPPLY" && (c.Code == "SESSION_POISONED" || c.Code == "LIFECYCLE_CONFLICT" || c.Code == "SESSION_UNAVAILABLE")
	}
	if c.Scope == "SYMBOL" {
		return c.Stage == "DISCOVERY" && (c.Code == "CANCELED" || c.Code == "SYMBOL_LIMIT" || c.Code == "TARGET_LIMIT" || c.Code == "COORDINATE_OVERFLOW") || c.Stage == "PREPARE_CALL_HIERARCHY" && c.Code == "RESULT_MISMATCH"
	}
	return false
}

func canonicalTargets(d Discovery) ([]captureset.Target, map[int]PreparedTarget, error) {
	return canonicalTargetsKind(d, false)
}
func canonicalTargetsKind(d Discovery, unbounded bool) ([]captureset.Target, map[int]PreparedTarget, error) {
	if !unbounded && len(d.Targets) > captureset.MaxTargets {
		return nil, nil, errors.New("target bound exceeded")
	}
	out := make([]captureset.Target, len(d.Targets))
	by := map[int]PreparedTarget{}
	seedIdentities := make(map[string]struct{}, len(d.Targets))
	seedCoordinates := make(map[string]struct{}, len(d.Targets))
	targetIdentities := make(map[string]struct{}, len(d.Targets))
	accounting := make(map[int]census.SymbolDisposition, len(d.Accounting.Symbols))
	ledger := make(map[int]string, len(d.SymbolLedger.Entries))
	for _, e := range d.Accounting.Symbols {
		accounting[e.Ordinal] = e.Disposition
	}
	for _, e := range d.SymbolLedger.Entries {
		ledger[e.Ordinal] = e.Disposition
	}
	for i, t := range d.Targets {
		if t.CensusOrdinal < 0 || t.CensusOrdinal >= d.Accounting.SymbolDenominator || accounting[t.CensusOrdinal] != census.SymbolSelected || ledger[t.CensusOrdinal] != SymbolPrepared || len(t.CanonicalSeedV2) == 0 || t.URI == "" {
			return nil, nil, fmt.Errorf("ineligible prepared target %d", i)
		}
		if _, ok := by[t.CensusOrdinal]; ok {
			return nil, nil, errors.New("duplicate target ordinal")
		}
		if _, ok := seedIdentities[string(t.CanonicalSeedV2)]; ok {
			return nil, nil, errors.New("duplicate target identity")
		}
		relative, identityErr := canonicalWorkspaceRelativePath(d.Workspace, t.URI)
		expectedIdentity := fmt.Sprintf("%s#%d:%d:%d:%s:%d", relative, t.SelectionRange.Start.Line, t.SelectionRange.Start.Character, t.Kind, t.Name, t.CensusOrdinal)
		if identityErr != nil || t.SymbolIdentity == "" || t.SymbolIdentity != expectedIdentity || t.SymbolIdentity != ledgerIdentity(d.SymbolLedger, t.CensusOrdinal) {
			return nil, nil, errors.New("prepared target identity mismatch")
		}
		if _, ok := targetIdentities[t.SymbolIdentity]; ok {
			return nil, nil, errors.New("duplicate target identity")
		}
		if err := reconcileSeed(t, d.Workspace); err != nil {
			return nil, nil, err
		}
		coordinate := fmt.Sprintf("%s\x00%d\x00%d", t.URI, t.Position().Line, t.Position().Character)
		if _, ok := seedCoordinates[coordinate]; ok {
			return nil, nil, errors.New("duplicate exact seed coordinates")
		}
		seedIdentities[string(t.CanonicalSeedV2)] = struct{}{}
		seedCoordinates[coordinate] = struct{}{}
		targetIdentities[t.SymbolIdentity] = struct{}{}
		by[t.CensusOrdinal] = cloneTarget(t)
		out[i] = captureset.Target{CensusOrdinal: t.CensusOrdinal, CanonicalSeedV2: string(t.CanonicalSeedV2), CanonicalSeedV2SHA256: rawDigest(t.CanonicalSeedV2)}
	}
	out = captureset.OrderTargets(out)
	return out, by, nil
}
func ledgerIdentity(ledger captureset.Ledger, ordinal int) string {
	for _, entry := range ledger.Entries {
		if entry.Ordinal == ordinal {
			return entry.Identity
		}
	}
	return ""
}

func reconcileSeed(t PreparedTarget, workspace string) error {
	if t.Position().Line == math.MaxUint32 || t.Position().Character == math.MaxUint32 {
		return errors.New("canonical seed coordinate overflow")
	}
	f, err := seedformat.Decode(t.CanonicalSeedV2, workspace)
	if err != nil || len(f.Seeds) != 1 || f.Seeds[0].Type != seedformat.PositionType || f.Seeds[0].Position == nil {
		return errors.New("invalid canonical seed bytes")
	}
	canonical, err := seedformat.EncodeCanonical(f, workspace)
	if err != nil || !bytes.Equal(canonical, t.CanonicalSeedV2) {
		return errors.New("noncanonical seed bytes")
	}
	seed := f.Seeds[0].Position
	relative, pathErr := canonicalWorkspaceRelativePath(workspace, t.URI)
	if pathErr != nil || !platformPathEqual(runtime.GOOS, relative, seed.Path) || seed.Line != uint64(t.Position().Line)+1 || seed.Column != uint64(t.Position().Character)+1 || seed.Label != fmt.Sprintf("census-%06d", t.CensusOrdinal) {
		return errors.New("canonical seed target reconciliation mismatch")
	}
	return nil
}

func canonicalWorkspaceRelativePath(workspace, rawURI string) (string, error) {
	if workspace == "" || !filepath.IsAbs(workspace) || filepath.Clean(workspace) != workspace {
		return "", errors.New("canonical absolute workspace required")
	}
	u, err := url.Parse(rawURI)
	if err != nil || u.Scheme != "file" || u.Opaque != "" || u.User != nil || u.Host != "" || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		return "", errors.New("strict local file URI required")
	}
	canonicalURI := (&url.URL{Scheme: "file", Path: u.Path}).String()
	if rawURI != canonicalURI {
		return "", errors.New("noncanonical file URI")
	}
	targetPath := filepath.FromSlash(u.Path)
	if runtime.GOOS == "windows" && len(targetPath) >= 3 && targetPath[0] == filepath.Separator && targetPath[2] == ':' {
		targetPath = targetPath[1:]
	}
	if !filepath.IsAbs(targetPath) || filepath.Clean(targetPath) != targetPath {
		return "", errors.New("canonical absolute target required")
	}
	relative, err := filepath.Rel(workspace, targetPath)
	if err != nil || filepath.IsAbs(relative) || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
		return "", errors.New("target outside workspace")
	}
	relative = filepath.ToSlash(relative)
	if relative == "." || relative == "" || path.IsAbs(relative) || path.Clean(relative) != relative || relative == ".." || strings.HasPrefix(relative, "../") {
		return "", errors.New("noncanonical workspace-relative target")
	}
	return relative, nil
}

func platformPathEqual(goos, a, b string) bool {
	if goos == "windows" {
		a = strings.ReplaceAll(a, `\`, "/")
		b = strings.ReplaceAll(b, `\`, "/")
		return strings.EqualFold(a, b)
	}
	return a == b
}
func batchTargetID(index int, target PreparedTarget) string {
	if index == 0 {
		return "root"
	}
	return fmt.Sprintf("target-%06d", target.CensusOrdinal)
}
func combineSeeds(ts []PreparedTarget, workspace string) ([]byte, error) {
	return combineSeedsFile(ts, workspace, seedformat.Defaults{}, false)
}
func combineSeedsForPlanning(ts []PreparedTarget, workspace string, planning PlanningConfig) ([]byte, error) {
	down, up := planning.DownDepth, planning.UpDepth
	return combineSeedsFile(ts, workspace, seedformat.Defaults{DownDepth: &down, UpDepth: &up}, true)
}
func combineSeedsFile(ts []PreparedTarget, workspace string, defaults seedformat.Defaults, bindBatchLabels bool) ([]byte, error) {
	all := make([]seedformat.Seed, 0, len(ts))
	for i, t := range ts {
		f, err := seedformat.Decode(t.CanonicalSeedV2, workspace)
		if err != nil || len(f.Seeds) != 1 {
			return nil, errors.New("one canonical seed required per target")
		}
		canonical, err := seedformat.EncodeCanonical(f, workspace)
		if err != nil || !bytes.Equal(canonical, t.CanonicalSeedV2) {
			return nil, errors.New("canonical target seed required")
		}
		seed := f.Seeds[0]
		if bindBatchLabels {
			label := batchTargetID(i, t)
			switch seed.Type {
			case seedformat.PositionType:
				seed.Position.Label = label
			case seedformat.SymbolType:
				seed.Symbol.Label = label
			default:
				return nil, errors.New("census target seed type must be position or symbol")
			}
		}
		all = append(all, seed)
	}
	return seedformat.EncodeCanonical(seedformat.File{SchemaVersion: seedformat.Version, CoordinateConvention: seedformat.CoordinateConvention, Defaults: defaults, Seeds: all}, workspace)
}
func admit(raw []byte, b BatchRequest) (captureset.Constituent, error) {
	if len(raw) == 0 {
		return captureset.Constituent{}, errors.New("empty V5 bytes")
	}
	if v, err := graphprovenance.ValidateFor(raw, graphprovenance.Family, "v5"); err != nil || v != graphprovenance.VersionV5 {
		return captureset.Constituent{}, errors.New("invalid V5 exact bytes")
	}
	var e graphprovenance.EvidenceV5
	if err := json.Unmarshal(raw, &e); err != nil || e.SessionID != b.Session.SessionID || e.Generation != b.Session.Generation || e.SeedSpec == nil || !bytes.Equal(e.SeedSpec.Bytes, b.CanonicalSeedsV2) || e.SeedSpec.SHA256 != rawDigest(b.CanonicalSeedsV2) {
		return captureset.Constituent{}, errors.New("V5 request identity mismatch")
	}
	sum := sha256.Sum256(raw)
	h := hex.EncodeToString(sum[:])
	return captureset.Constituent{ImmutableSelector: captureset.ConstituentSelectorPrefix + h, SchemaID: captureset.NativeV5SchemaID, SHA256: "sha256:" + h, ByteLength: len(raw), NativeV5Identity: graphprovenance.VersionV5 + "/sha256/" + h}, nil
}
func validateProjection(p Projection) error {
	if err := p.Session.Validate(); err != nil {
		return err
	}
	if len(p.Batches) == 0 {
		return errors.New("planned batches required")
	}
	planning, err := resolvePlanning(&PlanningConfig{DownDepth: p.Batches[0].DownDepth, UpDepth: p.Batches[0].UpDepth, MaxBatchTargets: len(p.Batches[0].Targets)})
	if err != nil {
		return err
	}
	var mts []captureset.Target
	for _, b := range p.Batches {
		for _, t := range b.Targets {
			mts = append(mts, captureset.Target{CensusOrdinal: t.CensusOrdinal, CanonicalSeedV2: string(t.CanonicalSeedV2), CanonicalSeedV2SHA256: rawDigest(t.CanonicalSeedV2)})
		}
	}
	mts = captureset.OrderTargets(mts)
	if p.CensusID != stableID("census", planningIdentity(joinTargetBytes(mts), planning)) {
		return errors.New("census ID mutation")
	}
	planned, err := planTargets(mts, planning.MaxBatchTargets)
	if err != nil {
		return err
	}
	plans := planned.Batches
	if len(plans) != len(p.Batches) || len(p.Batches) != len(p.Constituents) {
		return errors.New("batch cardinality mutation")
	}
	for i, x := range plans {
		b := p.Batches[i]
		if b.Ordinal != i || b.Session != p.Session || b.CensusID != p.CensusID || b.DownDepth != planning.DownDepth || b.UpDepth != planning.UpDepth || len(b.Targets) != len(x.Targets) {
			return errors.New("batch assignment mutation")
		}
		batchIdentity := []byte(fmt.Sprintf("%s\x00%d\x00%s", p.CensusID, i, joinTargetBytes(x.Targets)))
		wantID := stableID("batch", planningIdentity(batchIdentity, planning))
		seeds, _ := combineSeedsForPlanning(b.Targets, p.Workspace, planning)
		if b.BatchID != wantID || !bytes.Equal(b.CanonicalSeedsV2, seeds) {
			return errors.New("batch identity or seeds mutation")
		}
		c := p.Constituents[i]
		id, err := admit(c.Raw, b)
		if err != nil || c.Ordinal != i || c.BatchID != b.BatchID || c.Identity != id {
			return errors.New("constituent association mutation")
		}
		mi := p.Manifest.Batches[i].ConstituentIndex
		if mi < 0 || mi >= len(p.Manifest.Constituents) || p.Manifest.Constituents[mi] != id {
			return errors.New("manifest batch association mutation")
		}
	}
	meta := make([]captureset.Constituent, len(p.Constituents))
	for i := range p.Constituents {
		meta[i] = p.Constituents[i].Identity
	}
	manifestBatches := make([]captureset.Batch, len(plans))
	start := 0
	for i, batch := range plans {
		manifestBatches[i] = captureset.Batch{Ordinal: i, TargetStart: start, TargetCount: len(batch.Targets), ConstituentIndex: i}
		start += len(batch.Targets)
	}
	m, err := captureset.PrepareWithBatches(mts, meta, manifestBatches, p.Manifest.FileLedger, p.Manifest.SymbolLedger, CensusPolicy, DuplicatePolicy)
	if err == nil {
		m, err = captureset.AssociateBatches(m, meta)
	}
	if err != nil || !reflectManifest(m, p.Manifest) {
		return errors.New("manifest mutation")
	}
	raw, err := captureset.EncodeCanonical(m)
	if err != nil || !bytes.Equal(raw, p.ManifestBytes) {
		return errors.New("manifest bytes mutation")
	}
	return nil
}
func reflectManifest(a, b captureset.Manifest) bool {
	x, _ := json.Marshal(a)
	y, _ := json.Marshal(b)
	return bytes.Equal(x, y)
}
func cloneTarget(t PreparedTarget) PreparedTarget {
	t.CanonicalSeedV2 = cloneSlice(t.CanonicalSeedV2)
	return t
}
func cloneBatchRequest(b BatchRequest) BatchRequest {
	b.Targets = append([]PreparedTarget(nil), b.Targets...)
	for i := range b.Targets {
		b.Targets[i] = cloneTarget(b.Targets[i])
	}
	b.CanonicalSeedsV2 = append([]byte(nil), b.CanonicalSeedsV2...)
	return b
}

// CloneProjection validates and returns a deep copy with no mutable aliases.
func CloneProjection(p Projection) (Projection, error) {
	if err := validateProjection(p); err != nil {
		return Projection{}, err
	}
	return cloneProjection(p), nil
}

func cloneProjection(p Projection) Projection {
	q := p
	q.ManifestBytes = append([]byte(nil), p.ManifestBytes...)
	q.Batches = append([]BatchRequest(nil), p.Batches...)
	for i := range q.Batches {
		q.Batches[i].Targets = append([]PreparedTarget(nil), p.Batches[i].Targets...)
		for j := range q.Batches[i].Targets {
			q.Batches[i].Targets[j] = cloneTarget(q.Batches[i].Targets[j])
		}
		q.Batches[i].CanonicalSeedsV2 = append([]byte(nil), p.Batches[i].CanonicalSeedsV2...)
	}
	q.Constituents = append([]Constituent(nil), p.Constituents...)
	for i := range q.Constituents {
		q.Constituents[i].Raw = append([]byte(nil), p.Constituents[i].Raw...)
	}
	raw, _ := json.Marshal(p.Manifest)
	_ = json.Unmarshal(raw, &q.Manifest)
	return q
}
func resolvePlanning(config *PlanningConfig) (PlanningConfig, error) {
	if config == nil {
		return PlanningConfig{DownDepth: census.DefaultDownDepth, UpDepth: census.DefaultUpDepth, MaxBatchTargets: maxCensusBatchTargets}, nil
	}
	planning := *config
	if planning.MaxBatchTargets == 0 {
		planning.MaxBatchTargets = maxCensusBatchTargets
	}
	if planning.DownDepth < 0 || planning.DownDepth > 64 || planning.UpDepth < 0 || planning.UpDepth > 64 || planning.MaxBatchTargets < 1 || planning.MaxBatchTargets > maxCensusBatchTargets {
		return PlanningConfig{}, errors.New("planning bounds invalid")
	}
	return planning, nil
}

func planTargets(targets []captureset.Target, max int) (census.BatchPlan, error) {
	if err := captureset.ValidatePlanningTargets(targets); err != nil {
		return census.BatchPlan{}, err
	}
	ordered := captureset.OrderTargets(targets)
	plan := census.BatchPlan{}
	for start, ordinal := 0, 0; start < len(ordered); ordinal++ {
		end := start + max
		if end > len(ordered) {
			end = len(ordered)
		}
		plan.Batches = append(plan.Batches, census.Batch{Ordinal: ordinal, Targets: append([]captureset.Target(nil), ordered[start:end]...)})
		start = end
	}
	return plan, nil
}

func planningIdentity(base []byte, planning PlanningConfig) []byte {
	out := append([]byte(nil), base...)
	if planning.DownDepth == census.DefaultDownDepth && planning.UpDepth == census.DefaultUpDepth {
		return out
	}
	return append(out, []byte(fmt.Sprintf("\x00depths:%d:%d", planning.DownDepth, planning.UpDepth))...)
}

func joinTargetBytes(ts []captureset.Target) []byte {
	var b bytes.Buffer
	for _, t := range ts {
		fmt.Fprintf(&b, "%d:%s\x00", t.CensusOrdinal, t.CanonicalSeedV2)
	}
	return b.Bytes()
}
func stableID(k string, b []byte) string {
	h := sha256.New()
	h.Write([]byte(IDDomain))
	h.Write([]byte{0})
	h.Write([]byte(k))
	h.Write([]byte{0})
	h.Write(b)
	return k + ":" + hex.EncodeToString(h.Sum(nil))
}
func rawDigest(b []byte) string { s := sha256.Sum256(b); return "sha256:" + hex.EncodeToString(s[:]) }
