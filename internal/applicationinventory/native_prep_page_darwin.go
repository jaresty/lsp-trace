package applicationinventory

import (
	"context"
	"encoding/json"
	"lsp-trace/internal/censusacquisition"
	is "lsp-trace/internal/inventorysuccessor"
	"lsp-trace/internal/publication"
	"lsp-trace/internal/scopejob"
	"lsp-trace/sessionruntime"
	"net/url"
	"path/filepath"
)

type preparedMember struct {
	File     censusacquisition.SourceFile
	Size     uint32
	Eligible bool
	Digest   [32]byte
}

// Consume exactly one authenticated native run page, in ascending order. The
// previous commitment is in the new object's hash; interrupted writes cannot
// advertise a successor. Dates of these reads are not enumeration timestamps.
func freezeNativePage(ctx context.Context, r *publication.Root, run string, c scopejob.Config, p is.StagedNativePlan, x is.NativePrepCursor) (is.NativePrepCursor, error) {
	bad := ErrDurableInventory
	if ctx.Err() != nil || !x.Next.Valid() || x.Next.Bytes > 256<<10 || x.Rows >= p.Regular {
		return x, bad
	}
	page, e := is.ReadNativePrepInput(r, run, x.Next)
	if e != nil || uint64(len(page.Rows)) > p.Regular-x.Rows {
		return x, bad
	}
	sel, e := censusacquisition.PrepareSourceSelection(c.Workspace, censusacquisition.Filters{Includes: c.Includes, Excludes: c.Excludes})
	if e != nil {
		return x, e
	}
	out := struct {
		Run, Plan       string
		Page            uint64
		Input, Previous publication.StoredObject
		Members         []preparedMember
	}{Run: run, Plan: p.Identity, Page: x.Pages, Input: x.Next, Previous: x.Tail}
	for i := len(page.Rows) - 1; i >= 0; i-- {
		v := page.Rows[i]
		if ctx.Err() != nil || v.Path <= x.Last || v.Size < 0 {
			return x, bad
		}
		x.Last = v.Path
		x.Rows++
		f := censusacquisition.SourceFile{Path: v.Path, URI: (&url.URL{Scheme: "file", Path: filepath.Join(c.Workspace, v.Path)}).String(), LanguageID: v.Language}
		yes, e := sel.Select(f)
		if e != nil {
			return x, e
		}
		if !yes {
			continue
		}
		size := uint32(max(1, min(v.Size, sessionruntime.MaxDocumentSupplyBytes)))
		cost := 4 * (uint64(size) + 1)
		if x.SourceSpend > p.SourceDebit || cost > p.SourceDebit-x.SourceSpend {
			return x, bad
		}
		x.SourceSpend += cost
		d, e := sessionruntime.FrozenMemberDigest(ctx, c.Workspace, f.Path, f.URI, size)
		if e != nil {
			return x, e
		}
		out.Members = append(out.Members, preparedMember{f, size, v.Selected, d})
		x.Members++
	}
	x.Pages++
	x.InputBytes += uint64(x.Next.Bytes)
	x.Next = page.Prev
	if (x.Rows == p.Regular) != (x.Next == (publication.StoredObject{})) || x.Rows == p.Regular && (x.Members != p.Members || x.SourceSpend != p.SourceDebit) {
		return x, bad
	}
	b, e := json.Marshal(out)
	if e != nil || len(b) > nativePrepOutputMax || ctx.Err() != nil {
		return x, bad
	}
	x.Tail, e = publication.StoreObject(r, "folder-prepared-page-", b)
	return x, e
}
