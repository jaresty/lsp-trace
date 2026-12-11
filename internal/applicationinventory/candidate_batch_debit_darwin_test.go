package applicationinventory

import "testing"

func TestCandidateBatchAllowanceBoundary(t *testing.T) {
	for _, short := range []uint64{0, 1} {
		h := durableInventoryHead{Limit: 2*candidateControl - short, Used: candidateControl, Candidate: &candidateHead{Debit: candidateControl}}
		ok := debitCandidateBatch(&h)
		if ok != (short == 0) {
			t.Fatal("wrong admission", short)
		}
		want := uint64(candidateControl)
		if ok {
			want *= 2
		}
		if h.Used != want || h.Candidate.Debit != want {
			t.Fatal("reset or partial debit", h.Used, h.Candidate.Debit)
		}
	}
}
