package inventorysuccessor

import (
	"lsp-trace/internal/publication"
	"strings"
	"testing"
)

func TestFinalDocumentCharge(t *testing.T) {
	const work = 64068895 // Measured detached read cost of a 100-candidate partition.
	if _, ok := PreparedPageCharge(work); ok {
		t.Fatal("individual read limit lost")
	}
	if q, ok := FinalDocumentCharge(work); !ok || q != work+auditControlDebit {
		t.Fatal("aggregate was not priced as one transition", q, ok)
	}
	for _, n := range []uint64{0, ^uint64(0) - auditControlDebit + 1, ^uint64(0)} {
		if _, ok := FinalDocumentCharge(n); ok {
			t.Fatal("invalid document reservation", n)
		}
	}
}

func TestFinalAuditPaidWindow(t *testing.T) {
	id := strings.Repeat("a", 64)
	ref := publication.StoredObject{ID: id, Bytes: 512}
	hash := "sha256:" + id
	receipt := RangeCapture{Ref: ref, Observation: hash, Members: hash, Used: 32768}
	const total = 37
	v := FinalRangeAudit{Remaining: total, Link: ref, Expected: receipt}
	for v.Remaining > 0 {
		n := min(v.Remaining, FinalAuditWindow)
		if !v.Valid(total, "VERIFY_READY") || v.Valid(total, "NEXT") {
			t.Fatal("wrong readiness", v)
		}
		v.Spend += FinalAuditCharge(n) - 1
		if v.Valid(total, "VERIFY_SPENT") {
			t.Fatal("one byte short", v)
		}
		v.Spend++
		if !v.Valid(total, "VERIFY_SPENT") || v.Valid(total, "VERIFY_READY") {
			t.Fatal("wrong spent witness", v)
		}
		v.Remaining -= n
		v.SourceDebit += uint64(n) * 4
		v.Root = hash
	}
	v.Link = publication.StoredObject{}
	v.Expected = RangeCapture{}
	if v.Spend != 15630336 || !v.Valid(total, "NEXT") || v.Valid(total, "VERIFY_READY") || !v.Valid(total, "SPENT") {
		t.Fatal("wrong terminal witness", v)
	}
	v.Expected = receipt
	if v.Valid(total, "NEXT") {
		t.Fatal("nonempty terminal predecessor")
	}
	if FinalAuditCharge(0) != 0 || FinalAuditCharge(FinalAuditWindow+1) != 0 {
		t.Fatal("out of window")
	}
}
