//go:build darwin || linux

package inventorysuccessor

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"lsp-trace/internal/directionalraw"
	"lsp-trace/sessionruntime"
)

// These authored values test a storage decoder, not runtime origin issuance.
func originalFramesV3Fixture(t *testing.T) (sessionruntime.PrivateDirectionalOriginalFramesV3, retainedOriginalBindingV2) {
	t.Helper()
	position := uint32(0)
	q := sessionruntime.DirectionalCallHierarchyRequestPrivate{URI: "file:///fixture/a.go", SessionID: "fixture-session", Generation: 1, Line: &position, Character: &position, Directions: sessionruntime.PrivateCallsIncoming | sessionruntime.PrivateCallsOutgoing, MaxMessages: 32, MaxBytes: 65536, Deadline: time.Unix(100, 0)}
	v := sessionruntime.PrivateDirectionalEvidenceViewV2{Session: sessionruntime.SessionLeaseRequest{SessionID: q.SessionID, Generation: 1, Workspace: "/fixture"}, Request: q, Supply: sessionruntime.DocumentSupply{URI: q.URI, SessionID: q.SessionID, Generation: 1, DocumentVersion: 1, Content: []byte("func A() {}"), Params: json.RawMessage(` { "textDocument" : {"text":"a\u0062"} } `)}}
	item := `{ "name" : "A", "kind":12, "uri":"file:///fixture/a.go", "range":{"start":{"line":0,"character":0},"end":{"line":0,"character":11}}, "selectionRange":{"start":{"line":0,"character":5},"end":{"line":0,"character":6}}, "data":{"escaped":"a\u0062", "literal":"\\n"} }`
	params := []string{`{ "textDocument":{"uri":"file:///fixture/a.go"}, "position":{"line":0,"character":0} }`, `{ "item" : ` + strings.Replace(item, `"a\u0062"`, `"ab"`, 1) + ` }`, `{"item":` + item + `}`}
	results := []string{"[ " + item + " ]", "null", "[  ]"}
	methods := []string{"textDocument/prepareCallHierarchy", "callHierarchy/incomingCalls", "callHierarchy/outgoingCalls"}
	frame := func(body string) []byte { return []byte(fmt.Sprintf("Content-Length: %d\r\n\r\n%s", len(body), body)) }
	for i, method := range methods {
		id := uint64(i + 1)
		req := frame(fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"method":%q,"params":%s}`, id, method, params[i]))
		notice := frame(`{"jsonrpc":"2.0","method":"window/logMessage","params":{"type":3,"message":"fixture"}}`)
		response := frame(fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"result":%s}`, id, results[i]))
		r := sessionruntime.PrivateDirectionalRequestObservationV2{Ordinal: i, RequestID: id, Generation: 1, RequestFrame: req, ResponseFrames: [][]byte{notice, response}}
		for j, b := range [][]byte{req, notice, response} {
			component := "response-frame"
			if j == 0 {
				component = "request-frame"
			}
			r.Observations = append(r.Observations, directionalraw.Observation{Method: method, RequestID: id, Generation: 1, Component: component, Length: uint64(len(b)), SHA256: sha256.Sum256(b)})
		}
		v.Requests = append(v.Requests, r)
	}
	f, ok := sessionruntime.PrivateDirectionalFramesFromCapturedV3(v)
	if !ok {
		t.Fatal("fixture bounds")
	}
	b := retainedOriginalBindingV2{Policy: InventoryOriginalRetentionPolicyV3, RunID: "fixture", ParentHead: "sha256:" + strings.Repeat("a", 64), ConfigID: strings.Repeat("b", 64)}
	return f, b
}

func TestRetainedOriginalV3RepresentationPure(t *testing.T) {
	f, b := originalFramesV3Fixture(t)
	raw, v, err := encodeRetainedOriginalV3(f, b)
	if err != nil {
		t.Fatal(err)
	}
	var shape map[string]json.RawMessage
	if json.Unmarshal(raw, &shape) != nil || shape["Frames"] == nil || shape["View"] != nil || shape["Bodies"] != nil {
		t.Fatal("P1 frame-only envelope")
	}
	var stored struct {
		Frames struct{ Requests []map[string]json.RawMessage }
	}
	if json.Unmarshal(raw, &stored) != nil || len(stored.Frames.Requests) != 3 {
		t.Fatal("P1 triplet shape")
	}
	for _, r := range stored.Frames.Requests {
		for _, key := range []string{"Params", "Result", "Bodies", "Wire", "Method", "ResultSHA256Private", "ResultLengthPrivate"} {
			if _, present := r[key]; present {
				t.Fatalf("P1 stored extraction %s", key)
			}
		}
		if r["RequestFrame"] == nil || r["ResponseFrames"] == nil {
			t.Fatal("P1 frames absent")
		}
	}
	got, err := decodeRetainedOriginalV3(context.Background(), raw, b)
	if err != nil {
		t.Fatal(err)
	}
	for i := range v.Requests {
		if !bytes.Equal(v.Requests[i].Params, got.Requests[i].Params) || !bytes.Equal(v.Requests[i].Result, got.Requests[i].Result) {
			t.Fatal("P2 raw value roundtrip", i)
		}
		if !bytes.Equal(f.Requests[i].RequestFrame, got.Requests[i].RequestFrame) {
			t.Fatal("P2 request frame roundtrip")
		}
		if !reflect.DeepEqual(f.Requests[i].ResponseFrames, got.Requests[i].ResponseFrames) {
			t.Fatal("P2 all response frames roundtrip", i)
		}
		if !reflect.DeepEqual(f.Requests[i].Observations, got.Requests[i].Observations) {
			t.Fatal("P2 all observations roundtrip", i)
		}
	}
	if !bytes.Equal(got.Supply.Params, f.Supply.ObservedSupplyParams) {
		t.Fatal("P4 exact supply observation")
	}
	if string(got.Requests[1].Result) != "null" || string(got.Requests[2].Result) != "[  ]" || !bytes.Contains(got.Requests[0].Result, []byte(`"escaped":"a\u0062"`)) {
		t.Fatal("P2 formatting/null/escape")
	}
	if retainedBatchSchemaForPolicyV2(InventoryOriginalRetentionPolicyV3) != retainedBatchSchemaOriginalsV3 || InventoryRetainedPrefixSchemaV2(retainedBatchSchemaOriginalsV3) != retainedPrefixSchemaOriginalsV3 {
		t.Fatal("P7 version dispatch")
	}
	if retainedBatchSchemaForPolicyV2("unknown") != "" || InventoryRetainedPrefixSchemaV2("unknown") != "" {
		t.Fatal("P7 unsupported version")
	}
	t.Log("P1 PASS: directional records contain frames and no stored extracted payload")
	t.Log("P2 PASS: raw values retain internal formatting, escapes and null")
}

func TestRetainedOriginalV3DecodeRefusalsPure(t *testing.T) {
	cases := []struct {
		name   string
		change func(*sessionruntime.PrivateDirectionalOriginalFramesV3)
	}{
		{"different-selected-data", func(f *sessionruntime.PrivateDirectionalOriginalFramesV3) {
			r := &f.Requests[1]
			r.RequestFrame = bytes.Replace(r.RequestFrame, []byte(`"ab"`), []byte(`"ac"`), 1)
			r.Observations[0].SHA256 = sha256.Sum256(r.RequestFrame)
		}},
		{"query-generation", func(f *sessionruntime.PrivateDirectionalOriginalFramesV3) { f.Request.Generation++ }},
		{"query-source-uri", func(f *sessionruntime.PrivateDirectionalOriginalFramesV3) { f.Supply.URI += "x" }},
		{"captured-message-limit", func(f *sessionruntime.PrivateDirectionalOriginalFramesV3) { f.Request.MaxMessages = 1 }},
		{"captured-byte-limit", func(f *sessionruntime.PrivateDirectionalOriginalFramesV3) { f.Request.MaxBytes = 32 }},
		{"source-bound", func(f *sessionruntime.PrivateDirectionalOriginalFramesV3) {
			f.Supply.Content = make([]byte, sessionruntime.PrivateDirectionalSourceBytesV3+1)
		}},
		{"supply-observation-bound", func(f *sessionruntime.PrivateDirectionalOriginalFramesV3) {
			f.Supply.ObservedSupplyParams = make([]byte, sessionruntime.PrivateDirectionalSourceBytesV3+1)
		}},
		{"incomplete-frame", func(f *sessionruntime.PrivateDirectionalOriginalFramesV3) {
			r := &f.Requests[0]
			r.RequestFrame = r.RequestFrame[:len(r.RequestFrame)-1]
		}},
		{"trailing-frame", func(f *sessionruntime.PrivateDirectionalOriginalFramesV3) {
			f.Requests[0].RequestFrame = append(f.Requests[0].RequestFrame, 'x')
		}},
		{"triplet-order", func(f *sessionruntime.PrivateDirectionalOriginalFramesV3) {
			f.Requests[1], f.Requests[2] = f.Requests[2], f.Requests[1]
		}},
		{"expected-id", func(f *sessionruntime.PrivateDirectionalOriginalFramesV3) { f.Requests[1].RequestID = 42 }},
		{"early-completion", func(f *sessionruntime.PrivateDirectionalOriginalFramesV3) {
			r := &f.Requests[1]
			r.ResponseFrames[0] = r.ResponseFrames[1]
		}},
		{"missing-final", func(f *sessionruntime.PrivateDirectionalOriginalFramesV3) {
			r := &f.Requests[1]
			r.ResponseFrames = r.ResponseFrames[:1]
		}},
		{"oversize-frame", func(f *sessionruntime.PrivateDirectionalOriginalFramesV3) {
			f.Requests[0].RequestFrame = make([]byte, sessionruntime.PrivateDirectionalFrameBytesV3+1)
		}},
		{"too-many-frames", func(f *sessionruntime.PrivateDirectionalOriginalFramesV3) {
			f.Requests[0].ResponseFrames = make([][]byte, 33)
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f, b := originalFramesV3Fixture(t)
			baseline, _, err := encodeRetainedOriginalV3(f, b)
			if err != nil {
				t.Fatal("P3 valid baseline encode", err)
			}
			if _, err := decodeRetainedOriginalV3(context.Background(), baseline, b); err != nil {
				t.Fatal("P3 valid baseline decode", err)
			}
			tc.change(&f)
			if _, _, err := encodeRetainedOriginalV3(f, b); err == nil {
				t.Fatal("P3 malformed original accepted")
			}
		})
	}
	t.Run("policy-binding", func(t *testing.T) {
		f, b := originalFramesV3Fixture(t)
		raw, _, err := encodeRetainedOriginalV3(f, b)
		if err != nil {
			t.Fatal(err)
		}
		b.BatchOrdinal++
		if _, err = decodeRetainedOriginalV3(context.Background(), raw, b); err == nil {
			t.Fatal("P4 other batch accepted")
		}
	})
	t.Run("unsupported-schema", func(t *testing.T) {
		f, b := originalFramesV3Fixture(t)
		raw, _, err := encodeRetainedOriginalV3(f, b)
		if err != nil {
			t.Fatal(err)
		}
		raw = bytes.Replace(raw, []byte(retainedOriginalEnvelopeSchemaV3), []byte("lsp-trace.retained-directional-original.v99"), 1)
		if _, err = decodeRetainedOriginalV3(context.Background(), raw, b); err == nil {
			t.Fatal("P7 unknown version accepted")
		}
	})
}

func TestRetainedOriginalV3PolicyMarkerPure(t *testing.T) {
	p := &InventoryLinuxConfigV1{OriginalRetention: InventoryOriginalRetentionPolicyV3}
	legacy := &InventoryLinuxStateV1{}
	current := &InventoryLinuxStateV1{OriginalRetention: InventoryOriginalRetentionPolicyV3}
	if !originalRetentionStateMatchesV3(nil, p) || originalRetentionStateMatchesV3(legacy, p) || !originalRetentionStateMatchesV3(current, p) || originalRetentionStateMatchesV3(current, nil) || !originalRetentionStateMatchesV3(legacy, nil) {
		t.Fatal("P6 policy/marker mismatch")
	}
	if linuxLegacyConfigV1(retainedConfigV1{LinuxPolicy: p}).LinuxPolicy != p || linuxLegacyConfigV1(retainedConfigV1{LinuxPolicy: &InventoryLinuxConfigV1{OriginalRetention: InventoryOriginalRetentionPolicyV2}}).LinuxPolicy != nil {
		t.Fatal("P8 legacy projection")
	}
}
func TestRetainedOriginalV3FundingPure(t *testing.T) {
	p := &InventoryLinuxConfigV1{OriginalRetention: InventoryOriginalRetentionPolicyV3}
	h, v, ok := retainedOriginalSupplementV3(retainedOriginalMaxBytesV3, 1)
	if !ok || h == 0 || v[0] != h || v[7] != 32*h {
		t.Fatal("P11 checked quote")
	}
	for _, coordinate := range []int{0, 1, 2, 4, 7, 9} {
		var edge [14]uint64
		edge[coordinate] = ^uint64(0)
		if _, _, ok := addOriginalQuoteV3(0, edge, true, 1, 1); ok {
			t.Fatal("P12 changed-coordinate overflow", coordinate)
		}
	}
	lo, hi := uint64(0), ^uint64(0)
	for lo < hi {
		mid := lo + (hi-lo)/2 + 1
		if _, _, ok := retainedOriginalSupplementV3(mid, 1); ok {
			lo = mid
		} else {
			hi = mid - 1
		}
	}
	if _, _, ok := retainedOriginalSupplementV3(lo, 1); !ok {
		t.Fatal("P12 exact representable boundary")
	}
	if _, _, ok := retainedOriginalSupplementV3(lo+1, 1); ok {
		t.Fatal("P12 one beyond representable boundary")
	}
	sh, sv, _ := retainedOriginalSupplementV3(4096, 2)
	bh, bv, bok := InventoryRetainedHistoryQuoteV1(2, 4096, 2)
	hh, hv, hok := InventoryRetainedHistoryQuoteForPolicyV3(2, 4096, 2, p)
	if !bok || !hok || hh != bh+sh {
		t.Fatal("P11 repeated history funding")
	}
	for i := range hv {
		if hv[i] != bv[i]+sv[i] {
			t.Fatal("P11 history coordinate", i)
		}
	}
	for _, pair := range [][2]uint64{{^uint64(0), 1}, {1, ^uint64(0)}, {^uint64(0) / 32, 1}} {
		if _, _, ok := retainedOriginalSupplementV3(pair[0], pair[1]); ok {
			t.Fatal("P12 overflow accepted")
		}
	}
	for _, q := range []uint64{0, 129, ^uint64(0)} {
		if _, _, ok := InventoryRetainedBatchQuoteForPolicyV3(q, p); ok {
			t.Fatal("P12 query bound")
		}
	}
	_, base, ok := InventoryRetainedBatchQuoteV1(1)
	if !ok {
		t.Fatal("baseline quote")
	}
	_, total, ok := InventoryRetainedBatchQuoteForPolicyV3(1, p)
	if !ok {
		t.Fatal("V3 quote")
	}
	for i, n := range v {
		if total[i] != base[i]+n {
			t.Fatal("P11 coordinate", i)
		}
	}
	if _, _, ok := InventoryRetainedHistoryQuoteForPolicyV3(1, ^uint64(0), 1, p); ok {
		t.Fatal("P12 history overflow")
	}
	if _, _, ok := InventoryRetainedInspectionQuoteForPolicyV3(1, ^uint64(0), 1, p); ok {
		t.Fatal("P12 inspection overflow")
	}
	if _, _, ok := InventoryRetainedBatchQuoteForPolicyV3(1, &InventoryLinuxConfigV1{OriginalRetention: "unknown"}); ok {
		t.Fatal("P7 unknown policy quote")
	}
}
