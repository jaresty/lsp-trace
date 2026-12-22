package censusacquisition

import (
	"bytes"
	"errors"
	"fmt"
	"strings"

	"lsp-trace/internal/captureset"
	"lsp-trace/internal/census"
	"lsp-trace/internal/lsp"
)

// PlanDiscovery plans the public mixed path without acquiring evidence. Unlike
// the private V5 planner it has no aggregate target/resource ceiling. The
// existing per-carrier window remains: larger discoveries are partitioned.
func (c WorkspaceCore) PlanDiscovery(s SessionIdentity, d Discovery) ([]BatchRequest, error) {
	batches, _, err := planWorkspace(s, d, c.Planning)
	return batches, err
}

func planWorkspace(s SessionIdentity, d Discovery, config *PlanningConfig) ([]BatchRequest, []captureset.TargetV2, error) {
	if err := s.Validate(); err != nil {
		return nil, nil, err
	}
	if d.Session != s {
		return nil, nil, errors.New("workspace discovery session drift")
	}
	if !d.Complete {
		return nil, nil, &DiscoveryIncompleteError{Observations: cloneDiscovery(d).Observations}
	}
	planning, err := resolvePlanning(config)
	if err != nil {
		return nil, nil, err
	}
	if err := validateWorkspaceDiscovery(d); err != nil {
		return nil, nil, err
	}
	targets, prepared, err := workspaceTargets(d)
	if err != nil {
		return nil, nil, err
	}
	basic := make([]captureset.Target, len(targets))
	for i := range targets {
		basic[i] = targets[i].Target
	}
	cid := stableID("workspace-census", planningIdentity(joinTargetBytes(basic), planning))
	var batches []BatchRequest
	for start := 0; start < len(targets); {
		end := start + min(planning.MaxBatchTargets, len(targets)-start)
		ordinal := len(batches)
		pt := make([]PreparedTarget, end-start)
		for i, t := range targets[start:end] {
			pt[i] = cloneTarget(prepared[t.CensusOrdinal])
		}
		seeds, err := captureset.CanonicalBatchSeedsV2Retained(targets[start:end], d.Workspace, planning.DownDepth, planning.UpDepth)
		if err != nil {
			return nil, nil, failBatch(ordinal, err)
		}
		// Reconcile, never overwrite a caller's mismatching seed or locator.
		combined, err := combineSeedsForPlanning(pt, d.Workspace, planning)
		if err != nil || !bytes.Equal(combined, seeds) {
			return nil, nil, errors.New("workspace canonical batch seed mismatch")
		}
		identity := []byte(fmt.Sprintf("%s\x00%d\x00%s", cid, ordinal, joinTargetBytes(basic[start:end])))
		b := BatchRequest{Session: s, CensusID: cid, BatchID: stableID("workspace-batch", planningIdentity(identity, planning)), Ordinal: ordinal, DownDepth: planning.DownDepth, UpDepth: planning.UpDepth, Targets: pt, CanonicalSeedsV2: seeds}
		if err := validateBatchSeedsRetained(b, d.Workspace); err != nil {
			return nil, nil, failBatch(ordinal, err)
		}
		batches = append(batches, b)
		start = end
	}
	return batches, targets, nil
}

// Closed accounting and disposition checks are deliberately public-only: do not
// weaken the historical private validator to remove its persisted policy caps.
func validateWorkspaceDiscovery(d Discovery) error {
	if err := d.Accounting.Validate(); err != nil {
		return err
	}
	if d.FileLedger.Denominator != d.Accounting.FileDenominator || len(d.FileLedger.Entries) != d.FileLedger.Denominator || d.SymbolLedger.Denominator != d.Accounting.SymbolDenominator || len(d.SymbolLedger.Entries) != d.SymbolLedger.Denominator {
		return errors.New("workspace ledger accounting mismatch")
	}
	files := make(map[int]census.FileDisposition, len(d.Accounting.Files))
	symbols := make(map[int]census.SymbolDisposition, len(d.Accounting.Symbols))
	for _, e := range d.Accounting.Files {
		files[e.Ordinal] = e.Disposition
	}
	for _, e := range d.Accounting.Symbols {
		symbols[e.Ordinal] = e.Disposition
	}
	for _, ledger := range []captureset.Ledger{d.FileLedger, d.SymbolLedger} {
		seen := map[string]bool{}
		for i, e := range ledger.Entries {
			if e.Ordinal != i || strings.TrimSpace(e.Identity) == "" || e.Identity != strings.TrimSpace(e.Identity) || seen[e.Identity] {
				return errors.New("workspace ledger order/identity mismatch")
			}
			seen[e.Identity] = true
		}
	}
	for _, e := range d.FileLedger.Entries {
		want := string(files[e.Ordinal])
		if files[e.Ordinal] == census.FileSelected {
			want = FileProcessed
		}
		if e.Disposition != want {
			return errors.New("workspace file disposition mismatch")
		}
	}
	selected := 0
	for _, e := range d.SymbolLedger.Entries {
		want := string(symbols[e.Ordinal])
		if symbols[e.Ordinal] == census.SymbolSelected {
			want = SymbolPrepared
			selected++
		}
		if e.Disposition != want {
			return errors.New("workspace symbol disposition mismatch")
		}
	}
	if selected != len(d.Targets) || selected == 0 {
		return errors.New("workspace prepared target accounting mismatch")
	}
	for _, failure := range d.ProviderFailures {
		if err := failure.Validate(); err != nil {
			return err
		}
	}
	if len(d.ProviderFailures) > 0 {
		if err := validateCompleteProviderFailures(d); err != nil {
			return err
		}
	}
	if len(d.IncompleteCauses) != 0 || len(d.Observations) != 0 {
		return errors.New("workspace complete discovery contradiction")
	}
	for _, disposition := range files {
		if disposition == census.FileIncomplete {
			return errors.New("workspace incomplete file")
		}
	}
	for _, disposition := range symbols {
		if disposition == census.SymbolIncomplete {
			return errors.New("workspace incomplete symbol")
		}
	}
	if d.Closure != DiscoveryClosureUnknown && d.Closure != DiscoveryClosureSuccessful {
		return errors.New("workspace invalid discovery closure")
	}
	if d.Closure == DiscoveryClosureSuccessful && len(d.ProviderFailures) > 0 {
		return errors.New("workspace successful closure contradiction")
	}
	return nil
}

func workspaceTargets(d Discovery) ([]captureset.TargetV2, map[int]PreparedTarget, error) {
	fileByPath := make(map[string]int, len(d.FileLedger.Entries))
	for _, e := range d.FileLedger.Entries {
		fileByPath[e.Identity] = e.Ordinal
	}
	// Enumeration is optional for older Discoverers. When supplied it is exact,
	// closed provenance, not a hint whose conflicting file ordinal can be ignored.
	rows := make(map[int]EnumerationSymbol, len(d.EnumerationSymbols))
	if len(d.EnumerationSymbols) != 0 {
		if len(d.EnumerationSymbols) != d.SymbolLedger.Denominator {
			return nil, nil, errors.New("workspace enumeration cardinality mismatch")
		}
		for _, e := range d.EnumerationSymbols {
			if e.Ordinal < 0 || e.Ordinal >= d.SymbolLedger.Denominator || e.FileOrdinal < 0 || e.FileOrdinal >= d.FileLedger.Denominator {
				return nil, nil, errors.New("workspace enumeration ordinal mismatch")
			}
			if _, ok := rows[e.Ordinal]; ok {
				return nil, nil, errors.New("workspace duplicate enumeration ordinal")
			}
			want := string(e.Disposition)
			if e.Disposition == census.SymbolSelected {
				want = SymbolPrepared
			}
			if want != d.SymbolLedger.Entries[e.Ordinal].Disposition {
				return nil, nil, errors.New("workspace enumeration disposition mismatch")
			}
			rows[e.Ordinal] = e
		}
	}
	by := make(map[int]PreparedTarget, len(d.Targets))
	meta := make(map[int]captureset.TargetV2, len(d.Targets))
	basic := make([]captureset.Target, 0, len(d.Targets))
	seeds, coordinates, identities := map[string]bool{}, map[string]bool{}, map[string]bool{}
	for _, t := range d.Targets {
		if t.CensusOrdinal < 0 || t.CensusOrdinal >= d.SymbolLedger.Denominator {
			return nil, nil, errors.New("workspace target ordinal mismatch")
		}
		ledger := d.SymbolLedger.Entries[t.CensusOrdinal]
		relative, err := canonicalWorkspaceRelativePath(d.Workspace, t.URI)
		if err != nil {
			return nil, nil, err
		}
		file, ok := fileByPath[relative]
		if !ok || d.FileLedger.Entries[file].Disposition != FileProcessed {
			return nil, nil, errors.New("workspace target file ledger mismatch")
		}
		identity := fmt.Sprintf("%s#%d:%d:%d:%s:%d", relative, t.Position().Line, t.Position().Character, t.Kind, t.Name, t.CensusOrdinal)
		coordinate := fmt.Sprintf("%s\x00%d:%d", t.URI, t.Position().Line, t.Position().Character)
		_, duplicate := by[t.CensusOrdinal]
		if duplicate || seeds[string(t.CanonicalSeedV2)] || coordinates[coordinate] || identities[t.SymbolIdentity] || ledger.Disposition != SymbolPrepared || t.SymbolIdentity != identity || t.SymbolIdentity != ledger.Identity {
			return nil, nil, errors.New("workspace target identity/duplicate mismatch")
		}
		if err := reconcileSeed(t, d.Workspace); err != nil {
			return nil, nil, err
		}
		if row, ok := rows[t.CensusOrdinal]; ok {
			rangesPresent := row.PrepareOutcome != "" || row.SelectionRange != (lsp.Range{}) || row.DeclarationRange != (lsp.Range{})
			if row.FileOrdinal != file || row.Name != t.Name || row.Kind != t.Kind || row.SelectionStart != t.Position() || rangesPresent && (row.SelectionRange != t.SelectionRange || row.DeclarationRange != t.Range) {
				return nil, nil, errors.New("workspace target enumeration mismatch")
			}
		}
		seeds[string(t.CanonicalSeedV2)], coordinates[coordinate], identities[t.SymbolIdentity] = true, true, true
		by[t.CensusOrdinal] = cloneTarget(t)
		base := captureset.Target{CensusOrdinal: t.CensusOrdinal, CanonicalSeedV2: string(t.CanonicalSeedV2), CanonicalSeedV2SHA256: rawDigest(t.CanonicalSeedV2)}
		basic = append(basic, base)
		meta[t.CensusOrdinal] = captureset.TargetV2{Target: base, FileOrdinal: file, SymbolIdentity: t.SymbolIdentity, LanguageID: t.LanguageID}
	}
	ordered := captureset.OrderTargets(basic)
	out := make([]captureset.TargetV2, len(ordered))
	for i, t := range ordered {
		out[i] = meta[t.CensusOrdinal]
	}
	return out, by, nil
}
