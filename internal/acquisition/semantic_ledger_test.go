package acquisition

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"testing"

	syntax "lsp-trace/internal/adr0011methodsyntax"
	"lsp-trace/internal/lsp"
)

func semanticEquivalent(t *testing.T, r Result, l SemanticLedger) {
	t.Helper()
	v, err := ReplaySemanticLedger(l)
	if err != nil {
		t.Fatal(err)
	}
	if !sameJSON(v.Graph, r.Graph) || !sameJSON(v.Targets, r.Targets) || !sameJSON(v.Definitions, r.Definitions) || !sameJSON(v.References, r.References) || !sameJSON(v.DefinitionGaps, r.DefinitionGaps) || !sameJSON(v.Omissions, r.Omissions) || !sameJSON(v.EdgeObservations, r.EdgeObservations) || v.Attempts != r.Usage.Requests || v.Nodes != r.Usage.Nodes || v.PrepareProbes != r.Usage.PrepareProbes || v.PathWork != r.Usage.PathWork || v.AcquisitionComplete != r.AcquisitionComplete {
		t.Fatal("semantic replay differs")
	}
}
func TestSemanticLedgerByteStops(t *testing.T) {
	for _, budget := range []int{0, 1, 100, 500, 2000, 10000} {
		t.Run(fmt.Sprint(budget), func(t *testing.T) {
			a, b := item("a", 0), item("b", 1)
			q := request(a, b)
			q.Limits.MaxEvidenceBytes = budget
			r, n, err := AcquireNativeReplay(context.Background(), fixtureForEdge(a, b), q, nil, nil)
			if err != nil {
				t.Fatal(err)
			}
			cache, path := n.Interruptions()
			l, err := CaptureSemanticLedger(ReplayInput{Request: q, Policy: r.Policy, Records: r.Requests, CacheStops: cache, PathStop: path}, nil, nil)
			if err != nil {
				t.Fatal(err)
			}
			semanticEquivalent(t, r, l)
			for i, o := range l.Observations {
				if o.Outcome == "BUDGET_BLOCKED" {
					changed := l
					changed.Observations = append([]SemanticObservation(nil), l.Observations...)
					changed.Observations[i].Attempted = true
					if _, err = ReplaySemanticLedger(changed); err == nil {
						t.Fatal("unattempted byte stop changed to attempt")
					}
					break
				}
			}
		})
	}
}
func TestSemanticLedgerOccurrenceInterruptions(t *testing.T) {
	t.Run("cache", func(t *testing.T) {
		a := item("a", 0)
		f := fixture()
		f.add(a)
		q := request(a)
		q.Mode = Incoming
		q.RequiredTargets = []Target{target("alias", a)}
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		f.hook = func(_ context.Context, key string) error {
			if key == "in:a" {
				cancel()
			}
			return nil
		}
		r, n, err := AcquireNativeReplay(ctx, f, q, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		cache, path := n.Interruptions()
		l, err := CaptureSemanticLedger(ReplayInput{Request: q, Policy: r.Policy, Records: r.Requests, CacheStops: cache, PathStop: path}, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		semanticEquivalent(t, r, l)
		if len(l.CacheStops) != 1 {
			t.Fatal("missing direct cache fact")
		}
		l.CacheStops[0].Visit++
		if _, err = ReplaySemanticLedger(l); err == nil {
			t.Fatal("moved cache interruption accepted")
		}
	})
	for _, stop := range []int{1, 3} {
		t.Run(fmt.Sprint(stop), func(t *testing.T) {
			a, b := item("a", 0), item("b", 1)
			q := request(a, b)
			q.RequiredTargets = append(q.RequiredTargets, target("alias", a))
			r := newRunner(context.Background(), fixtureForEdge(a, b), q)
			r.recording = &interruptionRecording{visits: map[string]int{}}
			if err := r.acquireEvidence(); err != nil {
				t.Fatal(err)
			}
			r.ctx = &prefixCancelContext{Context: context.Background(), stop: stop}
			if err := r.connect(); err != nil {
				t.Fatal(err)
			}
			l, err := CaptureSemanticLedger(ReplayInput{Request: q, Policy: r.result.Policy, Records: r.result.Requests, CacheStops: r.recording.cache, PathStop: r.recording.path}, nil, nil)
			if err != nil {
				t.Fatal(err)
			}
			semanticEquivalent(t, r.result, l)
			if l.PathStop == nil || l.PathStop.Work != r.result.Targets[1].Connection.Work {
				t.Fatal("lost path prefix")
			}
			changed := *l.PathStop
			changed.Work = -1
			l.PathStop = &changed
			if _, err = ReplaySemanticLedger(l); err == nil {
				t.Fatal("invalid path prefix accepted")
			}
		})
	}
}
func TestSemanticLedgerPrivateReplayScopeAndCompactOriginal(t *testing.T) {
	a := item("a", 0)
	f := fixture()
	f.add(a)
	client := &controlledNativeSupply{fakeClient: f, versions: []int64{0}, body: "source"}
	original, _ := json.Marshal(f.symbols[a.URI])
	original = append([]byte(" \n"), original...)
	calls := 0
	owner := func(_ RequestRecord, _ string, _ Supply, _ int) ([]byte, error) { calls++; return original, nil }
	f.hook = func(ctx context.Context, key string) error {
		if key == "symbols:"+a.URI {
			ScheduledSymbolOffer(ctx).Token = "token"
		}
		return nil
	}
	q := request(a)
	q.Root.Locator = Locator{URI: a.URI, Symbol: a.Name}
	q.frozenFolderOwner = true
	q.folderGroupWidth = 1
	scope, err := NewFrozenQueryDeclarationPrivateV2([]string{a.URI})
	if err != nil {
		t.Fatal(err)
	}
	q.frozenQueryDeclarationPrivateV2 = &scope
	r := newRunner(WithSymbolOriginal(context.Background(), owner), client, q)
	r.result.Policy = MixedRelationPolicy
	r.definitionProbe = emptyCountProbe
	if err = r.runSchedule(); err != nil {
		t.Fatal(err)
	}
	admit := func(rec RequestRecord, s Supply) (SupplyMetadata, error) {
		m, e := controlledMetadata(rec, s)
		m.Status = "LSP_SUPPLIED"
		m.NotificationMethod = "textDocument/didOpen"
		return m, e
	}
	l, err := CaptureSemanticLedger(ReplayInput{Request: q, Policy: r.result.Policy, Records: r.result.Requests}, admit, owner)
	if err != nil {
		t.Fatal(err)
	}
	if l.Intent.Request.frozenFolderOwner || l.Intent.Request.folderGroupWidth != 0 || l.Intent.Request.frozenQueryPrivate() || !l.Intent.ScopedPrepare || !reflect.DeepEqual(l.Intent.QueryScope, []string{a.URI}) {
		t.Fatal("live authority leaked into replay intent")
	}
	found := false
	for _, o := range l.Observations {
		if o.ProtocolKind == "LSP_DOCUMENT_SYMBOL_RESULT" {
			found = true
			if string(o.Protocol) != string(original) {
				t.Fatal("exact original lost")
			}
		}
	}
	if !found {
		t.Fatal("no compact original")
	}
	before := calls
	semanticEquivalent(t, r.result, l)
	if calls != before {
		t.Fatal("replay called original owner")
	}
	for _, o := range l.Observations {
		if o.Source != nil && (o.Source.Version == nil || *o.Source.Version != 0) {
			t.Fatal("present zero version became absent")
		}
	}
}

func TestSemanticLedgerMixedRangesAndGaps(t *testing.T) {
	a, b := item("a", 0), item("b", 2)
	f := fixtureForEdge(a, b)
	rows := f.symbols[a.URI]
	rows[0].Range.End.Line = 1
	rows[1].Range.Start.Line = 1
	rows[1].Range.End.Line = 4
	f.symbols[a.URI] = []lsp.DocumentSymbol{{Name: "container", Kind: 5, Range: lsp.Range{End: lsp.Position{Line: 10}}, Children: rows}}
	q := request(a, b)
	q.TopmostSiblings = true
	q.Root.UpDepth = 1
	q.Root.DownDepth = 1
	admit := func(rec RequestRecord, s Supply) (SupplyMetadata, error) {
		m, e := controlledMetadata(rec, s)
		m.Status = "LSP_SUPPLIED"
		m.NotificationMethod = "textDocument/didOpen"
		return m, e
	}
	probe := func(_ context.Context, _ AcquisitionContext, _ Supply, method string, _ lsp.Position, _, _ int) (DefinitionObservation, error) {
		rows := []lsp.Location{{URI: b.URI, Range: &b.SelectionRange}}
		if method == "textDocument/definition" {
			rows = append(rows, lsp.Location{URI: b.URI, Range: &lsp.Range{Start: lsp.Position{Line: 8}, End: lsp.Position{Line: 8, Character: 1}}})
		}
		raw, _ := json.Marshal(rows)
		parsed, failure := syntax.ParseRaw(method, raw, 1000)
		if failure != nil {
			t.Fatal(failure)
		}
		pair, _ := json.Marshal(struct{ ResultBase64 []byte }{raw})
		return DefinitionObservation{Pair: pair, Locations: parsed}, nil
	}
	r, n, err := AcquireNativeReplay(context.Background(), &controlledNativeSupply{fakeClient: f, versions: []int64{1, 2}, body: "body"}, q, probe, admit)
	if err != nil {
		t.Fatal(err)
	}
	cache, path := n.Interruptions()
	l, err := CaptureSemanticLedger(ReplayInput{Request: q, Policy: r.Policy, Records: r.Requests, CacheStops: cache, PathStop: path}, admit, nil)
	if err != nil {
		t.Fatal(err)
	}
	semanticEquivalent(t, r, l)
	if len(r.Graph.Edges) == 0 || len(r.Definitions) == 0 || len(r.References) == 0 || len(r.DefinitionGaps) == 0 || len(r.Graph.SiblingCandidates) == 0 {
		t.Fatalf("mixed fixture lacks typed evidence: calls=%d D=%d R=%d gaps=%d siblings=%d", len(r.Graph.Edges), len(r.Definitions), len(r.References), len(r.DefinitionGaps), len(r.Graph.SiblingCandidates))
	}
	v, err := ReplaySemanticLedger(l)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range v.Graph.SiblingCandidates {
		if s.Declaration.Range == s.Candidate.Range {
			t.Fatal("declaration/prepared range fixture collapsed")
		}
	}
}
