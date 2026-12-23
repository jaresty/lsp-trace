package acquisition

import (
	"context"
	"testing"

	"lsp-trace/internal/lsp"
)

func TestNativeReplayUnattemptedStop(t *testing.T) {
	a, b := item("a", 0), item("b", 1)
	f := fixtureForEdge(a, b)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	legacy, n, err := AcquireNativeReplay(ctx, f, request(a, b), nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(f.calls) != 0 || len(n.input.Records) != len(legacy.Requests) || len(n.input.Records) == 0 {
		t.Fatal("unattempted observations changed")
	}
	for _, rec := range n.input.Records {
		if rec.Attempted || rec.Outcome != "BUDGET_BLOCKED" {
			t.Fatal("unattempted stop became attempted operation")
		}
	}
	cache, path := n.Interruptions()
	if len(cache) != 0 || path != nil {
		t.Fatal("unattempted stop fabricated cache/path facts")
	}
	nativeEquivalent(t, legacy, n)
}

func TestNativeReplaySiblingAllRanges(t *testing.T) {
	a, b := item("a", 0), item("b", 2)
	f := fixture()
	f.add(a)
	f.add(b)
	declaration := f.symbols[a.URI][1]
	declaration.Range.Start.Line = 1
	declaration.Range.End.Line = 4
	f.symbols[a.URI][1] = declaration
	f.symbols[a.URI] = []lsp.DocumentSymbol{{Name: "container", Kind: 5, Range: lsp.Range{End: lsp.Position{Line: 10}}, Children: f.symbols[a.URI]}}
	q := request(a)
	q.TopmostSiblings = true
	legacy, n, err := AcquireNativeReplay(context.Background(), &controlledNativeSupply{fakeClient: f, versions: []int64{1}, body: "supplied source"}, q, nil, controlledMetadata)
	if err != nil {
		t.Fatal(err)
	}
	nativeEquivalent(t, legacy, n)
	out, err := ReplayNative(n)
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Siblings) != 1 || out.Siblings[0].Declaration.Range != toRange(declaration.Range) || out.Siblings[0].Candidate.Range != toRange(b.Range) || out.Siblings[0].Declaration.Range == out.Siblings[0].Candidate.Range {
		t.Fatal("sibling declaration/prepared range drift")
	}
}
