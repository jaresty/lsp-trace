package inventorysuccessor

import (
	"bytes"
	"context"
	"encoding/json"
	"lsp-trace/internal/censussourceplan"
	"lsp-trace/internal/publication"
)

// Verify one already captured row against the original content-addressed
// index, not against a fresh workspace scan. The page retains membership
// metadata only. Verification cannot supply a live discovery operation.
func VerifyPreparedAuditRow(ctx context.Context, r *publication.Root, run, den string, index PreparedIndex, row CapturedRangePrefix, link publication.StoredObject, rev [32]byte, upper string, pay ...func(uint64) error) (FinalRangeWitness, uint64, int, string, string, error) {
	var z FinalRangeWitness
	bad := ErrDiscoveryProvenance
	if row.Ordinal < 0 || !hashV2(row.Completion) || !hashV2(row.Observation) || row.Captured.Observation != row.Observation {
		return z, 0, 0, "", "", bad
	}
	quote, ok := index.Cursor.LookupQuote(uint64(row.Ordinal))
	if !ok {
		return z, 0, 0, "", "", bad
	}
	m, _, e := LookupPreparedOrdinal(ctx, func(ref publication.StoredObject) ([]byte, error) {
		return publication.ReadObject(r, "folder-prepared-page-", ref)
	}, run, &index, uint64(row.Ordinal), quote)
	if e != nil || len(m) == 0 {
		return z, 0, 0, "", "", bad
	}
	first, last := m[0].File.Path, m[len(m)-1].File.Path
	if first == "" || upper != "" && last >= upper {
		return z, 0, 0, "", "", bad
	}
	page := frozenRangePage{Ordinal: row.Ordinal}
	for _, v := range m {
		page.Members = append(page.Members, frozenRangeMember{v.File, v.Size, v.Eligible, v.Digest})
	}
	raw, e := json.Marshal(page)
	if e != nil || len(raw) > folderRangePageMax {
		return z, 0, 0, "", "", bad
	}
	ref, e := publication.StoreObject(r, "folder-frozen-page-", raw)
	if e != nil {
		return z, 0, 0, "", "", e
	}
	w, src, e := readAuditPage(ctx, r, FrozenRangeSnapshot{Run: run, Den: den, Plan: censussourceplan.Plan{Identity: index.Plan.Identity}}, row, link, rev, ref, pay...)
	if e != nil {
		return z, 0, 0, "", "", e
	}
	return w, src, len(m), first, last, nil
}

func publishPreparedWitness(ctx context.Context, r *publication.Root, w FinalRangeWitness) ([]byte, error) {
	raw, e := json.Marshal(w)
	if e != nil || len(raw) > 2048 || ctx.Err() != nil {
		return nil, ErrDiscoveryProvenance
	}
	commit, e := publication.PublishBoundFile(r, FinalRangeWitnessName(w.Run, w.Ordinal), raw, func(b []byte) error {
		if !bytes.Equal(b, raw) {
			return ErrDiscoveryProvenance
		}
		return ctx.Err()
	})
	if e != nil || commit == nil || !commit.NamespaceAtomic || commit.VerificationStatus != "VERIFIED" || commit.DirectorySyncStatus != publication.DirectorySyncComplete || commit.CloseStatus != publication.CloseComplete {
		return nil, ErrDiscoveryProvenance
	}
	return raw, nil
}
func (a *PreparedTerminalAudit) Advance(ctx context.Context, r *publication.Root, run, den string, index PreparedIndex, row CapturedRangePrefix, rev [32]byte, pay ...func(uint64) error) error {
	if !a.Spent || a.Remaining == 0 || row.Ordinal != int(a.Remaining-1) {
		return ErrDiscoveryProvenance
	}
	w, src, n, first, last, e := VerifyPreparedAuditRow(ctx, r, run, den, index, row, a.Link, rev, a.FirstPath, pay...)
	if e != nil {
		return e
	}
	buf, e := publishPreparedWitness(ctx, r, w)
	if e != nil {
		return e
	}
	if a.LastPath == "" {
		a.LastPath = last
	}
	a.FirstPath = first
	a.Root = FinalRangeFold(a.Root, buf)
	a.Source += src
	a.Members += uint64(n)
	a.ObservationBytes += w.ObservationBytes
	a.Remaining--
	a.Link = row.Previous
	a.Expected = row.Before
	return nil
}
