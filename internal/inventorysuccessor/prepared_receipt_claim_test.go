package inventorysuccessor

import (
	"lsp-trace/internal/publication"
	"strings"
	"testing"
)

func TestPreparedPriorReceiptClaim(t *testing.T) {
	ref := publication.StoredObject{ID: strings.Repeat("a", 64), Bytes: 18105}
	prefix := publication.StoredObject{ID: strings.Repeat("b", 64), Bytes: 777}
	q := PreparedPeerHead{Next: 1, Spent: true, Prefix: prefix, LargePrior: &ref, Price: &RangeSpend{Looking: true, Reads: 2, Source: 1}, Debit: 2*LookupHeadControl + RangeServiceControl(0) + 3}
	if !q.Valid(2, 2) {
		t.Fatal("invalid lookup fixture")
	}
	want := RangeServiceControl(777) + 6884 + 1
	if next, _, ok := q.ServiceClaim(1, want-1); ok || next.Debit != 0 {
		t.Fatal("short receipt grant accepted")
	}
	next, charge, ok := q.ServiceClaim(1, want)
	if !ok || charge != want || next.Debit-q.Debit != want || next.Price.ReceiptExtra != 6884 || !next.Valid(2, 2) || !q.Price.Looking || q.Price.ReceiptExtra != 0 {
		t.Fatal("wrong service receipt delta")
	}
	if !next.PriorReceiptMatches(ref) {
		t.Fatal("bound receipt refused")
	}
	wrong := ref
	wrong.ID = prefix.ID
	if next.PriorReceiptMatches(wrong) {
		t.Fatal("substituted receipt accepted")
	}
	wrong = ref
	wrong.Bytes--
	if next.PriorReceiptMatches(wrong) {
		t.Fatal("changed length accepted")
	}
	if _, _, ok := next.ServiceClaim(1, want); ok {
		t.Fatal("spent service replayed")
	}
	next.LargePrior = nil
	if next.PriorReceiptMatches(ref) {
		t.Fatal("unbound large receipt accepted")
	}
}
