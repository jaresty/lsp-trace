package acquisition

import (
	"context"
	"strings"
	"testing"
)

func TestResolutionSymbolCarriesScheduledSupply(t *testing.T) {
	a, b := item("a", 0), item("b", 1)
	f := &supplyClient{fakeClient: fixtureForEdge(a, b)}
	r := request(a, b)
	r.Root.Locator = Locator{URI: a.URI, Symbol: a.Name}
	r.RequiredTargets[0].Locator = Locator{URI: b.URI, Symbol: b.Name}
	var observed []string
	f.hook = func(ctx context.Context, key string) error {
		if strings.HasPrefix(key, "symbols:") {
			observed = append(observed, ScheduledSupplyID(ctx))
		}
		return nil
	}
	result, err := Acquire(context.Background(), f, r)
	if err != nil {
		t.Fatal(err)
	}
	var want []string
	for _, rec := range result.Requests {
		if rec.Method == "source/prepareDocument" {
			want = append(want, rec.ID)
		}
	}
	if len(want) != 2 || want[0] == want[1] || len(observed) != 2 {
		t.Fatalf("unexpected schedule: supplies=%v symbols=%v", want, observed)
	}
	for i := range want {
		if observed[i] != want[i] {
			t.Fatalf("wrong scheduled supply for symbol %d: got %q want %q", i, observed[i], want[i])
		}
	}
}
