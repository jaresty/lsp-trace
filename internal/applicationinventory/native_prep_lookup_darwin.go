package applicationinventory

import (
	is "lsp-trace/internal/inventorysuccessor"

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
