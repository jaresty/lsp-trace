//go:build darwin || linux

package inventorysuccessor

import (
	"bytes"
	"context"
	"encoding/json"
	"lsp-trace/internal/acquisition"
	"lsp-trace/internal/lsp"
	"lsp-trace/internal/managedprocess"
	"lsp-trace/internal/publication"
	"lsp-trace/sessionruntime"
	"strings"
	"testing"
)

type RetainedOriginalV3Facts struct {
	Families                                          []InventoryRetainedFamilyV1
	Views                                             []sessionruntime.PrivateDirectionalEvidenceViewV2
	OriginalIDs                                       []string
	DiagnosticBuilderCalls, DiagnosticBuilderRefusals int
	// Acquisition-time snapshots, independent of later history inspection.
	RawOriginals                     map[string][]byte
	Claim                            []byte
	RunID, ParentHead, ConfigID, URI string
	BatchOrdinal                     int
	// Diagnostic-only originals and separate pipe-side observations. These do
	// not resolve identity, admit graph nodes, or grant conversion authority.
	Sources       map[string][]byte
	Symbols       []lsp.CallHierarchyItem
	WireEndpoints []lsp.CallHierarchyItem
}

// Match the persisted claim representation using the same bounded head decoder,
// but compare against the independently captured acquisition permit facts.
func (f RetainedOriginalV3Facts) MatchesClaim(raw []byte) bool {
	h, _, err := inventoryParentDecodeV1(raw)
	return err == nil && h.Native != nil && h.RunID == f.RunID && h.State.ID == f.ConfigID && h.Native.Ordinal == f.BatchOrdinal
}

// Test-only controlled io.Pipe after real permit validation and charging. Like
// the existing controlled Linux fixture, the ephemeral execution binding uses
// the legacy enclosure; this does NOT qualify a native Linux backend. No stored
// claim, original or completion is authored by the test. The disposable builder
// below is diagnostic only: no production graph admission or proof is performed.
func RetainedOriginalV3ControlledForTest(t *testing.T, ctx context.Context, p InventoryNativePermitV1, c sessionruntime.PrivateDiscoveryConstruction, other string, rawResult ...string) (InventoryRetainedResultV1, RetainedOriginalV3Facts) {
	t.Helper()
	uri := c.Members[0].URI
	a, b := uri, other
	if strings.HasSuffix(uri, "/b.go") {
		a, b = other, uri
	}
	item := func(u, n string, line, end uint32) lsp.CallHierarchyItem {
		return lsp.CallHierarchyItem{Name: n, Kind: 12, URI: u, Range: lsp.Range{Start: lsp.Position{Line: line}, End: lsp.Position{Line: line, Character: end}}, SelectionRange: lsp.Range{Start: lsp.Position{Line: line, Character: 5}, End: lsp.Position{Line: line, Character: 6}}}
	}
	ai, bi, ci, di := item(a, "A", 1, 16), item(b, "B", 1, 11), item(a, "C", 2, 11), item(b, "D", 2, 11)
	site := lsp.Range{Start: lsp.Position{Line: 1, Character: 11}, End: lsp.Position{Line: 1, Character: 12}}
	reply := func(method string, raw json.RawMessage, otherwise any) any {
		if len(rawResult) == 1 && (method == "callHierarchy/incomingCalls" || method == "callHierarchy/outgoingCalls") {
			raw := rawResult[0]
			if method == "callHierarchy/outgoingCalls" {
				raw = strings.Replace(raw, "\"from\":", "\"to\":", 1)
			}
			return retainedV3RawResult(raw)
		}
		var q struct {
			Position lsp.Position          `json:"position"`
			Item     lsp.CallHierarchyItem `json:"item"`
		}
		if json.Unmarshal(raw, &q) != nil {
			return otherwise
		}
		first, second := ai, ci
		if uri == b {
			first, second = bi, di
		}
		selected := first
		if q.Position.Line == 2 {
			selected = second
		}
		switch method {
		case "textDocument/documentSymbol":
			return []lsp.DocumentSymbol{{Name: first.Name, Kind: 12, Range: first.Range, SelectionRange: first.SelectionRange}, {Name: second.Name, Kind: 12, Range: second.Range, SelectionRange: second.SelectionRange}}
		case "textDocument/definition", "textDocument/references":
			return []lsp.Location{}
		case "textDocument/prepareCallHierarchy":
			return []lsp.CallHierarchyItem{selected}
		case "callHierarchy/incomingCalls":
			if q.Item.Name == "B" {
				return []lsp.CallHierarchyIncomingCall{{From: ai, FromRanges: []lsp.Range{site}}}
			}
			return []lsp.CallHierarchyIncomingCall{}
		case "callHierarchy/outgoingCalls":
			if q.Item.Name == "A" {
				return []lsp.CallHierarchyOutgoingCall{{To: bi, FromRanges: []lsp.Range{site}}}
			}
			return []lsp.CallHierarchyOutgoingCall{}
		}
		return otherwise
	}
	pipe := newRetainedV3RawPipe(t, uri, other, "A", reply, true, true)
	c.NewStarter = func() (sessionruntime.Starter, error) {
		pipe.mu.Lock()
		pipe.starts++
		pipe.mu.Unlock()
		return discoveryKernelStarterV2{pipe}, nil
	}
	o, err := OpenInventoryFundedDiscoveryV1(ctx, p, c)
	if err != nil {
		t.Fatal("real permit", err)
	}
	shadow := c
	shadow.OrdinaryLinuxPolicy = managedprocess.OrdinaryLinuxQuoteV1{}
	_, runtime := PrivateDiscoveryConstructionIdentityV2(shadow)
	o.state.operation.state.binding.OrdinaryLinuxPolicy = managedprocess.OrdinaryLinuxQuoteV1{}
	o.state.operation.state.binding.RuntimeFingerprint = runtime
	result, err := AcquireRetainedInventoryBatchV1(ctx, o, shadow)
	if err != nil {
		t.Fatal("V3 retention", err)
	}
	owned := o.OwnedMethods()
	for index := 0; index < owned.NativeCallCount(); index++ {
		if _, e := owned.TakeNativeCallsForRetentionV3(ctx, index); e == nil {
			t.Fatal("P5 V3 replay")
		}
		if _, e := owned.TakeNativeCallsForRetentionV2(ctx, index); e == nil {
			t.Fatal("P5 V2 replay")
		}
		if _, e := owned.TakeNativeCalls(ctx, index); e == nil {
			t.Fatal("P5 conversion replay")
		}
	}
	head, _, err := inventoryParentDecodeContextV1(ctx, p.state.claimed)
	if err != nil {
		t.Fatal(err)
	}
	binding := retainedOriginalBindingV2{Policy: InventoryOriginalRetentionPolicyV3, RunID: p.state.claim.RunID, ParentHead: hashLabelV2(string(p.state.claimed)), ConfigID: head.State.ID, BatchOrdinal: p.state.claim.Ordinal}
	facts := RetainedOriginalV3Facts{
		Families: append([]InventoryRetainedFamilyV1(nil), result.state.evidence.Families...), Sources: map[string][]byte{},
		RawOriginals: map[string][]byte{}, Claim: bytes.Clone(p.state.claimed),
		RunID: binding.RunID, ParentHead: binding.ParentHead, ConfigID: binding.ConfigID,
		BatchOrdinal: binding.BatchOrdinal, URI: uri,
	}
	for _, f := range facts.Families {
		if !f.Original.Valid() || f.URI != uri || f.Proof.Valid() || f.Composite.Valid() {
			t.Fatal("history acquisition family binding", f)
		}
		if _, found := facts.RawOriginals[f.Original.ID]; !found {
			raw, err := publication.ReadObject(result.state.root, "inventory-retained-original-", f.Original)
			if err != nil {
				t.Fatal("history acquisition original", err)
			}
			facts.RawOriginals[f.Original.ID] = bytes.Clone(raw)
		}
	}
	seen := map[string]bool{}
	for _, f := range facts.Families {
		if f.Family == "SYMBOLS" {
			if !f.Original.Valid() {
				t.Fatal("missing SYMBOLS original")
			}
			raw, err := publication.ReadObject(result.state.root, "inventory-retained-original-", f.Original)
			if err != nil {
				t.Fatal(err)
			}
			var original struct {
				Supply sessionruntime.DocumentSupply
				Pair   sessionruntime.OwnedMethodPair
			}
			if json.Unmarshal(raw, &original) != nil {
				t.Fatal("SYMBOLS original decode")
			}
			if _, duplicate := facts.Sources[original.Supply.URI]; duplicate {
				t.Fatal("duplicate SYMBOLS source")
			}
			facts.Sources[original.Supply.URI] = original.Supply.Content
			var symbols []lsp.DocumentSymbol
			if json.Unmarshal(original.Pair.Result, &symbols) != nil {
				t.Fatal("SYMBOLS result decode")
			}
			for _, s := range symbols {
				facts.Symbols = append(facts.Symbols, lsp.CallHierarchyItem{Name: s.Name, Kind: s.Kind, Detail: s.Detail, URI: original.Supply.URI, Range: s.Range, SelectionRange: s.SelectionRange})
			}
		}
		if f.Family != "INCOMING" && f.Family != "OUTGOING" {
			continue
		}
		if !f.Original.Valid() || !f.ConversionUnavailable || f.Proof.Valid() || f.Composite.Valid() || f.RetentionDisposition != OriginalRetainedUnconvertedV2 || f.OriginalEncoding != retainedOriginalEnvelopeSchemaV3 {
			t.Fatal("P9 unconverted family", f)
		}
		if seen[f.Original.ID] {
			continue
		}
		seen[f.Original.ID] = true
		raw, err := publication.ReadObject(result.state.root, "inventory-retained-original-", f.Original)
		if err != nil {
			t.Fatal(err)
		}
		v, err := decodeRetainedOriginalV3(ctx, raw, binding)
		if err != nil {
			t.Fatal("P4 original binding", err)
		}
		// Reconstruct the actual operation parent from this freshly V3-derived
		// disposable view, as in H2. Results are discarded: this establishes only
		// operation-shaped diagnostic compatibility, never whole-inventory graph
		// admission, conversion, publication, replay, or shared-session authority.
		supply, err := json.Marshal(v.Supply)
		if err != nil {
			t.Fatal("diagnostic supply", err)
		}
		parent := acquisition.PrivateDirectionalParentV2{OperationID: v.OperationID, SessionID: v.Session.SessionID, Generation: v.Session.Generation, URI: v.Request.URI, LanguageID: v.Request.LanguageID, Line: v.Request.Line, Character: v.Request.Character, MaxMessages: v.Request.MaxMessages, PositionEncoding: v.Metadata.PositionEncoding, SupplyURI: v.Supply.URI, SupplyObservation: supply}
		for _, r := range v.Requests {
			parent.Requests = append(parent.Requests, acquisition.PrivateDirectionalObservationV2{Ordinal: r.Ordinal, Method: r.Method, RequestID: r.RequestID, Generation: r.Generation, Params: r.Params, Result: r.Result})
		}
		facts.DiagnosticBuilderCalls++
		if _, err := acquisition.BuildDirectionalViewsPrivateV2(parent); err != nil {
			facts.DiagnosticBuilderRefusals++
			t.Logf("diagnostic builder refusal: %v", err)
		}
		facts.Views = append(facts.Views, v)
		facts.OriginalIDs = append(facts.OriginalIDs, f.Original.ID)
	}
	for i, family := range result.state.evidence.Families {
		if family != facts.Families[i] || family.Proof.Valid() || family.Composite.Valid() {
			t.Fatal("diagnostic builder changed retained authority", i)
		}
	}
	retainedOriginalV3FamilyTamperingForTest(t, ctx, result)
	pipe.mu.Lock()
	defer pipe.mu.Unlock()
	if pipe.starts != 1 {
		t.Fatal("unexpected controlled starts", pipe.starts)
	}
	// Read the pipe's own request/result log, not the retained frame decoder.
	// This is an independent diagnostic observer, never retained authority.
	for _, r := range pipe.requests {
		switch r.Method {
		case "callHierarchy/incomingCalls":
			var calls []lsp.CallHierarchyIncomingCall
			if json.Unmarshal(r.Result, &calls) != nil {
				t.Fatal("pipe incoming diagnostic decode")
			}
			for _, call := range calls {
				facts.WireEndpoints = append(facts.WireEndpoints, call.From)
			}
		case "callHierarchy/outgoingCalls":
			var calls []lsp.CallHierarchyOutgoingCall
			if json.Unmarshal(r.Result, &calls) != nil {
				t.Fatal("pipe outgoing diagnostic decode")
			}
			for _, call := range calls {
				facts.WireEndpoints = append(facts.WireEndpoints, call.To)
			}
		}
	}
	return result, facts
}
