package programcpresentation

import (
	"context"
	"errors"
	"lsp-trace/internal/programctestfixture"
	"os"
	"testing"
)

func TestRequestValidationCancellation(t *testing.T) {
	mixed, err := os.ReadFile("../groupingv5/testdata/mixed-v5-numbers.json")
	if err != nil {
		t.Fatal(err)
	}
	for name, input := range map[string][]byte{"classic": programctestfixture.ValidV5(t), "mixed": mixed} {
		t.Run(name, func(t *testing.T) {
			r := Request{Input: input, Seed: 19, PageRankTopK: 2, HubTopK: 2}
			a, err := Handle(r)
			if err != nil {
				t.Fatal(err)
			}
			raw, err := JSON(a)
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithCancel(t.Context())
			cancel()
			if err := ValidateJSONContext(ctx, raw); !errors.Is(err, context.Canceled) {
				t.Fatal("JSON admission ignored cancellation", err)
			}
			if err := ValidateForRequest(ctx, raw, r); !errors.Is(err, context.Canceled) {
				t.Fatal("request replay ignored cancellation", err)
			}
			if err := ValidateForRequest(nil, raw, r); err == nil {
				t.Fatal("nil context accepted")
			}
		})
	}
}
