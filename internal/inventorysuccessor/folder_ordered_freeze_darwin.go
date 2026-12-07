package inventorysuccessor

import (
	"context"
	"encoding/json"
	"lsp-trace/internal/censusacquisition"
	"lsp-trace/internal/censussourceplan"
	"lsp-trace/internal/publication"
	"lsp-trace/sessionruntime"
)

// Entered only after FreezeRangeSources takes the exact paid FREEZING CAS.
// Every member digest and range is fixed before publishing the first cursor.
func (p *FolderPartitionsV2) freezeOrdered(ctx context.Context, workspace string) (FrozenRangeSnapshot, error) {
	var zero FrozenRangeSnapshot
	n := p.native
	if p.index == nil || workspace != p.index.c.Workspace {
		return zero, ErrDiscoveryProvenance
	}
	s := nativeSorter{ctx: ctx, r: p.root, run: p.run, funded: n.ScanDebit}
	snap := FrozenRangeSnapshot{NativeOrder: n, AuditV1: true, Run: p.run, Den: p.den, Plan: censussourceplan.Plan{Identity: n.Identity}}
	var page frozenRangePage
	first := censussourceplan.Partition{}
	sizes := map[string]uint32{}
	eligible := map[string]bool{}
	digests := map[string][32]byte{}
	flush := func() error {
		if len(page.Members) == 0 || len(page.Members) > 16 || len(snap.Pages) != page.Ordinal || ctx.Err() != nil {
			return ErrDiscoveryProvenance
		}
		raw, e := json.Marshal(page)
		if e != nil || len(raw) > folderRangePageMax {
			return ErrDiscoveryProvenance
		}
		ref, e := publication.StoreObject(p.root, "folder-frozen-page-", raw)
		if e == nil {
			snap.Pages = append(snap.Pages, ref)
		}
		return e
	}
	got, e := s.walk(p.index.c, nativeRun{n.Root, n.Regular}, func(ordinal int, f censusacquisition.SourceFile, cap uint32, selected bool) error {
		if ordinal != page.Ordinal {
			if e := flush(); e != nil {
				return e
			}
			page = frozenRangePage{Ordinal: ordinal}
		}
		d, e := sessionruntime.FrozenMemberDigest(ctx, workspace, f.Path, f.URI, cap)
		if e != nil {
			return e
		}
		page.Members = append(page.Members, frozenRangeMember{f, cap, selected, d})
		if ordinal == 0 {
			first.Members = append(first.Members, f)
			sizes[f.URI] = cap
			eligible[f.URI] = selected
			digests[f.URI] = d
		}
		return nil
	})
	if e != nil {
		return zero, e
	}
	if got.Identity != n.Identity || got.Members != n.Members || got.Ranges != n.Ranges || got.SourceDebit != n.SourceDebit || s.spent != n.ScanDebit || s.read != n.ScanBytes {
		return zero, ErrDiscoveryProvenance
	}
	if e = flush(); e != nil {
		return zero, e
	}
	if uint64(len(snap.Pages)) != n.Ranges || ctx.Err() != nil {
		return zero, ErrDiscoveryProvenance
	}
	p.plan.Files = first.Members
	p.plan.Partitions = []censussourceplan.Partition{first}
	p.sizes = sizes
	p.eligible = eligible
	p.digests = digests
	return snap, nil
}
