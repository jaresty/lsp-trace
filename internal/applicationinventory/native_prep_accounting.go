package applicationinventory

import "lsp-trace/internal/publication"

const prepHeadCharge = 128 << 10
const nativePrepOutputMax = 256 << 10

func prepFixed(config int) uint64 {
	return uint64(2*prepHeadCharge + 2 + 8*(nativePrepOutputMax+1) + 2*config)
}
func prepPageGrant(config, input int, remaining uint64) (uint64, bool) {
	if config <= 0 || config > 128<<10 || input <= 0 || input > 256<<10 {
		return 0, false
	}
	q := prepFixed(config) + 2*uint64(input)
	return q, q <= remaining
}
func (x *nativePrepHead) accounting(config int) bool {
	p, c := x.Plan, x.Cursor
	if config <= 0 || config > 128<<10 || p.SourceDebit > 1<<40 || p.Regular > 1<<40 || p.ScanBytes > 1<<40 || c.InputBytes > p.ScanBytes || p.Ranges > p.Members || p.Members > p.Regular || c.Members > p.Members || c.Pages > c.Rows || c.Rows > p.Regular || c.SourceSpend > p.SourceDebit || !p.Root.Valid() {
		return false
	}
	if c.Pages == 0 && (c.Rows != 0 || c.Next != p.Root || c.Tail != (publication.StoredObject{}) || c.Last != "" || c.InputBytes != 0 || c.SourceSpend != 0 || c.Members != 0) || c.Pages != 0 && (!c.Tail.Valid() || c.Tail.Bytes > nativePrepOutputMax || c.Last == "") {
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
	if bytes > p.ScanBytes || pages > (1<<40)/prepFixed(config) {
		return false
	}
	return x.Debit == prepHeadCharge+p.SourceDebit+pages*prepFixed(config)+2*bytes
}
