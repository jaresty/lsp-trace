//go:build darwin || linux

package inventorysuccessor

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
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

// Genuine committed permit -> io.Pipe -> ordinary retention. Only wire responses
// are controlled; no originals, proof, composite or opaque result is fabricated.
func RetainedOriginalsProbeForTest(t *testing.T, ctx context.Context, p InventoryNativePermitV1, c sessionruntime.PrivateDiscoveryConstruction, other string) (InventoryRetainedResultV1, RetainedGraphProbeFacts) {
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
		if f.OriginalEncoding != "" {
			var envelope retainedOriginalEnvelopeV2
			if json.Unmarshal(raw, &envelope) != nil || envelope.Schema != retainedOriginalEnvelopeSchemaV2 || envelope.Binding.ParentHead != hashLabelV2(string(p.state.claimed)) || envelope.Binding.RunID != p.state.claim.RunID || envelope.Binding.BatchOrdinal != p.state.claim.Ordinal || envelope.Disposition != OriginalRetainedUnconvertedV2 || (f.RetentionDisposition != "" && (f.Proof.Valid() || f.Composite.Valid())) {
				t.Fatal("retention provenance/conversion boundary")
			}
			var restored bool
			v, restored = envelope.directionalView()
			if !restored {
				t.Fatal("original byte-body restoration")
			}
		} else if json.Unmarshal(raw, &v) != nil {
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
	for i := 0; i < o.OwnedMethods().NativeCallCount(); i++ {
		if _, err := o.OwnedMethods().TakeNativeCalls(ctx, i); err == nil {
			t.Fatal("old API replay after retention/conversion")
		}
		if _, err := o.OwnedMethods().TakeNativeCallsForRetentionV2(ctx, i); err == nil {
			t.Fatal("retention API replay after retention/conversion")
		}
	}
	retainedOriginalTamperingForTest(t, ctx, result)
	return result, facts
}

// Codec-only model: no opaque producer token is fabricated or claimed here.
func TestRetainedOriginalV2EncodingBytesPure(t *testing.T) {
	v := sessionruntime.PrivateDirectionalEvidenceViewV2{Requests: make([]sessionruntime.PrivateDirectionalRequestObservationV2, 3)}
	for i := range v.Requests {
		v.Requests[i].Params = json.RawMessage(`{
  "item": { "name": "A" }
}`)
		v.Requests[i].Result = json.RawMessage(` [  { "value": 1e0 }  ] `)
		v.Requests[i].RequestFrame = []byte("unchanged request frame")
		v.Requests[i].ResponseFrames = [][]byte{[]byte("unchanged response frame")}
	}
	legacyRaw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	var legacy sessionruntime.PrivateDirectionalEvidenceViewV2
	if json.Unmarshal(legacyRaw, &legacy) != nil || reflect.DeepEqual(legacy.Requests[0].Params, v.Requests[0].Params) {
		t.Fatal("fixture did not expose RawMessage compaction")
	}
	e, ok := retainedEnvelopeFromViewV2(v, retainedOriginalBindingV2{})
	if !ok {
		t.Fatal("codec fixture")
	}
	raw, err := json.Marshal(e)
	if err != nil {
		t.Fatal(err)
	}
	var decoded retainedOriginalEnvelopeV2
	if json.Unmarshal(raw, &decoded) != nil {
		t.Fatal("decode")
	}
	restored, ok := decoded.directionalView()
	if !ok {
		t.Fatal("restore")
	}
	for i := range v.Requests {
		if !reflect.DeepEqual(restored.Requests[i], v.Requests[i]) {
			t.Fatal("protocol bytes changed")
		}
	}
	decoded.View.Requests[0].Params = json.RawMessage(`{}`)
	if _, ok := decoded.directionalView(); ok {
		t.Fatal("ambiguous duplicate body representation")
	}
	t.Log("CODEC_CONTROL: RawMessage compaction observed; V2 byte bodies restore exact params/results/frames")
}

// Fault injection at the exact extracted storage boundary, not an assertion of
// OS disk-failure containment. One-shot retirement is checked with actual owners
// above and separately in the runtime mechanism tests.
func TestRetainedOriginalV2StoreFailurePure(t *testing.T) {
	for _, name := range []string{"write-error", "read-error", "readback-mismatch", "success"} {
		t.Run(name, func(t *testing.T) {
			writes, reads := 0, 0
			ref := publication.StoredObject{ID: strings.Repeat("1", 64), Bytes: 8}
			failure := errors.New("injected storage failure")
			got, err := storeRetainedOriginalReadbackV2([]byte("original"), func(raw []byte) (publication.StoredObject, error) {
				writes++
				if name == "write-error" {
					return publication.StoredObject{}, failure
				}
				return ref, nil
			}, func(publication.StoredObject) ([]byte, error) {
				reads++
				if name == "read-error" {
					return nil, failure
				}
				if name == "readback-mismatch" {
					return []byte("mismatch"), nil
				}
				return []byte("original"), nil
			})
			if writes != 1 || (name == "write-error" && reads != 0) || (name != "write-error" && reads != 1) {
				t.Fatal("storage ordering")
			}
			if name == "success" {
				if err != nil || got != ref {
					t.Fatal("readback success refused")
				}
			} else if err == nil || got != (publication.StoredObject{}) {
				t.Fatal("failed handoff returned an original")
			}
		})
	}
}

// Corrupted stored fixtures are never passed off as producer output or live
// authority. Each test uses actual acquired originals as its baseline and the
// same bounded family verifier used by whole-history inspection.
func retainedOriginalTamperingForTest(t *testing.T, ctx context.Context, result InventoryRetainedResultV1) {
	t.Helper()
	ev := result.state.evidence
	h, fields, err := inventoryParentDecodeV1(ev.ReservationClaim)
	if err != nil {
		t.Fatal(err)
	}
	progress, err := retainedProgressFromV1(fields)
	if err != nil {
		t.Fatal(err)
	}
	verify := func(candidate InventoryRetainedBatchEvidenceV1) error {
		n, objects, ok := InventoryRetainedRecordFootprintV1(1, candidate)
		if !ok {
			t.Fatal("fixture footprint")
		}
		_, vector, ok := InventoryRetainedHistoryQuoteV2(1, n, objects, true)
		if !ok {
			t.Fatal("fixture quote")
		}
		meter := retainedHistoryMeterV1{bytes: n - 1, objects: objects - 1, parser: vector[4]}
		return validateRetainedFamiliesV1(ctx, result.state.root, candidate, progress.Next, h.Native.Binding.Deadline, h.Native.Binding.Workspace, progress.BatchQueries, &meter, h.State.ID)
	}
	if err := verify(ev); err != nil {
		t.Fatal("actual retained baseline", err)
	}
	index := -1
	for i, f := range ev.Families {
		if f.RetentionDisposition == OriginalRetainedUnconvertedV2 {
			index = i
			break
		}
	}
	if index < 0 {
		t.Fatal("no unconverted fixture")
	}
	original := ev.Families[index].Original
	raw, err := publication.ReadObject(result.state.root, "inventory-retained-original-", original)
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name   string
		change func(*retainedOriginalEnvelopeV2)
	}{
		{"generation", func(e *retainedOriginalEnvelopeV2) { e.View.Requests[1].Generation++ }},
		{"request-ID", func(e *retainedOriginalEnvelopeV2) { e.View.Requests[1].RequestID++ }},
		{"query-supply", func(e *retainedOriginalEnvelopeV2) { e.View.Supply.Content = append(e.View.Supply.Content, 'x') }},
		{"same-label-different-batch", func(e *retainedOriginalEnvelopeV2) { e.Binding.BatchOrdinal++ }},
		{"different-claim-head", func(e *retainedOriginalEnvelopeV2) { e.Binding.ParentHead = hashLabelV2("other actual claim") }},
		{"different-run", func(e *retainedOriginalEnvelopeV2) { e.Binding.RunID = "different-run" }},
		{"different-config", func(e *retainedOriginalEnvelopeV2) { e.Binding.ConfigID = strings.Repeat("0", 64) }},
		{"unknown-policy", func(e *retainedOriginalEnvelopeV2) { e.Binding.Policy = "unknown" }},
		{"forged-authority", func(e *retainedOriginalEnvelopeV2) { e.Authority = 1 }},
		{"forged-acceptance", func(e *retainedOriginalEnvelopeV2) { e.Accepted = true }},
		{"forged-completeness", func(e *retainedOriginalEnvelopeV2) { e.Completeness = "COMPLETE" }},
		{"request-frame", func(e *retainedOriginalEnvelopeV2) { e.View.Requests[1].RequestFrame[0] ^= 1 }},
		{"response-frame", func(e *retainedOriginalEnvelopeV2) { e.View.Requests[1].ResponseFrames[0][0] ^= 1 }},
		{"result-body-frame-substitution", func(e *retainedOriginalEnvelopeV2) {
			j := 1
			if bytes.Equal(bytes.TrimSpace(e.Bodies[j].Result), []byte(`[]`)) {
				j = 2
			}
			old := e.Bodies[j].Result
			e.Bodies[j].Result = bytes.Replace(old, []byte(`"name":"`), []byte(`"name":"substituted-`), 1)
			if bytes.Equal(old, e.Bodies[j].Result) {
				t.Fatal("no nonempty endpoint fixture")
			}
			e.View.Requests[j].Wire.ResultLengthPrivate = uint64(len(e.Bodies[j].Result))
			e.View.Requests[j].Wire.ResultSHA256Private = sha256.Sum256(e.Bodies[j].Result)
		}},
		{"request-method-rehashed-frame", func(e *retainedOriginalEnvelopeV2) {
			r := &e.View.Requests[1]
			r.RequestFrame = retainedReframeForTest(t, r.RequestFrame, []byte(r.Method), []byte("callHierarchy/outgoingCalls"))
			r.Wire.RequestLengthPrivate = uint64(len(r.RequestFrame))
			r.Wire.RequestSHA256Private = sha256.Sum256(r.RequestFrame)
			r.Observations[0].Length = uint64(len(r.RequestFrame))
			r.Observations[0].SHA256 = sha256.Sum256(r.RequestFrame)
		}},
		{"response-ID-rehashed-frame", func(e *retainedOriginalEnvelopeV2) {
			r := &e.View.Requests[1]
			k := len(r.ResponseFrames) - 1
			r.ResponseFrames[k] = retainedReframeForTest(t, r.ResponseFrames[k], []byte(fmt.Sprintf(`"id":%d`, r.RequestID)), []byte(fmt.Sprintf(`"id":%d`, r.RequestID+1000)))
			r.Wire.ResponseLengthPrivate = uint64(len(r.ResponseFrames[k]))
			r.Wire.ResponseSHA256Private = sha256.Sum256(r.ResponseFrames[k])
			r.Observations[k+1].Length = uint64(len(r.ResponseFrames[k]))
			r.Observations[k+1].SHA256 = sha256.Sum256(r.ResponseFrames[k])
		}},
		{"params-body-frame-substitution", func(e *retainedOriginalEnvelopeV2) {
			old := e.Bodies[1].Params
			e.Bodies[1].Params = append(append([]byte(nil), old[:len(old)-1]...), []byte(`,"ignored":1}`)...)
		}},
		{"result-commitment", func(e *retainedOriginalEnvelopeV2) {
			e.Bodies[1].Result = []byte(`[]`)
			e.View.Requests[1].Wire.ResultSHA256Private = [32]byte{}
		}},
		{"frame-observation", func(e *retainedOriginalEnvelopeV2) { e.View.Requests[1].Observations[0].Generation++ }},

		{"incoming-prepare-link", func(e *retainedOriginalEnvelopeV2) {
			e.Bodies[1].Params = []byte(`{"item":{"name":"other"}}`)
		}},
		{"outgoing-prepare-link", func(e *retainedOriginalEnvelopeV2) {
			e.Bodies[2].Params = []byte(`{"item":{"name":"other"}}`)
		}},
	}
	t.Run("bounded-encoding", func(t *testing.T) {
		var envelope retainedOriginalEnvelopeV2
		if json.Unmarshal(raw, &envelope) != nil {
			t.Fatal("fixture")
		}
		v, restored := envelope.directionalView()
		if !restored {
			t.Fatal("fixture restoration")
		}
		v.Supply.Content = []byte(strings.Repeat("x", retainedOriginalMaxBytesV2))
		if out, err := encodeRetainedOriginalV2(v, envelope.Binding); err == nil || out != nil {
			t.Fatal("oversized original encoded")
		}
		if _, _, ok := InventoryRetainedBatchQuoteV1(^uint64(0)); ok {
			t.Fatal("batch overflow")
		}
		if _, _, ok := InventoryRetainedHistoryQuoteV1(1, ^uint64(0), 1); ok {
			t.Fatal("history overflow")
		}
	})
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			var envelope retainedOriginalEnvelopeV2
			if json.Unmarshal(raw, &envelope) != nil {
				t.Fatal("fixture envelope")
			}
			test.change(&envelope)
			changed, err := json.Marshal(envelope)
			if err != nil {
				t.Fatal(err)
			}
			ref, err := publication.StoreObject(result.state.root, "inventory-retained-original-", changed)
			if err != nil {
				t.Fatal(err)
			}
			candidate := ev
			candidate.Families = append([]InventoryRetainedFamilyV1(nil), ev.Families...)
			for i := range candidate.Families {
				if candidate.Families[i].Original == original {
					candidate.Families[i].Original = ref
				}
			}
			if verify(candidate) == nil {
				t.Fatal("tampered original accepted")
			}
		})
	}
	t.Run("v1-does-not-reinterpret", func(t *testing.T) {
		candidate := ev
		candidate.Schema = "lsp-trace.inventory-retained-batch.v1"
		if verify(candidate) == nil {
			t.Fatal("V1 accepted V2 disposition")
		}
	})
	t.Run("unconverted-proof-forgery", func(t *testing.T) {
		candidate := ev
		candidate.Families = append([]InventoryRetainedFamilyV1(nil), ev.Families...)
		candidate.Families[index].Proof = original
		if verify(candidate) == nil {
			t.Fatal("unconverted original acquired proof")
		}
	})
}

func retainedFrameForTest(body string) []byte {
	return []byte(fmt.Sprintf("Content-Length: %d\r\n\r\n%s", len(body), body))
}
func retainedReframeForTest(t *testing.T, frame, old, replacement []byte) []byte {
	t.Helper()
	at := bytes.Index(frame, []byte("\r\n\r\n"))
	if at < 0 {
		t.Fatal("fixture header")
	}
	body := frame[at+4:]
	changed := bytes.Replace(body, old, replacement, 1)
	if bytes.Equal(body, changed) {
		t.Fatal("fixture replacement absent")
	}
	return retainedFrameForTest(string(changed))
}

// Synthetic parser controls are not runtime-origin or conversion evidence.
func TestRetainedOriginalV2FrameFidelityPure(t *testing.T) {
	params := `{ "item" : { "name" : "A", "data": "a b" } }`
	result := `[ { "from" : { "name": "B", "data": "a b" } } ]`
	request := `{"jsonrpc":"2.0","id":7,"method":"callHierarchy/incomingCalls","params":` + params + `}`
	response := `{"jsonrpc":"2.0","id":7,"result":` + result + `}`
	for _, tc := range []struct {
		name, req, res, p, r string
		prefixes             []string
		want                 bool
	}{
		{"whitespace-exact", request, response, params, result, nil, true},
		{"null-exact", request, `{"jsonrpc":"2.0","id":7,"result":null}`, params, `null`, nil, true},
		{"notification-prefix", request, response, params, result, []string{`{"jsonrpc":"2.0","method":"window/logMessage","params":{"message":"x"}}`}, true},
		{"unrelated-response-prefix", request, response, params, result, []string{`{"jsonrpc":"2.0","id":8,"result":null}`}, true},
		{"params-substitution", request, response, `{"item":{"name":"A"}}`, result, nil, false},
		{"result-substitution", request, response, params, `[{}]`, nil, false},
		{"whitespace-is-not-normalized", request, response, strings.ReplaceAll(params, " ", ""), result, nil, false},
		{"result-whitespace-is-not-normalized", request, response, params, strings.ReplaceAll(result, " ", ""), nil, false},
		{"wrong-method", strings.Replace(request, "incomingCalls", "outgoingCalls", 1), response, params, result, nil, false},
		{"wrong-request-ID", strings.Replace(request, `"id":7`, `"id":8`, 1), response, params, result, nil, false},
		{"string-request-ID", strings.Replace(request, `"id":7`, `"id":"7"`, 1), response, params, result, nil, false},
		{"wrong-response-ID", request, strings.Replace(response, `"id":7`, `"id":8`, 1), params, result, nil, false},
		{"string-response-ID", request, strings.Replace(response, `"id":7`, `"id":"7"`, 1), params, result, nil, false},
		{"fractional-response-ID", request, strings.Replace(response, `"id":7`, `"id":7.0`, 1), params, result, nil, false},
		{"null-response-ID", request, strings.Replace(response, `"id":7`, `"id":null`, 1), params, result, nil, false},
		{"error-response", request, `{"jsonrpc":"2.0","id":7,"error":{"code":-1,"message":"no"}}`, params, result, nil, false},
		{"result-and-error-null", request, strings.TrimSuffix(response, "}") + `,"error":null}`, params, result, nil, false},
		{"duplicate-envelope", request, strings.Replace(response, `"id":7`, `"id":7,"id":7`, 1), params, result, nil, false},
		{"duplicate-nested", request, strings.Replace(response, `"name": "B"`, `"name":"B","name":"B"`, 1), params, result, nil, false},
		{"unknown-envelope", request, strings.TrimSuffix(response, "}") + `,"unknown":true}`, params, result, nil, false},
		{"malformed-json", request, strings.TrimSuffix(response, "}"), params, result, nil, false},
		{"wrong-version", request, strings.Replace(response, `"2.0"`, `"1.0"`, 1), params, result, nil, false},
		{"early-matching-result", request, response, params, result, []string{response}, false},
		{"early-matching-error", request, response, params, result, []string{`{"jsonrpc":"2.0","id":7,"error":{"code":-1,"message":"no"}}`}, false},
		{"malformed-prefix", request, response, params, result, []string{`not-json`}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := sessionruntime.PrivateDirectionalRequestObservationV2{Method: "callHierarchy/incomingCalls", RequestID: 7, Generation: 1, Params: []byte(tc.p), Result: []byte(tc.r), RequestFrame: retainedFrameForTest(tc.req)}
			for _, p := range tc.prefixes {
				r.ResponseFrames = append(r.ResponseFrames, retainedFrameForTest(p))
			}
			r.ResponseFrames = append(r.ResponseFrames, retainedFrameForTest(tc.res))
			if got := retainedOriginalFramesMatchV2(r); got != tc.want {
				t.Fatalf("fidelity=%v want=%v", got, tc.want)
			}
		})
	}
	for _, tc := range []struct {
		name  string
		frame []byte
	}{
		{"trailing-frame", append(retainedFrameForTest(response), 'x')},
		{"wrong-content-length", []byte("Content-Length: 1\r\n\r\n" + response)},
		{"duplicate-content-length", []byte(fmt.Sprintf("Content-Length: %d\r\nContent-Length: %d\r\n\r\n%s", len(response), len(response), response))},
		{"oversized-frame", bytes.Repeat([]byte("x"), 65537)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, ok := retainedOriginalFrameV2(tc.frame); ok {
				t.Fatal("invalid frame accepted")
			}
		})
	}
}

func TestRetainedOriginalV2FrameLedgerPure(t *testing.T) {
	const b, o, records = uint64(400000), uint64(12), uint64(2)
	h0, v0, ok := InventoryRetainedHistoryQuoteV1(records, b, o)
	if !ok {
		t.Fatal("baseline quote")
	}
	h, v, ok := InventoryRetainedHistoryQuoteV2(records, b, o, true)
	if !ok {
		t.Fatal("frame quote")
	}
	extra, delta, ok := retainedFrameSupplementV2(b, o)
	if !ok || h != h0+extra {
		t.Fatal("H addition")
	}
	for i := range v {
		if v[i] != v0[i]+delta[i] {
			t.Fatalf("coordinate %d", i)
		}
	}
	if delta[2] != 0 || delta[3] != 0 || delta[5] != 0 || delta[6] != 0 || delta[8] != 0 || delta[10] != 0 || delta[11] != 0 || delta[12] != 0 || delta[13] != 0 {
		t.Fatal("unrelated authority/currency")
	}
	legacy, lv, ok := InventoryRetainedHistoryQuoteV2(records, b, o, false)
	if !ok || legacy != h0 || lv != v0 {
		t.Fatal("V1 recosted")
	}
	for _, tc := range []struct {
		name string
		b, o uint64
	}{{"bytes-overflow", ^uint64(0), 1}, {"objects-overflow", 1, ^uint64(0)}} {
		t.Run(tc.name, func(t *testing.T) {
			if _, _, ok := retainedFrameSupplementV2(tc.b, tc.o); ok {
				t.Fatal("overflow admitted")
			}
		})
	}
	for _, less := range []uint64{0, 1} {
		t.Run(fmt.Sprintf("parser-minus-%d", less), func(t *testing.T) {
			m := retainedHistoryMeterV1{parser: delta[4] - less}
			effects := 0
			err := m.parseEffect(context.Background(), delta[4], func() error { effects++; return nil })
			if less == 0 {
				if err != nil || effects != 1 || m.parser != 0 {
					t.Fatal("exact debit")
				}
			} else if err == nil || effects != 0 || m.parser != delta[4]-1 {
				t.Fatal("effect before funding")
			}
		})
	}
	live, ld, ok := retainedFrameSupplementV2(3*131072, 1)
	if !ok {
		t.Fatal("live supplement")
	}
	before := NewInventoryRetentionProfileV1()
	after := NewInventoryRetentionProfileV2(true)
	if after.ControlBytes != before.ControlBytes+live || after.Bootstrap != before.Bootstrap {
		t.Fatal("control/bootstrap")
	}
	for i := range ld {
		if after.Child[i] != before.Child[i]+ld[i] || after.Allocation[i] != before.Allocation[i]+ld[i] {
			t.Fatal("live quote")
		}
	}
	if _, _, ok := InventoryRetainedBatchQuoteV2(^uint64(0), true); ok {
		t.Fatal("batch overflow")
	}
	if _, _, ok := InventoryRetainedHistoryQuoteV2(1, ^uint64(0), 1, true); ok {
		t.Fatal("history overflow")
	}
}
