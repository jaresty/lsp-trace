package inventorysuccessor

import "lsp-trace/internal/publication"

// Hard read ceiling retained for both legacy and fresh indexes. Only legacy
// heads use the original fixed grant and all-plan source allowance.
const PreparedLookupAllowance uint64 = 1 << 20

type RangeSpend struct {
	Looking                    bool `json:",omitempty"`
	Reads, Source, PriorPrefix uint64
	ReceiptExtra               uint64 `json:",omitempty"`
}
type PreparedPeerHead struct {
	Price       *RangeSpend `json:",omitempty"`
	Next, Debit uint64
	Spent       bool
	Prefix      publication.StoredObject
	// LargePrior commits the receipt itself, not the smaller prefix containing its ref.
	LargePrior *publication.StoredObject `json:",omitempty"`
}

// PriorReceiptMatches keeps old heads bounded by their prepaid 16 KiB allowance.
func (q PreparedPeerHead) PriorReceiptMatches(ref publication.StoredObject) bool {
	if !ref.Valid() {
		return false
	}
	if q.LargePrior == nil {
		return ref.Bytes <= 16<<10
	}
	return q.Next > 0 && q.Price != nil && *q.LargePrior == ref && ref.Bytes > 16<<10 && ref.Bytes <= 8<<20
}

func (q PreparedPeerHead) ServiceControl() uint64 {
	base := RangeServiceControl(q.Prefix.Bytes)
	if q.LargePrior != nil && q.PriorReceiptMatches(*q.LargePrior) {
		base += 4 * uint64(q.LargePrior.Bytes-(16<<10))
	}
	return base
}

func PreparedPeerCost(ordinal, source uint64) uint64 {
	control := uint64(4 << 20)
	if ordinal > 0 {
		control = 1 << 20
	}
	return control + PreparedLookupAllowance + source
}
func (q PreparedPeerHead) Valid(ranges, source uint64) bool {
	if q.LargePrior != nil && !q.PriorReceiptMatches(*q.LargePrior) {
		return false
	}
	if source > 1<<40 || q.Next >= ranges || q.Next >= 1<<40 || (q.Next == 0) != (q.Prefix == (publication.StoredObject{})) || q.Next > 0 && (!q.Prefix.Valid() || q.Prefix.Bytes > 4<<10) {
		return false
	}
	if v := q.Price; v != nil {
		look, service := q.Next, q.Next
		if q.Spent {
			look++
			if !v.Looking {
				service++
			}
		} else if v.Looking {
			return false
		}
		later := uint64(0)
		if service != 0 {
			later = service - 1
		}
		if look == 0 || look > 1<<30 || v.Reads < look || v.Reads > look*PreparedLookupAllowance || v.Source > source || v.Source < service || v.PriorPrefix < later || v.PriorPrefix > later*(4<<10) {
			return false
		}
		control := look * LookupHeadControl
		if service != 0 {
			control += RangeServiceControl(0) + later*(rangeBase+rangeReceiptRead)
		}
		return v.ReceiptExtra%4 == 0 && v.ReceiptExtra <= later*(4*((8<<20)-(16<<10))) && q.Debit == control+4*v.PriorPrefix+v.Reads+v.Source+v.ReceiptExtra
	}
	steps := q.Next
	if q.Spent {
		steps++
	}
	if steps == 0 {
		return false
	}
	first, step := PreparedPeerCost(0, source), PreparedPeerCost(1, source)
	return first <= 1<<40 && steps-1 <= ((1<<40)-first)/step && q.Debit == first+(steps-1)*step
}

// Change a copy, never the paid predecessor. On shortfall no usable head.
func (q PreparedPeerHead) LookupClaim(x NativePrepCursor, remaining uint64) (PreparedPeerHead, uint64, bool) {
	v := RangeSpend{}
	if q.Price != nil {
		v = *q.Price
	} else if q.Next != 0 || q.Debit != 0 {
		return PreparedPeerHead{}, 0, false
	}
	read, ok := x.LookupQuote(q.Next)
	charge := read + LookupHeadControl
	if !ok || q.Spent || charge > remaining || charge > ^uint64(0)-q.Debit || read > ^uint64(0)-v.Reads {
		return PreparedPeerHead{}, 0, false
	}
	v.Reads += read
	v.Looking = true
	q.Price = &v
	q.Debit += charge
	q.Spent = true
	return q, charge, true
}
func (q PreparedPeerHead) ServiceClaim(source, remaining uint64) (PreparedPeerHead, uint64, bool) {
	if !q.Spent || q.Price == nil || !q.Price.Looking || source == 0 || source > 1<<40 || q.Prefix.Bytes < 0 || q.Prefix.Bytes > 4<<10 {
		return PreparedPeerHead{}, 0, false
	}
	if q.LargePrior != nil && !q.PriorReceiptMatches(*q.LargePrior) {
		return PreparedPeerHead{}, 0, false
	}
	control := q.ServiceControl()
	extra := control - RangeServiceControl(q.Prefix.Bytes)
	if extra > ^uint64(0)-q.Price.ReceiptExtra {
		return PreparedPeerHead{}, 0, false
	}
	charge := control + source
	if charge > remaining || charge > ^uint64(0)-q.Debit || source > ^uint64(0)-q.Price.Source || uint64(q.Prefix.Bytes) > ^uint64(0)-q.Price.PriorPrefix {
		return PreparedPeerHead{}, 0, false
	}
	v := *q.Price
	v.Looking = false
	v.ReceiptExtra += extra
	v.Source += source
	v.PriorPrefix += uint64(q.Prefix.Bytes)
	q.Price = &v
	q.Debit += charge
	return q, charge, true
}
