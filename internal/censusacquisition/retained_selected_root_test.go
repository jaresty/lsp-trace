package censusacquisition

import (
	"context"
	"encoding/json"
	"testing"

	ac "lsp-trace/internal/acquisition"
	qt "lsp-trace/internal/adr0011querytarget"
	"lsp-trace/internal/lsp"
	wa "lsp-trace/internal/workspaceacquisition"
)

func selectedRootFixture(t *testing.T) (MixedCollection, MixedGroupingInput, MixedGroupingNode) {
	t.Helper()
	ns := wa.Namespace{SessionID: "session", Generation: 1, CollectionEpoch: "epoch", PositionEncoding: "utf-16"}
	src := WorkspaceSourceObservation{Language: "go", Encoding: "utf-16", Supply: WorkspaceSupplyEvidence{SessionID: "session", Generation: 1, URI: "file:///w/a.go", DocumentVersion: 1, Content: []byte("func (v T) Valid() bool { return true }")}}
	selection := lsp.Range{Start: lsp.Position{Character: 11}, End: lsp.Position{Character: 16}}
	display := lsp.Range{End: lsp.Position{Character: 37}}
	item := lsp.CallHierarchyItem{Name: "Valid", Kind: 12, URI: src.Supply.URI, Range: selection, SelectionRange: selection}
	file := SourceFile{Path: "a.go", URI: src.Supply.URI, LanguageID: "go"}
	symbol := lsp.DocumentSymbol{Name: "(T).Valid", Kind: 6, Range: display, SelectionRange: selection}
	target := PreparedTarget{CensusOrdinal: 0, URI: file.URI, LanguageID: "go", Name: symbol.Name, Kind: 6, Range: display, SelectionRange: selection, SymbolIdentity: symbolIdentity(file, symbol, 0)}
	enc := func(v any) []byte {
		b, e := json.Marshal(v)
		if e != nil {
			t.Fatal(e)
		}
		return b
	}
	doc := MixedExecution{ID: "document", Query: wa.QueryIdentity{Namespace: ns, Source: sourceID(src), Method: "textDocument/documentSymbol"}, Result: MixedResultMeta{Outcome: "SUCCESS"}, Pair: &WorkspaceNativePair{Result: enc([]lsp.DocumentSymbol{symbol})}}
	prep := MixedExecution{ID: "prepare", Query: wa.QueryIdentity{Namespace: ns, Source: sourceID(src), Method: "textDocument/prepareCallHierarchy"}, Result: MixedResultMeta{Outcome: "SUCCESS"}, Pair: &WorkspaceNativePair{Params: enc(lsp.PrepareCallHierarchyParams{TextDocument: lsp.TextDocumentIdentifier{URI: file.URI}, Position: selection.Start}), Result: enc([]lsp.CallHierarchyItem{item})}}
	n := MixedGroupingNode{ID: "node", Node: mixedNativeNode(item), Source: sourceID(src), Witnesses: []MixedEndpointWitness{{ExecutionID: "prepare", Role: "RETURNED", Ordinal: 0}}}
	c := MixedCollection{Namespace: ns, Discovery: WorkspaceDiscoveryObservation{Files: []SourceFile{file}, Sources: []WorkspaceSourceObservation{src}, Discovery: Discovery{Targets: []PreparedTarget{target}}}, Executions: []MixedExecution{doc, prep}, DiscoveryOperations: []MixedUse{{Binding: ac.OperationBinding{ExecutionID: "document"}, Result: MixedResultMeta{Outcome: "SUCCESS"}}, {Binding: ac.OperationBinding{ExecutionID: "prepare"}, Result: MixedResultMeta{Outcome: "SUCCESS"}}}}
	g := MixedGroupingInput{Namespace: ns, Nodes: []MixedGroupingNode{n}, Roots: []MixedGroupingRoot{{NodeID: n.ID, Projection: MixedRootProjection{Root: MixedRootRef{BatchID: "batch", TargetID: "root"}, CensusOrdinal: 0, SymbolIdentity: target.SymbolIdentity, ExecutionIDs: []string{"prepare"}}}}}
	return c, g, n
}

// Correlated changes keep the declaration and native projections internally
// aligned, so these guards exercise the discovery rule and full ranges rather
// than merely failing an earlier identity comparison.
func TestSelectedRootCorrespondenceDiscoveryRule(t *testing.T) {
	for name, change := range map[string]func(*lsp.DocumentSymbol, *lsp.CallHierarchyItem){
		"arbitrary-name-alias":         func(s *lsp.DocumentSymbol, i *lsp.CallHierarchyItem) { s.Name = "T.Valid" },
		"unsupported-declaration-kind": func(s *lsp.DocumentSymbol, i *lsp.CallHierarchyItem) { s.Kind = 5 },
		"unsupported-native-kind":      func(s *lsp.DocumentSymbol, i *lsp.CallHierarchyItem) { i.Kind = 5 },
		"selection-end-only": func(s *lsp.DocumentSymbol, i *lsp.CallHierarchyItem) {
			i.SelectionRange.End.Character--
			i.Range = i.SelectionRange
		},
		"native-outside-declaration": func(s *lsp.DocumentSymbol, i *lsp.CallHierarchyItem) {
			i.Range.End.Character = s.Range.End.Character + 1
		},
		"selection-outside-native": func(s *lsp.DocumentSymbol, i *lsp.CallHierarchyItem) { i.Range.End.Character-- },
	} {
		t.Run(name, func(t *testing.T) {
			c, g, n := selectedRootFixture(t)
			var symbols []lsp.DocumentSymbol
			var items []lsp.CallHierarchyItem
			if err := json.Unmarshal(c.Executions[0].Pair.Result, &symbols); err != nil {
				t.Fatal(err)
			}
			if err := json.Unmarshal(c.Executions[1].Pair.Result, &items); err != nil {
				t.Fatal(err)
			}
			change(&symbols[0], &items[0])
			s := symbols[0]
			target := &c.Discovery.Discovery.Targets[0]
			target.Name, target.Kind, target.Range, target.SelectionRange = s.Name, s.Kind, s.Range, s.SelectionRange
			target.SymbolIdentity = symbolIdentity(c.Discovery.Files[0], s, target.CensusOrdinal)
			g.Roots[0].Projection.SymbolIdentity = target.SymbolIdentity
			c.Executions[0].Pair.Result, _ = json.Marshal(symbols)
			c.Executions[1].Pair.Result, _ = json.Marshal(items)
			n.Node = mixedNativeNode(items[0])
			if _, ok := selectedRootCandidate(c, g, n); ok {
				t.Fatal("correlated invalid discovery correspondence admitted")
			}
		})
	}
}

func TestSelectedRootCorrespondenceGuards(t *testing.T) {
	c, g, n := selectedRootFixture(t)
	v, ok := selectedRootCandidate(c, g, n)
	if !ok {
		t.Fatal("valid selected representation bridge rejected")
	}
	receipt := RetainedSelectedRootCorrespondence{entries: map[string]retainedRootCandidate{n.ID: v}}
	if !receipt.Matches(n.ID, "document", v.candidate) {
		t.Fatal("exact receipt rejected")
	}
	changed := v.candidate
	changed.SymbolKind++
	if receipt.Matches(n.ID, "document", changed) || receipt.Matches("other", "document", v.candidate) || receipt.Matches(n.ID, "other", v.candidate) {
		t.Fatal("caller substitution admitted")
	}
	cases := map[string]func(*MixedCollection, *MixedGroupingInput, *MixedGroupingNode){
		"nonroot": func(c *MixedCollection, g *MixedGroupingInput, n *MixedGroupingNode) { g.Roots = nil },
		"ambiguous-root": func(c *MixedCollection, g *MixedGroupingInput, n *MixedGroupingNode) {
			g.Roots = append(g.Roots, g.Roots[0])
		},
		"root-ordinal": func(c *MixedCollection, g *MixedGroupingInput, n *MixedGroupingNode) {
			g.Roots[0].Projection.CensusOrdinal++
		},
		"root-identity": func(c *MixedCollection, g *MixedGroupingInput, n *MixedGroupingNode) {
			g.Roots[0].Projection.SymbolIdentity += "x"
		},
		"duplicate-target": func(c *MixedCollection, g *MixedGroupingInput, n *MixedGroupingNode) {
			c.Discovery.Discovery.Targets = append(c.Discovery.Discovery.Targets, c.Discovery.Discovery.Targets[0])
		},
		"missing-witness":       func(c *MixedCollection, g *MixedGroupingInput, n *MixedGroupingNode) { n.Witnesses = nil },
		"wrong-witness-role":    func(c *MixedCollection, g *MixedGroupingInput, n *MixedGroupingNode) { n.Witnesses[0].Role = "QUERY" },
		"wrong-witness-ordinal": func(c *MixedCollection, g *MixedGroupingInput, n *MixedGroupingNode) { n.Witnesses[0].Ordinal = 1 },
		"duplicate-witness": func(c *MixedCollection, g *MixedGroupingInput, n *MixedGroupingNode) {
			n.Witnesses = append(n.Witnesses, n.Witnesses[0])
		},
		"missing-root-execution": func(c *MixedCollection, g *MixedGroupingInput, n *MixedGroupingNode) {
			g.Roots[0].Projection.ExecutionIDs = nil
		},
		"source-version": func(c *MixedCollection, g *MixedGroupingInput, n *MixedGroupingNode) { n.Source.Version++ },
		"source-hash": func(c *MixedCollection, g *MixedGroupingInput, n *MixedGroupingNode) {
			n.Source.ContentSHA256 = "wrong"
		},
		"source-uri":      func(c *MixedCollection, g *MixedGroupingInput, n *MixedGroupingNode) { n.Source.URI += "x" },
		"source-language": func(c *MixedCollection, g *MixedGroupingInput, n *MixedGroupingNode) { n.Source.LanguageID = "csharp" },
		"encoding": func(c *MixedCollection, g *MixedGroupingInput, n *MixedGroupingNode) {
			c.Discovery.Sources[0].Encoding = "utf-8"
		},
		"session": func(c *MixedCollection, g *MixedGroupingInput, n *MixedGroupingNode) {
			c.Discovery.Sources[0].Supply.SessionID = "other"
		},
		"generation": func(c *MixedCollection, g *MixedGroupingInput, n *MixedGroupingNode) {
			c.Discovery.Sources[0].Supply.Generation++
		},
		"namespace": func(c *MixedCollection, g *MixedGroupingInput, n *MixedGroupingNode) {
			c.Executions[1].Query.Namespace.CollectionEpoch = "other"
		},
		"native-name":   func(c *MixedCollection, g *MixedGroupingInput, n *MixedGroupingNode) { n.Node.Name = "Other" },
		"native-kind":   func(c *MixedCollection, g *MixedGroupingInput, n *MixedGroupingNode) { n.Node.Kind = 6 },
		"native-detail": func(c *MixedCollection, g *MixedGroupingInput, n *MixedGroupingNode) { n.Node.Detail = "other" },
		"native-selection-end": func(c *MixedCollection, g *MixedGroupingInput, n *MixedGroupingNode) {
			n.Node.SelectionRange.End.Character++
		},
		"native-range-end": func(c *MixedCollection, g *MixedGroupingInput, n *MixedGroupingNode) { n.Node.Range.End.Character++ },
		"candidate-name": func(c *MixedCollection, g *MixedGroupingInput, n *MixedGroupingNode) {
			c.Discovery.Discovery.Targets[0].Name = "arbitrary.Valid"
		},
		"candidate-kind": func(c *MixedCollection, g *MixedGroupingInput, n *MixedGroupingNode) {
			c.Discovery.Discovery.Targets[0].Kind = 12
		},
		"candidate-declaration": func(c *MixedCollection, g *MixedGroupingInput, n *MixedGroupingNode) {
			c.Discovery.Discovery.Targets[0].Range.End.Character++
		},
		"candidate-selection-end": func(c *MixedCollection, g *MixedGroupingInput, n *MixedGroupingNode) {
			c.Discovery.Discovery.Targets[0].SelectionRange.End.Character++
		},
		"prepare-failure": func(c *MixedCollection, g *MixedGroupingInput, n *MixedGroupingNode) {
			c.Executions[1].Result.Outcome = "FAILED"
		},
		"missing-discovery-binding": func(c *MixedCollection, g *MixedGroupingInput, n *MixedGroupingNode) {
			c.DiscoveryOperations = c.DiscoveryOperations[:1]
		},
		"duplicate-discovery-binding": func(c *MixedCollection, g *MixedGroupingInput, n *MixedGroupingNode) {
			c.DiscoveryOperations = append(c.DiscoveryOperations, c.DiscoveryOperations[1])
		},
		"duplicate-prepare-items": func(c *MixedCollection, g *MixedGroupingInput, n *MixedGroupingNode) {
			var items []lsp.CallHierarchyItem
			_ = json.Unmarshal(c.Executions[1].Pair.Result, &items)
			c.Executions[1].Pair.Result, _ = json.Marshal(append(items, items[0]))
		},
		"duplicate-document-candidate": func(c *MixedCollection, g *MixedGroupingInput, n *MixedGroupingNode) {
			var items []lsp.DocumentSymbol
			_ = json.Unmarshal(c.Executions[0].Pair.Result, &items)
			c.Executions[0].Pair.Result, _ = json.Marshal(append(items, items[0]))
		},
		"wrong-prepare-query": func(c *MixedCollection, g *MixedGroupingInput, n *MixedGroupingNode) {
			c.Executions[1].Pair.Params = []byte(`{"textDocument":{"uri":"file:///w/other.go"},"position":{"line":0,"character":11}}`)
		},
	}
	for name, change := range cases {
		t.Run(name, func(t *testing.T) {
			c, g, n := selectedRootFixture(t)
			change(&c, &g, &n)
			if _, ok := selectedRootCandidate(c, g, n); ok {
				t.Fatal("invalid chain promoted")
			}
		})
	}
	if _, err := SelectedRootCorrespondence(context.Background(), MixedSeal{}, RetainedWorkspaceGrouping{}); err == nil {
		t.Fatal("zero opaque evidence admitted")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := SelectedRootCorrespondence(ctx, MixedSeal{}, RetainedWorkspaceGrouping{}); err != context.Canceled {
		t.Fatal("cancellation", err)
	}
	if (RetainedSelectedRootCorrespondence{}).Matches("node", "document", qt.Candidate{}) {
		t.Fatal("zero receipt admitted")
	}
	t.Log("ASSERT_CORRESPONDENCE: pass exact selected chain only; negative substitutions rejected")
}
