package inventorysuccessor

import "lsp-trace/internal/publication"

// Reverse verification is paid independently of peer service. Each row buys
// one hard-capped frozen lookup, one bounded canonical page write/read and
// the existing prefix/observation/receipt/witness lanes. No new peer grant.
type PreparedTerminalAudit struct {
	Remaining                                               uint64
	Spent                                                   bool `json:",omitempty"`
	Link                                                    publication.StoredObject
	Expected                                                RangeCapture
	Root, FirstPath, LastPath                               string
	Members, Source, ObservationBytes, Debit, AggregatePaid uint64
}

const preparedAuditRow = auditRowDebit + PreparedLookupAllowance + 8*(64<<10)

func PreparedAuditQuote(remaining uint64) uint64 {
	if remaining == 0 {
		return 0
	}
	return auditControlDebit + min(remaining, uint64(PreparedAuditWindow()))*preparedAuditRow
}
func (a PreparedTerminalAudit) Valid(ranges, members, source uint64) bool {
	if ranges < 2 || ranges > 1<<30 || a.Remaining >= ranges || a.Members > members || a.Source > source || len(a.FirstPath) > 4096 || len(a.LastPath) > 4096 {
		return false
	}
	checked := ranges - 1 - a.Remaining
	paid := ((checked+PreparedAuditWindow()-1)/PreparedAuditWindow())*auditControlDebit + checked*preparedAuditRow
	if a.Spent {
		if a.Remaining == 0 {
			return false
		}
		paid += PreparedAuditQuote(a.Remaining)
	}
	if a.AggregatePaid != 0 {
		if a.Remaining != 0 || a.Spent || a.AggregatePaid != a.AggregateQuote(ranges) {
			return false
		}
		paid += a.AggregatePaid
	}
	if paid != a.Debit || a.Members < checked || a.Members > 16*checked || a.ObservationBytes > checked*(64<<10) {
		return false
	}
	if checked == 0 {
		if a.Root != "" || a.FirstPath != "" || a.LastPath != "" || a.Source != 0 || a.ObservationBytes != 0 {
			return false
		}
	} else if !hashV2(a.Root) || a.FirstPath == "" || a.LastPath < a.FirstPath || a.Source == 0 || a.ObservationBytes == 0 {
		return false
	}
	if a.Remaining == 0 {
		return a.Link == (publication.StoredObject{}) && a.Expected == (RangeCapture{})
	}
	return a.Link.Valid() && a.Link.Bytes <= FolderRangePrefixMax && (checked == 0 || a.Expected.Ref.Valid() && a.Expected.Used > 0)
}

// Pay aggregate observation projections and witness/revision checks before
// the final operation, independently of the completion owner's own seal quote.
func (a PreparedTerminalAudit) AggregateQuote(ranges uint64) uint64 {
	return 4*(a.ObservationBytes+(64<<10)) + ranges*(16<<10)
}
