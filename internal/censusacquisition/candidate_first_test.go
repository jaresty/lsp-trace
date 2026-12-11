package censusacquisition

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"testing"

	"lsp-trace/internal/census"
	"lsp-trace/internal/lsp"
)

type candidateTestSupplier struct {
	fakeSupplier
	digest [32]byte
}

func (s *candidateTestSupplier) SuppliedDigest(string) ([32]byte, bool) { return s.digest, true }

func TestClaimedCandidatePrepare(t *testing.T) {
	root := t.TempDir()
	file := testSource(root, "a.go")
	var symbols []lsp.DocumentSymbol
	var positions []lsp.Position
	for i := 0; i < 19; i++ {
		v := sym(fmt.Sprintf("F%d", i), 12, uint32(i+1), 0)
		symbols = append(symbols, v)
		positions = append(positions, v.SelectionRange.Start)
	}
	supplier := &candidateTestSupplier{}
	var frozen string
	run := func(start, end int, deny bool) {
		t.Helper()
		client := &fakeDiscoveryClient{documentSupported: true, callSupported: true, symbols: map[string][]lsp.DocumentSymbol{file.URI: symbols}, prepare: map[lsp.Position][]lsp.CallHierarchyItem{positions[18]: {item("F18", file.URI, 12, 19, 0)}}}
		mismatch := errors.New("binding mismatch")
		claims := 0
		d, e := (DiscoveryAdapter{Workspace: root, Files: StaticFiles{file}, Supplier: supplier, Client: client, Limits: DiscoveryLimits{MaxPrepareCandidates: 16}, ClaimCandidates: func(_ context.Context, set string, count int) (int, int, error) {
			claims++
			if count != 19 {
				t.Fatal(count)
			}
			if frozen == "" {
				frozen = set
			}
			if frozen != set {
				return 0, 0, mismatch
			}
			return start, end, nil
		}}).Discover(context.Background(), SessionIdentity{"ready", 2})
		if claims != 1 {
			t.Fatal(claims)
		}
		if deny {
			if !errors.Is(e, mismatch) || len(client.prepareRequests) != 0 {
				t.Fatal(e, client.prepareRequests)
			}
			return
		}
		if e != nil || !slices.Equal(client.prepareRequests, positions[start:end]) {
			t.Fatal(e, client.prepareRequests)
		}
		for i, r := range d.EnumerationSymbols {
			switch {
			case i < start || i >= end:
				if r.PrepareOutcome != "NOT_QUERIED" {
					t.Fatal(r)
				}
			case i == 18:
				if r.PrepareOutcome != "CONFIRMED" || len(d.Targets) != 1 {
					t.Fatal(r, d.Targets)
				}
			default:
				if r.PrepareReason != "NO_ITEM" {
					t.Fatal(r)
				}
			}
		}
	}
	run(0, 16, false)
	slices.Reverse(symbols)
	run(16, 19, false)
	supplier.digest[0]++
	run(16, 19, true)
	supplier.digest[0]--
	symbols[0].Name = "changed"
	run(16, 19, true)
}

func TestSuccessorShortenedListNeverPreparesPrefix(t *testing.T) {
	root := t.TempDir()
	f := testSource(root, "a.go")
	client := &fakeDiscoveryClient{documentSupported: true, callSupported: true, symbols: map[string][]lsp.DocumentSymbol{f.URI: {sym("A", 12, 1, 0)}}}
	denied := errors.New("changed count")
	_, err := (DiscoveryAdapter{Workspace: root, Files: StaticFiles{f}, Supplier: &candidateTestSupplier{}, Client: client, Limits: DiscoveryLimits{MaxPrepareCandidates: 16}, RequireBoundInterval: true, OverflowURI: f.URI, ClaimOverflow: func(_ context.Context, _ string, count int) (int, int, error) {
		if count != 1 {
			t.Fatal(count)
		}
		return 0, 0, denied
	}}).Discover(context.Background(), SessionIdentity{"ready", 2})
	if !errors.Is(err, denied) || len(client.prepareRequests) != 0 {
		t.Fatal(err, client.prepareRequests)
	}
}

func TestCandidateFirstNoBackfill(t *testing.T) {
	root := t.TempDir()
	f := testSource(root, "a.go")
	g := testSource(root, "b.go")
	a, b, c := sym("A", 12, 1, 0), sym("B", 12, 2, 0), sym("C", 12, 3, 0)
	for _, tc := range []struct {
		name              string
		limit, maxSymbols int
		supported         bool
		calls             int
		lastReason        string
	}{
		{"quota", 2, 0, true, 2, "CANDIDATE_LIMIT"}, {"legacy", 0, 0, true, 3, ""}, {"symbol limit first", 2, 2, true, 2, "SYMBOL_LIMIT"}, {"unsupported", 2, 0, false, 0, "UNSUPPORTED"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := &fakeDiscoveryClient{documentSupported: true, callSupported: tc.supported, symbols: map[string][]lsp.DocumentSymbol{f.URI: {b, a}, g.URI: {c}}, prepare: map[lsp.Position][]lsp.CallHierarchyItem{b.SelectionRange.Start: {item("B", f.URI, 12, 2, 0)}, c.SelectionRange.Start: {item("C", g.URI, 12, 3, 0)}}}
			d, err := (DiscoveryAdapter{Workspace: root, Files: StaticFiles{g, f}, Supplier: &fakeSupplier{}, Client: client, Limits: DiscoveryLimits{MaxPrepareCandidates: tc.limit, MaxSymbols: tc.maxSymbols}}).Discover(context.Background(), SessionIdentity{"ready", 2})
			if err != nil {
				t.Fatal(err)
			}
			positions := []lsp.Position{a.SelectionRange.Start, b.SelectionRange.Start, c.SelectionRange.Start}
			if len(client.prepareRequests) != tc.calls || tc.calls > 0 && !reflect.DeepEqual(client.prepareRequests, positions[:tc.calls]) {
				t.Fatalf("calls: %v", client.prepareRequests)
			}
			rows := d.EnumerationSymbols
			if len(rows) != 3 || rows[2].PrepareReason != tc.lastReason {
				t.Fatalf("rows: %+v", rows)
			}
			if tc.name == "quota" {
				if !d.Complete || len(d.Targets) != 1 || d.Targets[0].CensusOrdinal != rows[1].Ordinal || d.Targets[0].SymbolIdentity != d.SymbolLedger.Entries[1].Identity || rows[0].PrepareOutcome != "QUERIED_NOT_CONFIRMED" || rows[0].PrepareReason != "NO_ITEM" || rows[1].PrepareOutcome != "CONFIRMED" || rows[2].PrepareOutcome != "NOT_QUERIED" || rows[2].Disposition != census.SymbolOmitted || rows[2].SelectionRange != c.SelectionRange || rows[2].FileOrdinal != 1 {
					t.Fatalf("discovery: %+v", d)
				}
			}
		})
	}
}
