package applicationinventory

import "lsp-trace/internal/publication"

const prepHeadCharge = 128 << 10
const nativePrepOutputMax = 256 << 10

func prepBound(n int) int {
	if n == 0 {
		return nativePrepOutputMax
	}
	return n
}
func prepFixed(config, bound int) uint64 {
	return uint64(2*prepHeadCharge + 2 + 8*(bound+1) + 2*config)
}
func prepPageGrant(config, input, bound int, remaining uint64) (uint64, bool) {
	if bound <= 0 || bound > nativePrepOutputMax || config <= 0 || config > 128<<10 || input <= 0 || input > 256<<10 {
		return 0, false
	}
	q := prepFixed(config, bound) + 2*uint64(input)
	return q, q <= remaining
}
func (x *nativePrepHead) accounting(config int) bool {
	p, c := x.Plan, x.Cursor
	bound := prepBound(p.PrepPageBound)
	if bound <= 0 || bound > nativePrepOutputMax {
		return false
	}
	if config <= 0 || config > 128<<10 || p.SourceDebit > 1<<40 || p.Regular > 1<<40 || p.ScanBytes > 1<<40 || c.InputBytes > p.ScanBytes || p.Ranges > p.Members || p.Members > p.Regular || c.Members > p.Members || c.Pages > c.Rows || c.Rows > p.Regular || c.SourceSpend > p.SourceDebit || !p.Root.Valid() {
		return false
	}
	if c.Pages == 0 && (c.Rows != 0 || c.Next != p.Root || c.Tail != (publication.StoredObject{}) || c.Last != "" || c.InputBytes != 0 || c.SourceSpend != 0 || c.Members != 0) || c.Pages != 0 && (!c.Tail.Valid() || c.Tail.Bytes > bound || c.Last == "") {
		return false
	}
	if p.PrepPageBound != 0 {
		if len(c.Peaks) > 41 || c.Ranges > p.Ranges || c.RangeMembers > 16 || (c.Members == 0) != (c.Ranges == 0) || (c.Ranges == 0) != (c.RangeMembers == 0) {
			return false
		}
		var pages uint64
		prev := uint64(1) << 41
		for _, v := range c.Peaks {
			if v.Pages == 0 || v.Pages >= prev || v.Pages&(v.Pages-1) != 0 || v.End > c.Ranges || v.First > v.End || !v.Ref.Valid() || v.Ref.Bytes > bound {
				return false
			}
			if c.RangePricing && v.End != 0 && (v.Low == 0 || v.High == 0 || v.Max < max(v.Low, v.High) || v.Max > 1<<20) || !c.RangePricing && (v.Low != 0 || v.High != 0 || v.Max != 0) {
				return false
			}
			prev = v.Pages
			pages += v.Pages
		}
		if pages != c.Pages || pages > 0 && c.Peaks[len(c.Peaks)-1].Ref != c.Tail || x.Stage == "PREPARED" && c.Ranges != p.Ranges {
			return false
		}
	} else if len(c.Peaks) > 0 || c.Ranges != 0 || c.RangeBytes != 0 || c.RangeMembers != 0 {
		return false
	}
	pages, bytes := c.Pages, c.InputBytes
	if x.Stage == "PREPARED" {
		if c.Next != (publication.StoredObject{}) || c.InputBytes != p.ScanBytes || c.Members != p.Members || c.SourceSpend != p.SourceDebit {
			return false
		}
	} else if !c.Next.Valid() || c.Next.Bytes > 256<<10 {
		return false
	}
	if x.Stage == "SPENT" {
		pages++
		bytes += uint64(c.Next.Bytes)
	}
	if bytes > p.ScanBytes || pages > (1<<40)/prepFixed(config, bound) {
		return false
	}
	return x.Debit == prepHeadCharge+p.SourceDebit+pages*prepFixed(config, bound)+2*bytes
}
