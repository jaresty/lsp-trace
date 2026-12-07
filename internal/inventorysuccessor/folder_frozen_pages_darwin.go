package inventorysuccessor

import (
	"context"
	"encoding/json"
	"lsp-trace/internal/censusacquisition"
	"lsp-trace/internal/censussourceplan"
	"lsp-trace/internal/publication"
	"runtime/trace"
)

// Per additional ordinal, fixed disjoint logical allowances paid once from
// acquisitionRemaining before freeze. A page can be published once, consumed
// on its own turn, and consumed again at final assembly. The prior observation
// (not source bytes) has its own verification lane. No unbounded reread of the
// complete plan is priced as a single page. Storage quota still meters each IO.
const (
	folderRangePageMax        = 64 << 10
	FolderRangeIndexMax       = 16 << 10
	FolderRangePrefixMax      = 4 << 10
	folderPriorObservationMax = 64 << 10
	folderContinuationDebit   = 8*folderRangePageMax + 12*(16<<10) + 4*FolderRangeIndexMax + 12*FolderRangePrefixMax + folderPriorObservationMax + 4*(16<<10) + 80<<10
)

// Page references in the committed manifest freeze order and range boundaries.
// Historical paged snapshots reconstructed the denominator on the final claim.
// Fresh snapshots verify prior pages in paid, independently claimed windows.
type frozenRangeMember struct {
	File     censusacquisition.SourceFile
	Size     uint32
	Eligible bool
	Digest   [32]byte
}
type frozenRangePage struct {
	Ordinal int
	Members []frozenRangeMember
}

// freezePages reads each paid source exactly once. Only the first page's
// digests are returned live; subsequent operations obtain theirs from the
// content-addressed page, never from a new baseline of the workspace.
func (s FrozenRangeSnapshot) freezePages(ctx context.Context, r *publication.Root, freeze func(censusacquisition.SourceFile) ([32]byte, error)) (FrozenRangeSnapshot, map[string][32]byte, error) {
	first := make(map[string][32]byte, 16)
	out := FrozenRangeSnapshot{AuditV1: true, Run: s.Run, Den: s.Den, Plan: censussourceplan.Plan{Identity: s.Plan.Identity, Authority: s.Plan.Authority}}
	for _, part := range s.Plan.Partitions {
		if ctx.Err() != nil {
			return FrozenRangeSnapshot{}, nil, ctx.Err()
		}
		page := frozenRangePage{Ordinal: part.Ordinal}
		for _, f := range part.Members {
			v, e := freeze(f)
			if e != nil {
				return FrozenRangeSnapshot{}, nil, e
			}
			if part.Ordinal == 0 {
				first[f.URI] = v
			}
			page.Members = append(page.Members, frozenRangeMember{f, s.Sizes[f.URI], s.Eligible[f.URI], v})
		}
		raw, e := json.Marshal(page)
		if e != nil || len(raw) > folderRangePageMax {
			return FrozenRangeSnapshot{}, nil, ErrDiscoveryProvenance
		}
		ref, e := publication.StoreObject(r, "folder-frozen-page-", raw)
		if e != nil {
			return FrozenRangeSnapshot{}, nil, e
		}
		out.Pages = append(out.Pages, ref)
	}
	if e := ctx.Err(); e != nil {
		return FrozenRangeSnapshot{}, nil, e
	}
	return out, first, nil
}
func (s FrozenRangeSnapshot) loadPages(ctx context.Context, r *publication.Root, next int, all bool) (FrozenRangeSnapshot, error) {
	base := 0
	slots := len(s.Pages)
	if s.AuditV1 && !all {
		slots = 1
		base = next
	}
	s.Plan.Partitions = make([]censussourceplan.Partition, slots)
	s.Sizes = map[string]uint32{}
	s.Eligible = map[string]bool{}
	s.Digests = map[string][32]byte{}
	lo, hi := next, next+1
	if all {
		lo, hi = 0, len(s.Pages)
	}
	for i := lo; i < hi; i++ {
		ref := s.Pages[i]
		if ctx.Err() != nil || !ref.Valid() || ref.Bytes > folderRangePageMax {
			return s, ErrDiscoveryProvenance
		}
		raw, e := publication.ReadObject(r, "folder-frozen-page-", ref)
		var p frozenRangePage
		if e != nil || json.Unmarshal(raw, &p) != nil || p.Ordinal != i || len(p.Members) < 1 || len(p.Members) > 16 {
			return s, ErrDiscoveryProvenance
		}
		if trace.IsEnabled() {
			trace.Logf(ctx, "folder.frozen.page-read", "ordinal=%d final=%t bytes=%d", i, all, len(raw))
		}
		part := censussourceplan.Partition{Ordinal: i}
		for _, m := range p.Members {
			f := m.File
			if _, dup := s.Digests[f.URI]; dup {
				return s, ErrDiscoveryProvenance
			}
			s.Sizes[f.URI] = m.Size
			s.Eligible[f.URI] = m.Eligible
			s.Digests[f.URI] = m.Digest
			s.Plan.Files = append(s.Plan.Files, f)
			part.Members = append(part.Members, f)
		}
		s.Plan.Partitions[i-base] = part
	}
	return s, nil
}
