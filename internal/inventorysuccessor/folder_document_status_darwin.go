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
// descriptor is read only after that check. This lane does not accept paged rows.
func VerifyDocumentRangeObservation(ctx context.Context, part *publication.Root, s FrozenRangeSnapshot, x CapturedRangePrefix, work uint64) error {
	if len(s.Plan.Partitions) != 2 || x.Ordinal != 0 || work == 0 {
		return ErrDiscoveryProvenance
	}
	raw, e := publication.ReadVerifiedBoundFileCheckedContext(ctx, part, "observation.json", folderPriorObservationMax)
	if e != nil {
		return e
	}
	if digest(raw) != x.Captured.Observation {
		return ErrDiscoveryProvenance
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
	if !validateFrozenCandidateRows(r.Candidates, page, false) {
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
