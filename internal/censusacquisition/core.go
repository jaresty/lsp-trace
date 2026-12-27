package censusacquisition

import (
	bytes "bytes"
	sha256 "crypto/sha256"
	hex "encoding/hex"
	json "encoding/json"
	errors "errors"
	fmt "fmt"
	captureset "lsp-trace/internal/captureset"
	census "lsp-trace/internal/census"
	censusenumerationprojection "lsp-trace/internal/censusenumerationprojection"
	discoveryfailure "lsp-trace/internal/discoveryfailure"
	fileuri "lsp-trace/internal/fileuri"
	lsp "lsp-trace/internal/lsp"
	seedformat "lsp-trace/internal/seedformat"
	math "math"
	strings "strings"
)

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
	f, err := seedformat.DecodeRetained(t.CanonicalSeedV2, workspace)
	if err != nil || len(f.Seeds) != 1 || f.Seeds[0].Type != seedformat.PositionType || f.Seeds[0].Position == nil {
		return errors.New("invalid canonical seed bytes")
	}
	canonical, err := seedformat.EncodeCanonicalRetained(f, workspace)
	if err != nil || !bytes.Equal(canonical, t.CanonicalSeedV2) {
		return errors.New("noncanonical seed bytes")
	}
	seed := f.Seeds[0].Position
	relative, pathErr := canonicalWorkspaceRelativePath(workspace, t.URI)
	if pathErr != nil || relative != seed.Path || seed.Line != uint64(t.Position().Line)+1 || seed.Column != uint64(t.Position().Character)+1 || seed.Label != fmt.Sprintf("census-%06d", t.CensusOrdinal) {
		return errors.New("canonical seed target reconciliation mismatch")
	}
	return nil
}

// This is retained identity computation, not host filesystem admission.
func canonicalWorkspaceRelativePath(workspace, rawURI string) (string, error) {
	return fileuri.RetainedRelative(workspace, rawURI)
}

func cloneTarget(t PreparedTarget) PreparedTarget {
	t.CanonicalSeedV2 = cloneSlice(t.CanonicalSeedV2)
	return t
}

func rawDigest(b []byte) string { s := sha256.Sum256(b); return "sha256:" + hex.EncodeToString(s[:]) }
