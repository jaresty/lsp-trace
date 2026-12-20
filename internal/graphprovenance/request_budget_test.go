package graphprovenance

import (
	"context"
	"testing"

	"lsp-trace/internal/acquisition"
)

func TestOptionalRequestBudgetCapture(t *testing.T) {
	for _, budget := range []*int{nil, new(100001)} {
		r, root := coordinatorV2Fixture(t, func(q *acquisition.Request) { q.Limits.MaxRequests = budget })
		v2, err := CaptureV2(context.Background(), r, root)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = ValidateFor(v2, Family, "v2"); err != nil {
			t.Fatalf("v2 optional budget: %v", err)
		}
		v4, err := CaptureV4(r, unavailableDiagnostics())
		if err != nil {
			t.Fatal(err)
		}
		if _, err = ValidateFor(v4, Family, "v4"); err != nil {
			t.Fatalf("v4 optional budget: %v", err)
		}
	}
}
