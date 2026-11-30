//go:build darwin || linux

package inventorysuccessor

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"lsp-trace/internal/acquisition"
	"lsp-trace/internal/graph"
	"lsp-trace/internal/lsp"
	"lsp-trace/internal/managedprocess"
	"lsp-trace/internal/publication"
	rg "lsp-trace/internal/referencegrouping"
	"lsp-trace/sessionruntime"
)

// Diagnostic values only. They confer no custody, processing or native grant.
type RetainedGraphProbeFacts struct {
	Nodes                                                   []graph.Node
	CallEndpoints                                           []graph.Node
	Session                                                 string
	Sources                                                 map[string][]byte
	Families                                                []InventoryRetainedFamilyV1
	DirectionalViews, DirectionalViewRefusals, ProofReplays int
	CrossFileObservations                                   int
	WireEndpoints                                           []graph.Node
	WireCrossReports, MissingOriginals                      int
}

// Genuine committed permit -> io.Pipe -> ordinary retention. Only wire responses
// are controlled; no originals, proof, composite or opaque result is fabricated.
func RetainedGraphProbeForTest(t *testing.T, ctx context.Context, p InventoryNativePermitV1, c sessionruntime.PrivateDiscoveryConstruction, other string) (InventoryRetainedResultV1, RetainedGraphProbeFacts) {
	t.Helper()
	uri := c.Members[0].URI
	a, b := uri, other
	if strings.HasSuffix(uri, "/b.go") {
		a, b = other, uri
	}
	item := func(u, name string, line, end uint32) lsp.CallHierarchyItem {
		r := lsp.Range{Start: lsp.Position{Line: line}, End: lsp.Position{Line: line, Character: end}}
		s := lsp.Range{Start: lsp.Position{Line: line, Character: 5}, End: lsp.Position{Line: line, Character: 6}}
		return lsp.CallHierarchyItem{Name: name, Kind: 12, URI: u, Range: r, SelectionRange: s}
	}
	ai, bi, ci, di := item(a, "A", 1, 16), item(b, "B", 1, 11), item(a, "C", 2, 11), item(b, "D", 2, 11)
	site := lsp.Range{Start: lsp.Position{Line: 1, Character: 11}, End: lsp.Position{Line: 1, Character: 12}}
	reply := func(method string, raw json.RawMessage, otherwise any) any {
		var params struct {
			Position lsp.Position          `json:"position"`
			Item     lsp.CallHierarchyItem `json:"item"`
		}
		_ = json.Unmarshal(raw, &params)
		selected, second := ai, ci
		if uri == b {
			selected, second = bi, di
		}
		if params.Position.Line == 2 {
			selected = second
		}
		switch method {
		case "textDocument/documentSymbol":
			first := ai
			if uri == b {
				first = bi
			}
			return []lsp.DocumentSymbol{{Name: first.Name, Kind: first.Kind, Range: first.Range, SelectionRange: first.SelectionRange}, {Name: second.Name, Kind: second.Kind, Range: second.Range, SelectionRange: second.SelectionRange}}
		case "textDocument/definition", "textDocument/references":
			return []lsp.Location{}
		case "textDocument/prepareCallHierarchy":
			return []lsp.CallHierarchyItem{selected}
		case "callHierarchy/incomingCalls":
			if params.Item.Name == "B" {
				return []lsp.CallHierarchyIncomingCall{{From: ai, FromRanges: []lsp.Range{site}}}
			}
			return []lsp.CallHierarchyIncomingCall{}
		case "callHierarchy/outgoingCalls":
			if params.Item.Name == "A" {
				return []lsp.CallHierarchyOutgoingCall{{To: bi, FromRanges: []lsp.Range{site}}}
			}
			return []lsp.CallHierarchyOutgoingCall{}
		}
		return otherwise
	}
	pipe := newRetainedNativePipeReply(t, uri, other, "A", reply, true, true)
	c.NewStarter = func() (sessionruntime.Starter, error) {
		pipe.mu.Lock()
		pipe.starts++
		pipe.mu.Unlock()
		return discoveryKernelStarterV2{pipe}, nil
	}
	o, e := OpenInventoryFundedDiscoveryV1(ctx, p, c)
	if e != nil {
		t.Fatal("real permit", e)
	}
	// Same controlled execution-only substitution as the accepted Linux fixture.
	shadow := c
	shadow.OrdinaryLinuxPolicy = managedprocess.OrdinaryLinuxQuoteV1{}
	_, runtime := PrivateDiscoveryConstructionIdentityV2(shadow)
	o.state.operation.state.binding.OrdinaryLinuxPolicy = managedprocess.OrdinaryLinuxQuoteV1{}
	o.state.operation.state.binding.RuntimeFingerprint = runtime
	result, e := AcquireRetainedInventoryBatchV1(ctx, o, shadow)
	if e != nil {
		t.Fatal("retention", e)
	}
	facts := RetainedGraphProbeFacts{Families: append([]InventoryRetainedFamilyV1(nil), result.state.evidence.Families...), Sources: map[string][]byte{}}
	node := func(i lsp.CallHierarchyItem) graph.Node {
		return graph.NewNode(graph.Item{Name: i.Name, Kind: i.Kind, Detail: i.Detail, URI: i.URI, Range: privateNativeRangeV2(i.Range), SelectionRange: privateNativeRangeV2(i.SelectionRange)})
	}
	seen := map[string]bool{}
	for _, f := range facts.Families {
		if !f.Original.Valid() {
			facts.MissingOriginals++
			continue // preserve the typed family disposition; do not invent an original
		}
		if seen[f.Original.ID] {
			continue
		}
		seen[f.Original.ID] = true
		raw, e := publication.ReadObject(result.state.root, "inventory-retained-original-", f.Original)
		if e != nil {
			t.Fatal(e)
		}
		if f.Family == "SYMBOLS" {
			var v struct {
				Supply sessionruntime.DocumentSupply
				Pair   sessionruntime.OwnedMethodPair
			}
			if json.Unmarshal(raw, &v) != nil {
				t.Fatal("method decode")
			}
			facts.Session = v.Pair.SessionID
			facts.Sources[v.Supply.URI] = v.Supply.Content
			var symbols []lsp.DocumentSymbol
			if json.Unmarshal(v.Pair.Result, &symbols) != nil {
				t.Fatal("symbol decode")
			}
			for _, s := range symbols {
				facts.Nodes = append(facts.Nodes, node(lsp.CallHierarchyItem{Name: s.Name, Kind: s.Kind, Detail: s.Detail, URI: v.Supply.URI, Range: s.Range, SelectionRange: s.SelectionRange}))
			}
		}
		if f.Family != "INCOMING" && f.Family != "OUTGOING" {
			continue
		}
		var v sessionruntime.PrivateDirectionalEvidenceViewV2
		if json.Unmarshal(raw, &v) != nil {
			t.Fatal("directional decode")
		}
		var incoming []lsp.CallHierarchyIncomingCall
		var outgoing []lsp.CallHierarchyOutgoingCall
		if json.Unmarshal(v.Requests[1].Result, &incoming) != nil || json.Unmarshal(v.Requests[2].Result, &outgoing) != nil {
			t.Fatal("calls decode")
		}
		for _, x := range incoming {
			facts.CallEndpoints = append(facts.CallEndpoints, node(x.From))
			if x.From.URI != v.Supply.URI {
				facts.CrossFileObservations++
			}
		}
		for _, x := range outgoing {
			facts.CallEndpoints = append(facts.CallEndpoints, node(x.To))
			if x.To.URI != v.Supply.URI {
				facts.CrossFileObservations++
			}
		}
		supply, _ := json.Marshal(v.Supply)
		parent := acquisition.PrivateDirectionalParentV2{OperationID: v.OperationID, SessionID: v.Session.SessionID, Generation: v.Session.Generation, URI: v.Request.URI, LanguageID: v.Request.LanguageID, Line: v.Request.Line, Character: v.Request.Character, MaxMessages: v.Request.MaxMessages, PositionEncoding: v.Metadata.PositionEncoding, SupplyURI: v.Supply.URI, SupplyObservation: supply}
		for _, r := range v.Requests {
			parent.Requests = append(parent.Requests, acquisition.PrivateDirectionalObservationV2{Ordinal: r.Ordinal, Method: r.Method, RequestID: r.RequestID, Generation: r.Generation, Params: r.Params, Result: r.Result})
		}
		_, e = acquisition.BuildDirectionalViewsPrivateV2(parent)
		if e != nil {
			facts.DirectionalViewRefusals++
			t.Logf("view-refusal family=%s symbol=%d binding_mismatch=%t error_class=%T", f.Family, f.Symbol, errors.Is(e, acquisition.ErrPrivateDirectionalViewBindingV2), e)
		} else {
			facts.DirectionalViews++
		}
		if f.Proof.Valid() && f.Composite.Valid() {
			proof, e := publication.ReadObject(result.state.root, "inventory-retained-original-", f.Proof)
			if e != nil {
				t.Fatal(e)
			}
			composite, e := publication.ReadObject(result.state.root, "inventory-retained-original-", f.Composite)
			if e != nil {
				t.Fatal(e)
			}
			if e = rg.ReplayPrivateNativeEvidenceV2(proof, composite); e != nil {
				t.Fatal("actual proof replay", e)
			}
			facts.ProofReplays++
		}
	}
	// The pipe transcript is diagnostic only, not retained authority. It shows
	// that a response can arrive yet fail the owner's source-scope handoff.
	pipe.mu.Lock()
	defer pipe.mu.Unlock()
	for _, r := range pipe.requests {
		if r.Method == "callHierarchy/incomingCalls" {
			var calls []lsp.CallHierarchyIncomingCall
			if json.Unmarshal(r.Result, &calls) != nil {
				t.Fatal("wire diagnostic decode")
			}
			for _, x := range calls {
				facts.WireEndpoints = append(facts.WireEndpoints, node(x.From))
				if x.From.URI != uri {
					facts.WireCrossReports++
				}
			}
		}
		if r.Method == "callHierarchy/outgoingCalls" {
			var calls []lsp.CallHierarchyOutgoingCall
			if json.Unmarshal(r.Result, &calls) != nil {
				t.Fatal("wire diagnostic decode")
			}
			for _, x := range calls {
				facts.WireEndpoints = append(facts.WireEndpoints, node(x.To))
				if x.To.URI != uri {
					facts.WireCrossReports++
				}
			}
		}
	}
	return result, facts
}
