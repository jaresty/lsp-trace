package acquisition

import (
	"context"
	"encoding/json"
	"fmt"
	syntax "lsp-trace/internal/adr0011methodsyntax"
	"lsp-trace/internal/lsp"
	"strings"
	"testing"
	"time"
)

func TestGroupedSymbolReusesScheduledSupply(t *testing.T) {
	f := &supplyClient{fakeClient: fixture()}
	items := make([]lsp.CallHierarchyItem, 100)
	for i := range items {
		items[i] = item(fmt.Sprintf("B%02d", i), uint32(i))
		if i == 99 {
			items[i].URI = "file:///other.go"
		}
		f.add(items[i])
	}
	q := request(items[0], items[1:]...)
	q.RequiredTargets[98].DownDepth = 0
	q.RequiredTargets[98].UpDepth = 0
	q.Limits.MaxRequests = new(1000)
	q.Limits.Timeout = 10 * time.Second
	q, err := q.WithFolderGroupsPrivate(16)
	if err != nil {
		t.Fatal(err)
	}
	q, err = q.WithFrozenQueryDeclarationPrivateV2(declarationPrivateV2(t, []string{items[0].URI, items[99].URI}))
	if err != nil {
		t.Fatal(err)
	}
	var seen []string
	var presented Supply
	f.hook = func(ctx context.Context, key string) error {
		if strings.HasPrefix(key, "symbols:") {
			seen = append(seen, ScheduledSupplyID(ctx))
			presented, _ = ScheduledSymbolSource(ctx)
		}
		return nil
	}
	r, err := AcquireFrozenFolderPrivate(context.Background(), f, q, func(_ context.Context, _ AcquisitionContext, _ Supply, method string, pos lsp.Position, _, _ int) (DefinitionObservation, error) {
		raw := []byte(`[]`)
		if method == "textDocument/references" && pos == items[0].SelectionRange.Start {
			raw, _ = json.Marshal([]lsp.Location{{URI: items[2].URI, Range: &items[2].SelectionRange}})
		}
		loc, bad := syntax.ParseRaw(method, raw, 1000)
		if bad != nil {
			t.Fatal(bad)
		}
		pair, e := json.Marshal(struct{ ResultBase64 []byte }{raw})
		return DefinitionObservation{Pair: pair, Locations: loc}, e
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Requests) < 402 {
		t.Fatalf("schedule too short: %d", len(r.Requests))
	}
	for i, method := range map[int]string{196: "source/prepareDocument", 198: "source/prepareDocument", 398: "textDocument/references", 399: "textDocument/documentSymbol", 400: "textDocument/prepareCallHierarchy"} {
		if rec := r.Requests[i]; rec.Method != method || rec.Outcome != "SUCCESS" {
			t.Fatalf("unexpected schedule at %s: %s %s", rec.ID, rec.Method, rec.Outcome)
		}
	}
	if len(seen) != 1 || seen[0] != r.Requests[196].ID {
		t.Fatalf("reused supply: got %q want %s", seen, r.Requests[196].ID)
	}
	var expected Supply
	if err := json.Unmarshal(r.Requests[196].Response, &expected); err != nil || len(expected.Observation) == 0 {
		t.Fatal("invalid supply oracle", err)
	}
	if presented.URI != expected.URI || string(presented.Observation) != string(expected.Observation) {
		t.Fatal("symbol observation differs from scheduled supply")
	}
}
