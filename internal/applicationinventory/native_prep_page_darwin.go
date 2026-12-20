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

type preparedMember = is.PreparedMember

type preparedPage struct {
	Run, Plan       string
	Page            uint64
	Input, Previous publication.StoredObject
	Children        []is.PrepPeak `json:",omitempty"`
	Members         []preparedMember
}

// Consume exactly one authenticated native run page, in ascending order. The
// previous commitment is in the new object's hash; interrupted writes cannot
// advertise a successor. Dates of these reads are not enumeration timestamps.
func freezeNativePage(ctx context.Context, r *publication.Root, run string, c scopejob.Config, p is.StagedNativePlan, x is.NativePrepCursor) (is.NativePrepCursor, error) {
	bad := ErrDurableInventory
	if ctx.Err() != nil || !x.Next.Valid() || x.Next.Bytes > 256<<10 || x.Rows >= p.Regular {
		return x, bad
	}
	page, e := is.ReadNativePrepInputContext(ctx, r, run, x.Next)
	if e != nil || uint64(len(page.Rows)) > p.Regular-x.Rows {
		return x, bad
	}
	sel, e := censusacquisition.PrepareSourceSelection(c.Workspace, censusacquisition.Filters{Includes: c.Includes, Excludes: c.Excludes})
	if e != nil {
		return x, e
	}
	out := preparedPage{Run: run, Plan: p.Identity, Page: x.Pages, Input: x.Next, Previous: x.Tail}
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
		var ordinal uint64
		if p.PrepPageBound != 0 {
			price := uint64(size) + 1
			if v.Selected {
				price *= 2
			}
			limit := is.NewInventoryNativeProfileV1().Limits.SourceBytes
			if price > limit || x.RangeBytes > limit {
				return x, bad
			}
			if x.RangeMembers == 0 || x.RangeMembers == 16 || price > limit-x.RangeBytes {
				x.Ranges++
				x.RangeMembers = 0
				x.RangeBytes = 0
			}
			if x.Ranges > p.Ranges {
				return x, bad
			}
			x.RangeMembers++
			x.RangeBytes += price
			ordinal = x.Ranges - 1
		}
		out.Members = append(out.Members, preparedMember{Ordinal: ordinal, File: f, Size: size, Eligible: v.Selected, Digest: d})
		x.Members++
	}
	x.Pages++
	x.InputBytes += uint64(x.Next.Bytes)
	x.Next = page.Prev
	if (x.Rows == p.Regular) != (x.Next == (publication.StoredObject{})) || x.Rows == p.Regular && (x.Members != p.Members || x.SourceSpend != p.SourceDebit) {
		return x, bad
	}
	var peak is.PrepPeak
	if p.PrepPageBound != 0 {
		if x.Rows == p.Regular && x.Ranges != p.Ranges {
			return x, bad
		}
		peak = out.attach(&x)
	}
	b, e := json.Marshal(out)
	if e != nil || len(b) > prepBound(p.PrepPageBound) || ctx.Err() != nil {
		return x, bad
	}
	x.Tail, e = publication.StoreObjectContext(ctx, r, "folder-prepared-page-", b)
	if e == nil && p.PrepPageBound != 0 {
		peak.Ref = x.Tail
		if x.RangePricing {
			if !is.PricePrepPeak(&peak, out.Children) {
				return x, bad
			}
		}
		x.Peaks = append(x.Peaks, peak)
	}
	return x, e
}
