package inventorysuccessor

// A page is read once for any intersecting ordinal. Children are in canonical
// source order: only their boundary ordinal may overlap. Endpoint costs are
// exact up to the historical lookup cap; Max bounds the interior cost before
// saturation. A saturated grant can still refuse before an unaffordable read.
func (p PrepPeak) price(n uint64) uint64 {
	if n < p.First || n >= p.End {
		return 0
	}
	if n == p.First {
		return p.Low
	}
	if n+1 == p.End {
		return p.High
	}
	return p.Max
}
func PricePrepPeak(v *PrepPeak, children []PrepPeak) bool {
	if !v.Ref.Valid() || len(children) > 41 {
		return false
	}
	if v.End == 0 {
		return true
	}
	self := 2*uint64(v.Ref.Bytes+1) + 512
	var end, tail, maxChild, lo, hi uint64
	for _, c := range children {
		if c.End == 0 {
			continue
		}
		if c.First >= c.End || c.Low == 0 || c.High == 0 || c.Max < max(c.Low, c.High) || c.Max > PreparedLookupAllowance || c.First+1 < end {
			return false
		}
		maxChild = max(maxChild, c.Max)
		lo += c.price(v.First)
		hi += c.price(v.End - 1)
		if end == c.First+1 {
			maxChild = max(maxChild, tail+c.Low)
			if c.First+1 == c.End {
				tail += c.Low
			} else {
				tail = c.High
			}
		} else {
			tail = c.High
		}
		end = c.End
	}
	v.Low = min(PreparedLookupAllowance, self+lo)
	v.High = min(PreparedLookupAllowance, self+hi)
	v.Max = min(PreparedLookupAllowance, self+maxChild)
	return v.Max >= max(v.Low, v.High)
}
func (x NativePrepCursor) LookupQuote(n uint64) (uint64, bool) {
	if !x.RangePricing || n >= x.Ranges || len(x.Peaks) > 41 {
		return 0, false
	}
	var sum uint64
	for _, p := range x.Peaks {
		if p.End != 0 && (p.Max > PreparedLookupAllowance || p.Low == 0 || p.High == 0 || p.Max < max(p.Low, p.High)) {
			return 0, false
		}
		sum += p.price(n)
	}
	return min(sum, PreparedLookupAllowance), sum > 0
}

// Keep all unknown output on its existing capture ledger. Control uses the
// existing prep head lane for each CAS, cursor's enforced 8192 byte limit,
// 4 KiB next-prefix limit, and actual prior prefix size (read twice). Until
// capture, reserve worst-case receipt/control reads, not the empty receipt.
const LookupHeadControl uint64 = 128 << 10

const rangeReceiptRead = 4 * ((16 << 10) + 2048) // authenticated receipt + bound record, including decode/validation
const rangeBase = 2*LookupHeadControl + 24*8192 + 8*(4<<10) + rangeReceiptRead

func RangeServiceControl(prevBytes int) uint64 {
	if prevBytes == 0 {
		return rangeBase + 8*8192 /* first cursor publication */
	}
	return rangeBase + rangeReceiptRead + 4*uint64(prevBytes)
}
