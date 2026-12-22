package groupingv5_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"flag"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	ac "lsp-trace/internal/acquisition"
	syntax "lsp-trace/internal/adr0011methodsyntax"
	gp "lsp-trace/internal/graphprovenance"
	v5 "lsp-trace/internal/groupingv5"
	"lsp-trace/internal/lsp"
	"lsp-trace/internal/manageddiagnostic"
	"lsp-trace/internal/programc"
	pp "lsp-trace/internal/programcpresentation"
	sg "lsp-trace/internal/structuralgrouping"
	wa "lsp-trace/internal/workspaceacquisition"
	"lsp-trace/sessionruntime"
)

type mixedGroupingFixture struct {
	raw    []byte
	result ac.Result
	facts  sg.GroupingFacts
}

func acquireMixedGroupingFixture(t *testing.T, changeSupply ...func(*ac.Supply)) mixedGroupingFixture {
	t.Helper()
	ctx := context.Background()
	// Entirely controlled supply: no file or provider acquisition is performed.
	dir := "/qualification/mixed-grouping"
	content := []byte("func A() {}\n\nfunc B() {}\n")
	path := filepath.Join(dir, "a.go")
	uri := (&url.URL{Scheme: "file", Path: path}).String()
	item := func(name, uri string, line uint32) lsp.CallHierarchyItem {
		var data json.RawMessage
		if *updateMixedNumberFixture {
			data = json.RawMessage(`{"exact":9007199254740993,"maximum":18446744073709551615}`)
		}
		return lsp.CallHierarchyItem{Data: data, Name: name, URI: uri, Kind: 12, Range: lsp.Range{Start: lsp.Position{Line: line}, End: lsp.Position{Line: line, Character: 11}}, SelectionRange: lsp.Range{Start: lsp.Position{Line: line, Character: 5}, End: lsp.Position{Line: line, Character: 6}}}
	}
	a, b := item("A", uri, 0), item("B", uri, 2)
	external := item("External", "file:///not-supplied.go", 0)
	raw := func(v any) []byte {
		r, e := json.Marshal(v)
		if e != nil {
			t.Fatal(e)
		}
		return r
	}
	// Record the actual result tokens separately from the carrier's D/R wrapper.
	tokens := map[string][]byte{}
	key := func(method string, params []byte) string { return method + ":" + string(params) }
	wire := ac.NewWireClient(func(_ context.Context, w ac.WireRequest) (json.RawMessage, error) {
		var result []byte
		switch w.Method {
		case "textDocument/prepareCallHierarchy":
			var p lsp.PrepareCallHierarchyParams
			if e := json.Unmarshal(w.Params, &p); e != nil {
				return nil, e
			}
			items := []lsp.CallHierarchyItem{}
			for _, n := range []lsp.CallHierarchyItem{a, b} {
				if p.TextDocument.URI == uri && p.Position == n.SelectionRange.Start {
					items = append(items, n)
				}
			}
			result = raw(items)
		case "textDocument/documentSymbol":
			result = raw([]lsp.DocumentSymbol{{Name: a.Name, Kind: a.Kind, Range: a.Range, SelectionRange: a.SelectionRange}, {Name: b.Name, Kind: b.Kind, Range: b.Range, SelectionRange: b.SelectionRange}})
		case "callHierarchy/outgoingCalls":
			var p struct {
				Item lsp.CallHierarchyItem `json:"item"`
			}
			if err := json.Unmarshal(w.Params, &p); err != nil {
				return nil, err
			}
			calls := []lsp.CallHierarchyOutgoingCall{}
			if p.Item.Name == "A" {
				calls = append(calls, lsp.CallHierarchyOutgoingCall{To: b, FromRanges: []lsp.Range{a.SelectionRange, a.SelectionRange, a.SelectionRange}}, lsp.CallHierarchyOutgoingCall{To: external, FromRanges: []lsp.Range{a.SelectionRange}})
			}
			result = raw(calls)
		case "callHierarchy/incomingCalls":
			var p struct {
				Item lsp.CallHierarchyItem `json:"item"`
			}
			if err := json.Unmarshal(w.Params, &p); err != nil {
				return nil, err
			}
			if p.Item.Name == "B" {
				return nil, fmt.Errorf("-32601 unavailable")
			}
			result = []byte(`[]`)
		default:
			result = []byte(`[]`)
		}
		tokens[key(w.Method, w.Params)] = bytes.Clone(result)
		return result, nil
	})
	client := ac.WithDocumentSupply(wire, func(_ context.Context, c ac.AcquisitionContext, l ac.Locator) (ac.Supply, error) {
		if l.URI != uri {
			return ac.Supply{}, fmt.Errorf("DOCUMENT_SUPPLY_UNAVAILABLE")
		}
		params := raw(map[string]any{"textDocument": map[string]any{"uri": l.URI, "version": 7}, "contentChanges": []any{map[string]any{"text": string(content)}}})
		observation := raw(sessionruntime.DocumentSupply{Classification: "LSP_SUPPLIED", SessionID: c.SessionID, Generation: c.Generation, URI: l.URI, DocumentVersion: 7, Method: "textDocument/didChange", Content: content, Params: params})
		supply := ac.Supply{URI: l.URI, LanguageID: "go", Observation: observation}
		for _, change := range changeSupply {
			change(&supply)
		}
		return supply, nil
	})
	line, char := uint32(0), uint32(5)
	bl := uint32(2)
	q := ac.Request{Mode: ac.Slice, Context: ac.AcquisitionContext{ID: "mixed-grouping", SessionID: "controlled", Generation: 3, PositionEncoding: "utf-16"}, Root: ac.Target{ID: "root", Locator: ac.Locator{URI: uri, Line: &line, Character: &char}, DownDepth: 1, UpDepth: 1}, RequiredTargets: []ac.Target{{ID: "b", Locator: ac.Locator{URI: uri, Line: &bl, Character: &char}, DownDepth: 1, UpDepth: 1}}, Limits: ac.Limits{MaxNodes: 100, MaxRequests: new(100), MaxEvidenceBytes: 1 << 20, MaxPathWork: 1000, Timeout: 10 * time.Second, RequestTimeout: time.Second, MaxResponseBytes: 1 << 20, MaxMessages: 64}}
	r, err := ac.AcquireMixed(ctx, client, q, func(_ context.Context, _ ac.AcquisitionContext, _ ac.Supply, method string, pos lsp.Position, _, _ int) (ac.DefinitionObservation, error) {
		rows := []lsp.Location{}
		if method == "textDocument/definition" && pos.Line == 0 || method == "textDocument/references" && pos.Line == 2 {
			rows = []lsp.Location{{URI: uri, Range: &b.SelectionRange}, {URI: uri, Range: &a.SelectionRange}, {URI: uri, Range: &lsp.Range{Start: lsp.Position{Line: 8}, End: lsp.Position{Line: 8, Character: 1}}}}
		}
		result := raw(rows)
		params := raw(lsp.PrepareCallHierarchyParams{TextDocument: lsp.TextDocumentIdentifier{URI: uri}, Position: pos})
		if method == "textDocument/references" {
			params = raw(struct {
				lsp.PrepareCallHierarchyParams
				Context struct {
					IncludeDeclaration bool `json:"includeDeclaration"`
				} `json:"context"`
			}{PrepareCallHierarchyParams: lsp.PrepareCallHierarchyParams{TextDocument: lsp.TextDocumentIdentifier{URI: uri}, Position: pos}})
		}
		tokens[key(method, params)] = result
		parsed, e := syntax.ParseRaw(method, result, 1000)
		if e != nil {
			return ac.DefinitionObservation{}, e
		}
		return ac.DefinitionObservation{Pair: raw(struct{ ResultBase64 []byte }{result}), Locations: parsed}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	carrier, err := gp.CaptureV2(ctx, r, dir)
	if err != nil {
		t.Fatal(err)
	}
	envelope, err := gp.CaptureMixedV5(carrier, q.Context.SessionID, q.Context.Generation, manageddiagnostic.QueryResult{Status: manageddiagnostic.QueryUnavailable, Records: []manageddiagnostic.Record{}}, nil, gp.V5Enrichment{ServerCommand: "controlled"})
	if err != nil {
		t.Fatal(err)
	}
	ns := wa.Namespace{SessionID: "controlled", Generation: 3, PositionEncoding: "utf-16", CollectionEpoch: "mixed-grouping"}
	source := wa.SourceIdentity{URI: uri, LanguageID: "go", Version: 7, ContentSHA256: sg.Digest(content)}
	facts := sg.GroupingFacts{Namespace: ns, Results: []sg.GroupingProjection{{Request: r.Request, Targets: r.Targets, Graph: r.Graph, Definitions: r.Definitions, References: r.References}}}
	var supplyID string
	bindings := map[string]string{}
	for i, rec := range r.Requests {
		response := tokens[key(rec.Method, rec.Params)]
		if rec.Method == "source/prepareDocument" {
			if rec.Outcome == "SUCCESS" {
				supplyID = rec.ID
				bindings[uri] = rec.ID
				facts.Sources = append(facts.Sources, sg.SourceObservation{ID: rec.ID, Namespace: ns, Identity: source, Encoding: ns.PositionEncoding, RevisionKind: "DOCUMENT_VERSION", VersionPresence: "OBSERVED"})
			}
			response = rec.Response
		}
		if rec.Outcome != "SUCCESS" {
			response = rec.Response
		}
		querySource := source
		if bytes.Contains(rec.Params, []byte(external.URI)) {
			querySource = wa.SourceIdentity{}
		}
		snapshot := map[string]string{}
		for k, v := range bindings {
			snapshot[k] = v
		}
		sourceRef := bindings[querySource.URI]
		facts.Executions = append(facts.Executions, sg.GroupingExecution{ID: rec.ID, Query: wa.QueryIdentity{Namespace: ns, Source: querySource, Method: rec.Method, Params: rec.Params}, Outcome: rec.Outcome, Payload: &sg.GroupingPayload{Params: rec.Params, Result: response}, Order: int64(i), SourceID: sourceRef, Sources: snapshot})
		if rec.Method == "textDocument/definition" || rec.Method == "textDocument/references" {
			u := sg.GroupingUse{ExecutionID: rec.ID, NodeID: rec.NodeID}
			if querySource.URI != "" {
				u.Dependencies = []ac.OperationDependency{{ExecutionID: supplyID, Method: "source/prepareDocument", Ordinal: -1}}
			}
			facts.Uses = append(facts.Uses, u)
		}
	}
	return mixedGroupingFixture{envelope, r, facts}
}

var updateMixedNumberFixture = flag.Bool("update-mixed-v5-number-fixture", false, "regenerate controlled numeric-token V5 delivery fixture")

func TestMixedNumericDeliveryFixture(t *testing.T) {
	path := "testdata/mixed-v5-numbers.json"
	if *updateMixedNumberFixture {
		f := acquireMixedGroupingFixture(t)
		if err := os.WriteFile(path, f.raw, 0644); err != nil {
			t.Fatal(err)
		}
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := v5.ProjectMixedV5GroupingInput(t.Context(), raw); err != nil {
		t.Fatal(err)
	}
	var e gp.EvidenceV5
	json.Unmarshal(raw, &e)
	var carrier gp.EvidenceV2
	json.Unmarshal(e.MixedAcquisition.Bytes, &carrier)
	seen := false
	for _, r := range carrier.Acquisition.Requests {
		if bytes.Contains(r.Params, []byte(`9007199254740993`)) && bytes.Contains(r.Params, []byte(`18446744073709551615`)) {
			seen = true
		}
	}
	if !seen {
		t.Fatal("numeric-token fixture lost exact retained parameters")
	}
}

var updateMixedFixture = flag.Bool("update-mixed-v5-fixture", false, "regenerate controlled V5 delivery fixture")

func TestMixedDeliveryFixture(t *testing.T) {
	path := "testdata/mixed-v5.json"
	if *updateMixedFixture {
		f := acquireMixedGroupingFixture(t)
		if err := os.MkdirAll("testdata", 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, f.raw, 0644); err != nil {
			t.Fatal(err)
		}
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := v5.ProjectMixedV5GroupingInput(t.Context(), raw); err != nil {
		t.Fatal(err)
	}
}

func TestMixedV5GroupingCorrespondence(t *testing.T) {
	f := acquireMixedGroupingFixture(t)
	ctx := context.Background()
	got, err := v5.ProjectMixedV5GroupingInput(ctx, f.raw)
	if err != nil {
		t.Fatal(err)
	}
	adapted, err := v5.Facts(f.result)
	if err != nil {
		t.Fatal(err)
	}
	if len(adapted.Executions) != len(f.result.Requests) || !reflect.DeepEqual(adapted.Uses, f.facts.Uses) || !reflect.DeepEqual(adapted.Sources, f.facts.Sources) {
		t.Fatal("request/source/dependency correspondence changed")
	}
	for i, e := range adapted.Executions {
		if e.ID != f.result.Requests[i].ID || e.Order != int64(i) || !reflect.DeepEqual(e.Query, f.facts.Executions[i].Query) || e.Outcome != f.facts.Executions[i].Outcome {
			t.Fatalf("request ordering/source changed at %d", i)
		}
	}
	want, err := sg.ProjectGroupingFactsV2(ctx, f.facts)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got.Input, want) {
		t.Fatal("adapter differs from directly recorded facts")
	}
	if !bytes.Equal(got.Envelope, f.raw) || got.EnvelopeSHA256 != sg.Digest(f.raw) {
		t.Fatal("original envelope changed")
	}
	var envelope gp.EvidenceV5
	if err := json.Unmarshal(f.raw, &envelope); err != nil {
		t.Fatal(err)
	}
	if got.AcquisitionSHA256 != envelope.MixedAcquisition.SHA256 {
		t.Fatal("carrier digest changed")
	}
	if len(got.Correspondence) != 2 {
		t.Fatalf("correspondence=%+v", got.Correspondence)
	}
	for i, n := range got.Input.Nodes {
		if got.Correspondence[i] != (v5.MixedV5EndpointCorrespondence{f.facts.Namespace, n.ID, n.Node.ID}) || n.Source.Version != 7 {
			t.Fatal("endpoint correspondence/source version lost")
		}
	}
	included, identity, unresolved := 0, 0, 0
	kinds := map[string]int{}
	for _, d := range got.Input.Dispositions {
		switch d.Disposition {
		case "INCLUDED_UNIT":
			included++
			kinds[d.Kind]++
		case sg.MixedIdentityOnlyDisposition:
			identity++
		case "ENDPOINT_UNRESOLVED":
			unresolved++
		}
	}
	if included != 5 || identity != 2 || unresolved != 3 || kinds["CALLS"] != 3 || kinds["RESOLVES_TO_DEFINITION"] != 1 || kinds["REFERENCES_SYMBOL"] != 1 {
		t.Fatalf("dispositions included=%d identity=%d unresolved=%d kinds=%v", included, identity, unresolved, kinds)
	}
	if got.Input.Occurrences.Mass != (sg.MixedMass{CallEntries: 2, CallSites: 4, Definitions: 3, References: 3}) {
		t.Fatalf("mass=%+v", got.Input.Occurrences.Mass)
	}
	empty, unavailable := false, false
	for _, f := range got.Input.Occurrences.Facets {
		empty = empty || f.State == "OBSERVED_EMPTY"
		unavailable = unavailable || f.State == "UNAVAILABLE"
	}
	if !empty || !unavailable {
		t.Fatal("empty/unavailable facets collapsed")
	}
	math, err := partition(ctx, got.Input)
	if err != nil {
		t.Fatal(err)
	}
	direct, err := partition(ctx, want)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(math, direct) || len(math.Pairs) != 1 || math.Pairs[0].Numerator != "5" || math.Pairs[0].Denominator != "1" {
		t.Fatalf("pairs=%+v", math.Pairs)
	}
	// One retained request remains one occurrence set despite repeated use.
	f.facts.Uses = append(f.facts.Uses, f.facts.Uses...)
	reused, err := sg.ProjectGroupingFactsV2(ctx, f.facts)
	if err != nil || !reflect.DeepEqual(want, reused) {
		t.Fatal("reuse duplicated weight", err)
	}
	f.raw[0] = ' '
	if got.Envelope[0] != '{' {
		t.Fatal("returned envelope aliases caller bytes")
	}
	t.Logf("included=%d identity=%d unresolved=%d pairs=%+v", included, identity, unresolved, math.Pairs)
}

func TestMixedV5GroupingPartialIdentity(t *testing.T) {
	for _, mode := range []string{"missing-language", "partial-language", "changing-version"} {
		t.Run(mode, func(t *testing.T) {
			count := 0
			f := acquireMixedGroupingFixture(t, func(s *ac.Supply) {
				count++
				if mode == "missing-language" || mode == "partial-language" && count == 1 {
					s.LanguageID = ""
					return
				}
				if count < 2 || mode == "partial-language" {
					return
				}
				var observed sessionruntime.DocumentSupply
				if err := json.Unmarshal(s.Observation, &observed); err != nil {
					t.Fatal(err)
				}
				observed.DocumentVersion = 8
				var params map[string]any
				if err := json.Unmarshal(observed.Params, &params); err != nil {
					t.Fatal(err)
				}
				params["textDocument"].(map[string]any)["version"] = 8
				var err error
				observed.Params, err = json.Marshal(params)
				if err != nil {
					t.Fatal(err)
				}
				s.Observation, err = json.Marshal(observed)
				if err != nil {
					t.Fatal(err)
				}
			})
			if _, err := gp.ValidateFor(f.raw, gp.Family, "v5"); err != nil {
				t.Fatalf("counterexample must be admitted mixed V5: %v", err)
			}
			if mode == "changing-version" && count < 2 {
				t.Fatal("fixture did not observe two supplies")
			}

			got, err := v5.ProjectMixedV5GroupingInput(context.Background(), f.raw)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(got.Envelope, f.raw) || got.Input.Occurrences.Mass != (sg.MixedMass{CallEntries: 2, CallSites: 4, Definitions: 3, References: 3}) {
				t.Fatal("partial identity lost raw evidence")
			}
			if mode == "missing-language" {
				if len(got.Input.Nodes) != 0 || len(got.Input.SourceObservations) == 0 {
					t.Fatal("missing language invented or discarded")
				}
				for _, s := range got.Input.SourceObservations {
					if s.Identity.LanguageID != "" || len(s.Missing) == 0 {
						t.Fatal("missing language not explicit")
					}
				}
			} else if mode == "partial-language" {
				missing, complete := 0, 0
				for _, s := range got.Input.SourceObservations {
					if s.Complete() {
						complete++
					} else {
						missing++
					}
				}
				included := 0
				for _, d := range got.Input.Dispositions {
					if d.Disposition == "INCLUDED_UNIT" {
						included++
					}
				}
				if missing != 1 || complete == 0 || included == 0 {
					t.Fatal("partial missing identity discarded other valid observations")
				}
			} else {
				revisions := map[string]map[int64]bool{}
				for _, n := range got.Input.Nodes {
					if revisions[n.Node.ID] == nil {
						revisions[n.Node.ID] = map[int64]bool{}
					}
					revisions[n.Node.ID][n.Source.Version] = true
				}
				found := false
				for _, v := range revisions {
					found = found || v[7] && v[8]
				}
				if !found {
					t.Fatal("identical native IDs collapsed across revisions")
				}
			}
		})
	}
}

func TestMixedV5GroupingRevalidation(t *testing.T) {
	f := acquireMixedGroupingFixture(t)
	for _, tc := range []struct {
		name   string
		mutate func(map[string]any)
	}{
		{"carrier-digest", func(e map[string]any) {
			e["mixed_acquisition"].(map[string]any)["sha256"] = "sha256:" + strings.Repeat("0", 64)
		}},
		{"profile", func(e map[string]any) { delete(e, "mixed_profile") }},
		{"both-profile-fields-stripped", func(e map[string]any) { delete(e, "mixed_profile"); delete(e, "mixed_acquisition") }},
		{"source-projection", func(e map[string]any) { e["workspace_uri"] = "file:///elsewhere" }},
		{"carrier-bytes", func(e map[string]any) { e["mixed_acquisition"].(map[string]any)["bytes"] = []byte(`{}`) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var e map[string]any
			if err := json.Unmarshal(f.raw, &e); err != nil {
				t.Fatal(err)
			}
			tc.mutate(e)
			raw, err := json.Marshal(e)
			if err != nil {
				t.Fatal(err)
			}
			if _, err = v5.ProjectMixedV5GroupingInput(context.Background(), raw); err == nil {
				t.Fatal("mutated carrier admitted")
			}
		})
	}
	// Rebind the outer digest to changed carrier bytes: validation must still
	// replay the inner operation ledger, not trust a matching outer digest.
	for _, mutation := range []string{"node", "order", "binding", "ordinal"} {
		t.Run("replayed-"+mutation, func(t *testing.T) {
			var envelope gp.EvidenceV5
			if err := json.Unmarshal(f.raw, &envelope); err != nil {
				t.Fatal(err)
			}
			var carrier gp.EvidenceV2
			if err := json.Unmarshal(envelope.MixedAcquisition.Bytes, &carrier); err != nil {
				t.Fatal(err)
			}
			switch mutation {
			case "node":
				for i, r := range carrier.Acquisition.Requests {
					if r.Method == "textDocument/definition" {
						carrier.Acquisition.Requests[i].NodeID = "invented"
						break
					}
				}
			case "order":
				carrier.Acquisition.Requests[0], carrier.Acquisition.Requests[1] = carrier.Acquisition.Requests[1], carrier.Acquisition.Requests[0]
			case "binding":
				carrier.Acquisition.References[0].BindingRequests = []string{"invented"}
			case "ordinal":
				carrier.Acquisition.References[0].Ordinal = 99
			}
			changed, err := json.Marshal(carrier)
			if err != nil {
				t.Fatal(err)
			}
			envelope.MixedAcquisition.Bytes = changed
			envelope.MixedAcquisition.SHA256 = fmt.Sprintf("sha256:%x", sha256.Sum256(append([]byte(gp.VersionV5+":mixed-acquisition\x00"), changed...)))
			raw, err := json.Marshal(envelope)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := v5.ProjectMixedV5GroupingInput(context.Background(), raw); err == nil {
				t.Fatal("rebound carrier escaped replay")
			}
		})
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := v5.ProjectMixedV5GroupingInput(ctx, f.raw); err != context.Canceled {
		t.Fatal("cancellation lost", err)
	}
}

func TestSharedAmbiguousSourceBinding(t *testing.T) {
	count := 0
	f := acquireMixedGroupingFixture(t, func(s *ac.Supply) {
		count++
		if count == 1 {
			return
		}
		var supply sessionruntime.DocumentSupply
		if err := json.Unmarshal(s.Observation, &supply); err != nil {
			t.Fatal(err)
		}
		supply.DocumentVersion = 8
		supply.Params = bytes.ReplaceAll(supply.Params, []byte(`"version":7`), []byte(`"version":8`))
		s.Observation, _ = json.Marshal(supply)
	})
	facts, err := v5.Facts(f.result)
	if err != nil {
		t.Fatal(err)
	}
	// A pure-adapter insufficiency case: both revisions are observed but a CALL
	// execution has no actual URI-to-supply witness. It must not pick one.
	for i := range facts.Executions {
		e := &facts.Executions[i]
		if e.Query.Method == "callHierarchy/outgoingCalls" {
			e.Sources = nil
		}
	}
	got, err := sg.ProjectGroupingFactsV2(t.Context(), facts)
	if err != nil {
		t.Fatal(err)
	}
	ambiguous := false
	for _, x := range got.SourceExclusions {
		if x.Reason == "SOURCE_REVISION_BINDING_AMBIGUOUS" && len(x.CandidateSourceIDs) > 1 {
			ambiguous = true
		}
	}
	if !ambiguous || len(got.Nodes) == 0 {
		t.Fatal("missing explicit ambiguity exclusion or discarded valid observations")
	}
	for _, d := range got.Dispositions {
		if d.Key.Method == "callHierarchy/outgoingCalls" && d.Disposition == "INCLUDED_UNIT" {
			t.Fatal("ambiguous supply was guessed")
		}
	}
}

func TestSharedMixedViews(t *testing.T) {
	f := acquireMixedGroupingFixture(t)
	ctx := context.Background()
	adapted, err := v5.ProjectMixedV5GroupingInput(ctx, f.raw)
	if err != nil {
		t.Fatal(err)
	}
	params := sg.Parameters{Seed: 19, Resolution: 1, PageRankTopK: 2, HubTopK: 2}
	shared, err := sg.Compute(ctx, adapted.Input, "GRAPH_PROVENANCE_MIXED_V5", f.raw, params)
	if err != nil {
		t.Fatal(err)
	}
	a, err := pp.HandleContext(ctx, pp.Request{Input: f.raw, Seed: 19, PageRankTopK: 2, HubTopK: 2})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := pp.JSON(a)
	if err != nil {
		t.Fatal(err)
	}
	var view pp.MixedArtifact
	if err := json.Unmarshal(raw, &view); err != nil {
		t.Fatal(err)
	}
	t.Run("same-normalized-result", func(t *testing.T) {
		if !reflect.DeepEqual(shared.Document(), view.Result) {
			t.Fatal("view changed shared meaning")
		}
	})
	t.Run("typed-evidence-view", func(t *testing.T) {
		if err := pp.ValidateJSON(raw); err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(view.Result.Evidence, f.raw) || bytes.Contains(raw, []byte(`"cross_community_calls"`)) {
			t.Fatal("lost evidence or CALLS-only relabeling")
		}
		var text bytes.Buffer
		if err := pp.Text(&text, a); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(text.String(), "REFERENCES_SYMBOL") || !strings.Contains(text.String(), "RESOLVES_TO_DEFINITION") {
			t.Fatal("typed relation omitted from text")
		}
	})
	t.Run("explicit-parameters", func(t *testing.T) {
		d := view.Result
		if d.Parameters != params || d.Math.Partition.Seed != 19 || d.Math.Partition.Resolution != 1 {
			t.Fatal("parameters replaced")
		}
		again, err := sg.Compute(ctx, adapted.Input, "GRAPH_PROVENANCE_MIXED_V5", f.raw, params)
		if err != nil || !bytes.Equal(again.Bytes(), shared.Bytes()) {
			t.Fatal("nondeterministic shared result", err)
		}
		p := params
		p.Resolution = 1.5
		changed, err := sg.Compute(ctx, adapted.Input, "GRAPH_PROVENANCE_MIXED_V5", f.raw, p)
		if err != nil || changed.Document().Math.Partition.Resolution != 1.5 {
			t.Fatal("resolution ignored", err)
		}
		p = params
		p.MaxNodes = 1
		if _, err := sg.Compute(ctx, adapted.Input, "GRAPH_PROVENANCE_MIXED_V5", f.raw, p); err == nil {
			t.Fatal("node bound ignored")
		}
		p = params
		p.MaxOccurrences = 1
		if _, err := sg.Compute(ctx, adapted.Input, "GRAPH_PROVENANCE_MIXED_V5", f.raw, p); err == nil {
			t.Fatal("occurrence bound ignored")
		}
	})
	t.Run("not-semantic-acceptance", func(t *testing.T) {
		d := view.Result
		if d.Status != "PROVISIONAL" || d.Authority != 0 || d.Accepted || d.Input.Authority != 0 || d.Input.Accepted || d.SourceCeiling != "ANALYZED_VERSION_UNVERIFIED" || d.Completeness != "UNKNOWN" || d.Absence != "PROHIBITED" {
			t.Fatal("structural result claims semantic acceptance")
		}
	})
	for _, mutation := range []string{"relation-kind", "weight", "seed", "acceptance", "source", "unknown-field"} {
		t.Run("tamper-"+mutation, func(t *testing.T) {
			var changed pp.MixedArtifact
			json.Unmarshal(raw, &changed)
			switch mutation {
			case "relation-kind":
				for i, d := range changed.Result.Input.Dispositions {
					if d.Kind == "REFERENCES_SYMBOL" {
						changed.Result.Input.Dispositions[i].Kind = "CALLS"
						break
					}
				}
			case "weight":
				for i, d := range changed.Result.Input.Dispositions {
					if d.Disposition == "INCLUDED_UNIT" {
						changed.Result.Input.Dispositions[i].WeightNumerator++
						break
					}
				}
			case "seed":
				changed.Result.Parameters.Seed = 1
			case "acceptance":
				changed.Result.Accepted = true
			case "source":
				changed.Result.Evidence[0] = ' '
			}
			b, err := json.Marshal(changed)
			if err != nil {
				t.Fatal(err)
			}
			if mutation == "unknown-field" {
				b = append([]byte(`{"unknown":true,`), b[1:]...)
			}
			if err := pp.ValidateJSON(b); err == nil {
				t.Fatal("view tamper admitted")
			}
		})
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := pp.HandleContext(canceled, pp.Request{Input: f.raw, Seed: 19, PageRankTopK: 2, HubTopK: 2}); err != context.Canceled {
		t.Fatal("presentation cancellation lost", err)
	}
}

func partition(ctx context.Context, in sg.MixedGroupingInput) (programc.RetainedWorkspaceMath, error) {
	return sg.Partition(ctx, in, sg.Parameters{Seed: 1, Resolution: 1})
}
