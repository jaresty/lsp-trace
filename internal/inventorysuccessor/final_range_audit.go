package inventorysuccessor

import "lsp-trace/internal/publication"

// A status witness, never a grant. Each reverse window has one exact-head
// claim; only its successful caller may check records and advance the suffix.
type FinalRangeAudit struct {
	Remaining          int
	Link               publication.StoredObject
	Expected           RangeCapture
	Root               string
	Supplement         uint64 `json:",omitempty"`
	SourceDebit, Spend uint64
}

const FinalAuditWindow = 4

// Split logical lanes: two exact-head transitions and their verification, plus
// index read/decode. Rows cover page read/decode, observation read/hash,
// capture receipt plus ordinal, prefix, and witness publication/use.
const auditControlDebit = 12*(16<<10) + 2*(16<<10)
const auditRowDebit = 2*(64<<10) + 2*(64<<10) + 4*(16<<10) + 4*(4<<10) + 8*(2<<10)

func FinalAuditCharge(n int) uint64 {
	if n < 1 || n > FinalAuditWindow {
		return 0
	}
	return auditControlDebit + uint64(n)*auditRowDebit
}
func (v FinalRangeAudit) Valid(next int, stage string) bool {
	if next < 2 || next >= 512 || v.Remaining < 0 || v.Remaining > next || v.SourceDebit > 64<<20 {
		return false
	}
	checked := next - v.Remaining
	paid := uint64((checked+FinalAuditWindow-1)/FinalAuditWindow)*auditControlDebit + uint64(checked)*auditRowDebit
	if v.Remaining > 0 {
		if checked%FinalAuditWindow != 0 || !v.Link.Valid() || v.Link.Bytes > 4096 || !v.Expected.Ref.Valid() || v.Expected.Ref.Bytes > 16<<10 || !hashV2(v.Expected.Observation) || !hashV2(v.Expected.Members) || v.Expected.Used == 0 {
			return false
		}
		switch stage {
		case "VERIFY_READY":
		case "VERIFY_SPENT":
			paid += FinalAuditCharge(min(v.Remaining, FinalAuditWindow))
		default:
			return false
		}
	} else if v.Link != (publication.StoredObject{}) || v.Expected != (RangeCapture{}) || (stage != "NEXT" && stage != "SPENT") {
		return false
	}
	return v.Spend >= v.Supplement && paid == v.Spend-v.Supplement && (checked == 0 && v.Root == "" && v.SourceDebit == 0 || checked > 0 && hashV2(v.Root) && v.SourceDebit > 0)
}

// FinalDocumentCharge prices one exact-head update for a complete document
// reservation. Individual reads retain their own bounds.
func FinalDocumentCharge(work uint64) (uint64, bool) {
	if work == 0 || work > ^uint64(0)-auditControlDebit {
		return 0, false
	}
	return work + auditControlDebit, true
}
