package applicationinventory

import (
	"context"
	"encoding/json"
	is "lsp-trace/internal/inventorysuccessor"
	"lsp-trace/internal/publication"
	"slices"
)

// Store each carry's child references inside the new immutable page, without
// a second write. Each tree has log2(Pages) children followed by local rows.
func (p *preparedPage) attach(c *is.NativePrepCursor) is.PrepPeak {
	v := is.PrepPeak{Pages: 1}
	if len(p.Members) > 0 {
		v.First = p.Members[0].Ordinal
		v.End = p.Members[len(p.Members)-1].Ordinal + 1
	}
	for len(c.Peaks) > 0 && c.Peaks[len(c.Peaks)-1].Pages == v.Pages {
		n := len(c.Peaks) - 1
		ch := c.Peaks[n]
		c.Peaks = c.Peaks[:n]
		p.Children = append(p.Children, ch)
		v.Pages += ch.Pages
		if ch.End != 0 {
			if v.End == 0 {
				v.End = ch.End
			}
			v.First = ch.First
		}
	}
	slices.Reverse(p.Children)
	return v
}

// Read-only lookup, not acquisition permission. The caller supplies the paid
// byte allowance. Charge every content-addressed read before opening it. Only
// intersecting subtrees are opened. Empty subtrees are never visited.
func lookupPreparedOrdinal(ctx context.Context, r *publication.Root, run string, x *nativePrepHead, ordinal, allow uint64) ([]preparedMember, uint64, error) {
	bad := ErrDurableInventory
	if x == nil || x.Stage != "PREPARED" || x.Plan.PrepPageBound <= 0 || x.Cursor.Ranges != x.Plan.Ranges || ordinal >= x.Plan.Ranges {
		return nil, 0, bad
	}
	var out []preparedMember
	var spent, visits uint64
	var walk func([]is.PrepPeak, uint64) error
	walk = func(ps []is.PrepPeak, total uint64) error {
		if len(ps) > 41 || total > 1<<40 {
			return bad
		}
		for _, v := range ps {
			if v.Pages == 0 || v.Pages > total || v.Pages&(v.Pages-1) != 0 || v.End > x.Plan.Ranges || v.First > v.End {
				return bad
			}
			total -= v.Pages
			if ordinal < v.First || ordinal >= v.End {
				continue
			}
			if !v.Ref.Valid() || v.Ref.Bytes > x.Plan.PrepPageBound || ctx.Err() != nil {
				return bad
			}
			q := 2*uint64(v.Ref.Bytes+1) + 512
			if q > allow-spent || visits >= 16*41 {
				return bad
			}
			spent += q
			visits++
			b, e := publication.ReadObject(r, "folder-prepared-page-", v.Ref)
			var p preparedPage
			if e != nil || json.Unmarshal(b, &p) != nil || p.Run != run || p.Plan != x.Plan.Identity || len(p.Members) > 128 {
				return bad
			}
			if e = walk(p.Children, v.Pages-1); e != nil {
				return e
			}
			for _, m := range p.Members {
				if m.Ordinal == ordinal {
					if len(out) >= 16 || len(out) > 0 && out[len(out)-1].File.Path >= m.File.Path {
						return bad
					}
					out = append(out, m)
				}
			}
		}
		if total != 0 {
			return bad
		}
		return nil
	}
	if e := walk(x.Cursor.Peaks, x.Cursor.Pages); e != nil || len(out) == 0 || ctx.Err() != nil {
		return nil, spent, bad
	}
	return out, spent, nil
}
