package acquisition

import (
	"context"
	"encoding/json"
	"reflect"
	"testing"

	syntax "lsp-trace/internal/adr0011methodsyntax"
	"lsp-trace/internal/lsp"
)

// This inventory deliberately names every field: adding a Result field requires
// deciding its authority, not merely accepting another reflected field count.
func TestReplayResultDependencyInventory(t *testing.T) {
	fields := map[string]string{
		"Request": "intent input", "Policy": "intent input", "Requests": "ordered observations input",
		"PathProjection": "derived policy constant", "Graph": "derived", "Targets": "derived; legacy adapter extracts cache/path stops only",
		"References": "derived", "Definitions": "derived", "DefinitionGaps": "derived", "Supplies": "derived occurrences",
		"EdgeObservations": "derived", "Omissions": "derived", "Usage": "derived", "AcquisitionComplete": "derived legacy accounting", "RequestCompletion": "derived after path accounting; never persisted",
	}
	typ := reflect.TypeFor[Result]()
	for i := 0; i < typ.NumField(); i++ {
		name := typ.Field(i).Name
		if fields[name] == "" {
			t.Errorf("unclassified Result field %s", name)
		}
		delete(fields, name)
	}
	if len(fields) != 0 {
		t.Fatalf("inventory contains removed fields: %v", fields)
	}
	input := reflect.TypeFor[ReplayInput]()
	allowed := map[string]reflect.Type{"Request": reflect.TypeFor[Request](), "Policy": reflect.TypeFor[string](), "Records": reflect.TypeFor[[]RequestRecord](), "CacheStops": reflect.TypeFor[[]CacheQueryStop](), "PathStop": reflect.TypeFor[*PathInterruption]()}
	for i := 0; i < input.NumField(); i++ {
		f := input.Field(i)
		if allowed[f.Name] != f.Type {
			t.Errorf("unclassified replay dependency %s: %s", f.Name, f.Type)
		}
		delete(allowed, f.Name)
	}
	if len(allowed) != 0 {
		t.Fatalf("missing explicit replay dependencies %v", allowed)
	}
	t.Log("ASSERT_REPLAY_FIELD_INVENTORY: pass")
}

func replayInputOf(r Result) ReplayInput {
	return ReplayInput{Request: r.Request, Policy: r.Policy, Records: r.Requests}
}
func replayChecked(t *testing.T, in ReplayInput) ReplayedAcquisition {
	t.Helper()
	before, _ := json.Marshal(in)
	out, err := ReplayRecords(in)
	if err != nil {
		t.Fatal(err)
	}
	after, _ := json.Marshal(in)
	if string(before) != string(after) {
		t.Fatal("replay mutated its inputs")
	}
	return out
}
func assertReplaySame(t *testing.T, want Result, out ReplayedAcquisition) {
	t.Helper()
	if !sameJSON(want, out.Result) || !reflect.DeepEqual(want.Graph.SiblingCandidates, out.Siblings) {
		t.Fatal("derived projections differ from acquired result")
	}
	if err := ValidateResult(out.Result); err != nil {
		t.Fatalf("derived result validation: %v", err)
	}
}

func TestReplayRecordsReportFree(t *testing.T) {
	a, b := item("a", 0), item("b", 1)
	for _, mode := range []Mode{Slice, Incoming} {
		t.Run(string(mode), func(t *testing.T) {
			q := request(a, b)
			q.Mode = mode
			r := run(t, fixtureForEdge(a, b), q)
			in := replayInputOf(r)
			out := replayChecked(t, in)
			assertReplaySame(t, r, out)
			if in.PathStop != nil || len(in.CacheStops) != 0 {
				t.Fatal("ordinary replay invented stops")
			}
			// Discard every report before using the transitional input extractor.
			stripped := Result{Request: r.Request, Policy: r.Policy, Requests: r.Requests}
			assertReplaySame(t, r, replayChecked(t, legacyReplayInput(stripped)))
		})
	}
	t.Log("ASSERT_REPLAY_REPORT_FREE: pass")
}

func TestReplayRecordsCacheStopCoordinates(t *testing.T) {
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
	r, err := Acquire(ctx, f, q)
	if err != nil {
		t.Fatal(err)
	}
	in := replayInputOf(r)
	in.CacheStops = []CacheQueryStop{{TargetID: "alias", Direction: IncomingDirection, Visit: 0, NodeID: node(a).ID, Reason: context.Canceled.Error()}}
	out := replayChecked(t, in)
	assertReplaySame(t, r, out)
	for _, rec := range in.Records {
		if !rec.Attempted || rec.Outcome == "BUDGET_BLOCKED" {
			t.Fatalf("fixture requires actual attempts without a request-record stop, got %s", rec.Outcome)
		}
	}
	if len(r.Requests) != 2 || !sameJSON(r.Requests, out.Result.Requests) || r.Targets[1].Incoming.Status != BudgetBlocked {
		t.Fatal("cache stop fabricated request or lost cancellation")
	}
	if !sameJSON(legacyReplayInput(r), in) {
		t.Fatal("legacy adapter lost explicit cache coordinate")
	}
	missing := in
	missing.CacheStops = nil
	ordinary := replayChecked(t, missing)
	if sameJSON(ordinary.Result.Targets, out.Result.Targets) || ordinary.Result.Targets[1].Incoming.Status != Failed {
		t.Fatal("missing cache declaration did not change result")
	}
	for _, name := range []string{"uncached-visit", "later-visit", "wrong-node", "duplicate", "wrong-reason"} {
		t.Run(name, func(t *testing.T) {
			moved := in
			moved.CacheStops = append([]CacheQueryStop(nil), in.CacheStops...)
			switch name {
			case "uncached-visit":
				moved.CacheStops[0].TargetID = "root"
			case "later-visit":
				moved.CacheStops[0].Visit++
			case "wrong-node":
				moved.CacheStops[0].NodeID = "other"
			case "duplicate":
				moved.CacheStops = append(moved.CacheStops, moved.CacheStops[0])
			case "wrong-reason":
				moved.CacheStops[0].Reason = "other"
			}
			if _, err := ReplayRecords(moved); err == nil {
				t.Fatal("invalid cache coordinate accepted")
			}
		})
	}
	t.Log("ASSERT_REPLAY_CACHE_COORDINATES: pass")
}

func TestReplayRecordsPathInterruption(t *testing.T) {
	a, b := item("a", 0), item("b", 1)
	q := request(a, b)
	q.RequiredTargets = append(q.RequiredTargets, target("alias", a))
	r := run(t, fixtureForEdge(a, b), q)
	in := replayInputOf(r)
	in.PathStop = &PathInterruption{TargetID: "b", Work: 1}
	stopped := replayChecked(t, in)
	if stopped.Result.Targets[1].Connection.Status != "INCOMPLETE" || stopped.Result.Targets[1].Connection.Work != 1 || stopped.Result.Targets[2].Connection.Reason != "CANCELLED" || stopped.Result.Targets[2].Connection.Work != 0 || stopped.Result.Usage.PathWork != 1 {
		t.Fatal("path cancellation prefix/work not sticky")
	}
	if !sameJSON(r.Requests, stopped.Result.Requests) || r.Usage.EvidenceBytes != stopped.Result.Usage.EvidenceBytes {
		t.Fatal("path stop changed operation observations/charges")
	}
	if err := ValidateResult(stopped.Result); err != nil {
		t.Fatal(err)
	}
	if !sameJSON(legacyReplayInput(stopped.Result), in) {
		t.Fatal("adapter must extract only first cancelled path prefix")
	}
	missing := in
	missing.PathStop = nil
	if sameJSON(replayChecked(t, missing).Result.Targets, stopped.Result.Targets) {
		t.Fatal("missing path prefix invisible")
	}
	changed := in
	changed.PathStop = &PathInterruption{TargetID: "b", Work: 0}
	zero := replayChecked(t, changed)
	if zero.Result.Usage.PathWork != 0 || sameJSON(zero.Result.Targets, stopped.Result.Targets) {
		t.Fatal("changed prefix work invisible")
	}
	for _, stop := range []*PathInterruption{{"b", -1}, {"b", r.Targets[1].Connection.Work}, {"unknown", 0}, {"root", 0}, {"b", q.Limits.MaxPathWork + 1}} {
		bad := in
		bad.PathStop = stop
		if _, err := ReplayRecords(bad); err == nil {
			t.Fatalf("invalid path prefix accepted: %+v", stop)
		}
	}
	moved := in
	moved.PathStop = &PathInterruption{TargetID: "alias", Work: 0}
	if sameJSON(replayChecked(t, moved).Result.Targets, stopped.Result.Targets) {
		t.Fatal("moved path prefix invisible")
	}
	t.Log("ASSERT_REPLAY_PATH_PREFIX: pass")
}

type equalReplaySupply struct{ *fakeClient }

func (s equalReplaySupply) PrepareDocument(_ context.Context, _ AcquisitionContext, l Locator) (Supply, error) {
	return Supply{URI: l.URI, Observation: json.RawMessage(`{"version":1}`)}, nil
}
func TestReplayRecordsRepeatedEqualSupply(t *testing.T) {
	a, b := item("a", 0), item("b", 1)
	r, err := Acquire(context.Background(), equalReplaySupply{fixtureForEdge(a, b)}, request(a, b))
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Supplies) != 2 || !sameJSON(r.Supplies[0], r.Supplies[1]) {
		t.Fatal("fixture must retain repeated equal supply observations")
	}
	out := replayChecked(t, replayInputOf(r))
	assertReplaySame(t, r, out)
	collapsed := r
	collapsed.Supplies = collapsed.Supplies[:1]
	if err := validateRecordReplay(collapsed); err == nil {
		t.Fatal("collapsed equal supply report accepted")
	}
	missing := replayInputOf(r)
	missing.Records = append([]RequestRecord(nil), r.Requests...)
	for i, rec := range missing.Records {
		if i > 0 && rec.Method == "source/prepareDocument" {
			missing.Records = append(missing.Records[:i], missing.Records[i+1:]...)
			break
		}
	}
	if _, err := ReplayRecords(missing); err == nil {
		t.Fatal("deleted equal supply observation accepted")
	}
	t.Log("ASSERT_REPLAY_SUPPLY_OCCURRENCES: pass")
}

func TestReplayRecordsSiblingDeclaration(t *testing.T) {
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
	r := run(t, f, q)
	out := replayChecked(t, replayInputOf(r))
	assertReplaySame(t, r, out)
	if len(out.Siblings) != 1 || out.Siblings[0].Declaration.Range != toRange(declaration.Range) || out.Siblings[0].Candidate.Range != toRange(b.Range) || out.Siblings[0].Declaration.Range == out.Siblings[0].Candidate.Range {
		t.Fatal("declaration collapsed into prepared range")
	}
	changed := replayInputOf(r)
	changed.Records = append([]RequestRecord(nil), r.Requests...)
	changedSymbol := false
	for i, rec := range changed.Records {
		if rec.Method != "textDocument/documentSymbol" {
			continue
		}
		var symbols []normalizedDocumentSymbol
		if err := json.Unmarshal(rec.Response, &symbols); err != nil {
			t.Fatal(err)
		}
		symbols[0].Children[1].Range = b.Range
		raw, err := json.Marshal(symbols)
		if err != nil || len(raw) != len(rec.Response) {
			t.Fatal("fixture substitution must preserve original byte charge", err)
		}
		changed.Records[i].Response = raw
		changedSymbol = true
	}
	altered := replayChecked(t, changed)
	if !changedSymbol || reflect.DeepEqual(altered.Siblings, out.Siblings) || altered.Siblings[0].Declaration.Range != toRange(b.Range) {
		t.Fatal("prepared-range substitution in actual symbol observation was invisible")
	}
	// V3 JSON intentionally drops Declaration; the separately returned siblings
	// must survive that lossy view and cannot be recovered from the prepared node.
	raw, _ := json.Marshal(r)
	var wire Result
	if err := json.Unmarshal(raw, &wire); err != nil {
		t.Fatal(err)
	}
	if reflect.DeepEqual(wire.Graph.SiblingCandidates, out.Siblings) {
		t.Fatal("fixture failed to expose V3 declaration omission")
	}
	again := replayChecked(t, replayInputOf(wire))
	if !reflect.DeepEqual(again.Siblings, out.Siblings) {
		t.Fatal("replay failed to recover exact declaration from observations")
	}
	t.Log("ASSERT_REPLAY_SIBLING_DECLARATION: pass")
}

func TestReplayRecordsMixedProjections(t *testing.T) {
	a, b, ghost := item("a", 0), item("b", 1), item("ghost", 3)
	f := fixtureForEdge(a, b)
	f.symbols[a.URI] = append(f.symbols[a.URI], lsp.DocumentSymbol{Name: ghost.Name, Kind: ghost.Kind, Range: ghost.Range, SelectionRange: ghost.SelectionRange})
	f.symbols[a.URI] = []lsp.DocumentSymbol{{Name: "container", Kind: 5, Range: lsp.Range{End: lsp.Position{Line: 10}}, Children: f.symbols[a.URI]}}
	q := request(a, b)
	q.RequiredTargets[0].DownDepth = 0
	q.TopmostSiblings = true
	r, err := AcquireMixed(context.Background(), equalReplaySupply{f}, q, func(_ context.Context, _ AcquisitionContext, _ Supply, method string, _ lsp.Position, _, _ int) (DefinitionObservation, error) {
		rows := []lsp.Location{{URI: a.URI, Range: &b.SelectionRange}, {URI: a.URI, Range: &b.SelectionRange}}
		if method == "textDocument/definition" {
			rows = append(rows, lsp.Location{URI: a.URI, Range: &ghost.SelectionRange})
		}
		raw, err := json.Marshal(rows)
		if err != nil {
			return DefinitionObservation{}, err
		}
		parsed, failure := syntax.ParseRaw(method, raw, len(raw)+1)
		if failure != nil {
			return DefinitionObservation{}, failure
		}
		pair, err := json.Marshal(struct{ ResultBase64 []byte }{raw})
		return DefinitionObservation{Pair: pair, Locations: parsed}, err
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Definitions) == 0 || len(r.References) == 0 || len(r.DefinitionGaps) == 0 || len(r.EdgeObservations) == 0 || len(r.Omissions) == 0 {
		t.Fatalf("mixed fixture lacks observations D=%d R=%d gap=%d CALLS=%d omissions=%d", len(r.Definitions), len(r.References), len(r.DefinitionGaps), len(r.EdgeObservations), len(r.Omissions))
	}
	assertReplaySame(t, r, replayChecked(t, replayInputOf(r)))
	t.Log("ASSERT_REPLAY_MIXED_PROJECTIONS: pass")
}
