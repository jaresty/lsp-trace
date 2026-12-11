package inventorysuccessor

import (
	"context"
	pa "lsp-trace/internal/partitionaccounting"
	"testing"
	"time"
)

func TestFirstIntervalRejectsReuseAndMismatchedReceipt(t *testing.T) {
	p := firstInterval{URI: "file:///a.go", deadline: time.Now().Add(time.Minute)}
	ctx := context.Background()
	if _, _, e := p.claim(ctx, hashLabelV2("order"), 19); e != nil {
		t.Fatal(e)
	}
	if _, _, e := p.claim(ctx, hashLabelV2("other"), 19); e == nil {
		t.Fatal("admission replay")
	}
	c := pa.CandidateCoverage{}
	for i := 0; i < 19; i++ {
		r := pa.Candidate{URI: p.URI, Outcome: "NOT_QUERIED", Reason: "CANDIDATE_LIMIT"}
		if i < 16 {
			r.Outcome = "QUERIED_NOT_CONFIRMED"
			r.Reason = "NO_ITEM"
		}
		c.Rows = append(c.Rows, r)
	}
	if !p.checked(&c) {
		t.Fatal("missing checked prefix")
	}
	c.Rows[16].URI = "file:///different.go"
	if p.checked(&c) {
		t.Fatal("accepted different source locator")
	}
	c.Rows[16].URI = p.URI
	c.Rows[15].Reason = "REQUEST_FAILED"
	if p.checked(&c) {
		t.Fatal("accepted uncertain prefix")
	}
}
