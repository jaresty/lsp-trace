package inventorysuccessor

import (
	"context"
	"encoding/json"
	"lsp-trace/internal/censusacquisition"
	pa "lsp-trace/internal/partitionaccounting"
	"lsp-trace/internal/publication"
	"lsp-trace/sessionruntime"
	"slices"
)

// Expected observation digest comes from the verified range receipt; the document
// descriptor is read only after that check. Page reads require their own prepaid window; never borrow document work.
func VerifyDocumentRangeObservation(ctx context.Context, store, part *publication.Root, s FrozenRangeSnapshot, x CapturedRangePrefix, work uint64) error {
	if x.Ordinal != 0 || work == 0 {
		return ErrDiscoveryProvenance
	}
	if len(s.Pages) != 0 {
		if !s.AuditV1 || len(s.Pages) < 2 || len(s.Plan.Partitions) != 0 {
			return ErrDiscoveryProvenance
		}
		// Page zero is the membership attested by this receipt. Later pages
		// are not evidence for it and must not be opened by this inspection.
		var err error
		s, err = s.loadPages(ctx, store, 0, false)
		if err != nil {
			return err
		}
	} else if len(s.Plan.Partitions) != 2 {
		return ErrDiscoveryProvenance
	}
	raw, e := publication.ReadVerifiedBoundFileCheckedContext(ctx, part, "observation.json", folderPriorObservationMax)
	if e != nil {
		return e
	}
	if digest(raw) != x.Captured.Observation {
		return ErrDiscoveryProvenance
	}
	var m observationPages
	if json.Unmarshal(raw, &m) != nil {
		return ErrDiscoveryProvenance
	}
	paged := m.Schema == observationPagesSchema
	if paged {
		cost := statusPageWork(m.Bytes)
		if cost == 0 || m.StatusPageWork != cost {
			return ErrDiscoveryProvenance
		}
		// Consume the entire per-inspection window before the first page open.
		raw, _, _, e = expandAuthenticatedObservation(ctx, part, raw, uint64(len(raw)+m.Bytes))
		if e != nil {
			return e
		}
	}
	var r struct {
		Schema, Run, Plan, Denominator, Completion string
		Ordinal                                    int
		Members                                    []censusacquisition.SourceFile
		Candidates                                 *pa.CandidateCoverage
		Documents                                  *sessionruntime.FrozenDocumentManifest
	}
	if json.Unmarshal(raw, &r) != nil || r.Schema != "lsp-trace.partition-observation.v2" || r.Ordinal != 0 || r.Run != s.Run || r.Plan != s.Plan.Identity || r.Denominator != s.Den || r.Completion != x.Completion || r.Documents == nil || r.Documents.ReadWork != work || r.Candidates == nil || !slices.Equal(r.Members, s.Plan.Partitions[0].Members) {
		return ErrDiscoveryProvenance
	}
	var page frozenRangePage
	for _, f := range r.Members {
		page.Members = append(page.Members, frozenRangeMember{File: f, Digest: s.Digests[f.URI]})
	}
	if !validateFrozenCandidateRows(r.Candidates, page, paged) {
		return ErrDiscoveryProvenance
	}
	e = r.Documents.Verify(ctx, part, func(n uint64) error {
		if n > work {
			return ErrDiscoveryProvenance
		}
		work -= n
		return nil
	})
	if e != nil {
		return e
	}
	if work != 0 {
		return ErrDiscoveryProvenance
	}
	return nil
}
