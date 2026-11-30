package inventorysuccessor

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"lsp-trace/internal/directionalraw"
	"lsp-trace/internal/lsp"
	"lsp-trace/internal/lspwire"
	"lsp-trace/internal/publication"
	"lsp-trace/internal/referencegrouping"
	"lsp-trace/internal/strictjson"
	"lsp-trace/sessionruntime"
	"reflect"
	"strconv"
)

const OriginalRetainedUnconvertedV2 = "ORIGINAL_RETAINED_UNCONVERTED"
const retainedOriginalEnvelopeSchemaV2 = "lsp-trace.retained-directional-original.v2"
const retainedOriginalMaxBytesV2 = 1 << 20
const retainedBatchSchemaOriginalsV2 = "lsp-trace.inventory-retained-batch.v2"
const retainedPrefixSchemaOriginalsV2 = "lsp-trace.inventory-retained-prefix.v2"

type retainedOriginalBindingV2 struct {
	Policy, RunID, ParentHead, ConfigID string
	BatchOrdinal                        int
}

// Disposition is the immutable retention checkpoint. Any later conversion is
// evidenced separately by family proof/composite references, never by rewriting
// this original or turning its bytes into a live capability.
type retainedOriginalEnvelopeV2 struct {
	Authority           uint64
	Accepted            bool
	Completeness        string
	Schema, Disposition string
	Binding             retainedOriginalBindingV2
	View                sessionruntime.PrivateDirectionalEvidenceViewV2
	Bodies              []retainedOriginalBodyV2
}

type retainedOriginalBodyV2 struct{ Params, Result []byte }

// RawMessage is not byte-preserving under json.Marshal: it compacts JSON.
// Store protocol bodies as explicit byte strings, with one unambiguous source
// per request. Frames, source bytes and observation commitments remain intact.
func retainedEnvelopeFromViewV2(v sessionruntime.PrivateDirectionalEvidenceViewV2, b retainedOriginalBindingV2) (retainedOriginalEnvelopeV2, bool) {
	if len(v.Requests) != 3 {
		return retainedOriginalEnvelopeV2{}, false
	}
	e := retainedOriginalEnvelopeV2{Completeness: "UNKNOWN", Schema: retainedOriginalEnvelopeSchemaV2, Disposition: OriginalRetainedUnconvertedV2, Binding: b, View: v, Bodies: make([]retainedOriginalBodyV2, 3)}
	e.View.Requests = append([]sessionruntime.PrivateDirectionalRequestObservationV2(nil), v.Requests...)
	for i, r := range v.Requests {
		e.Bodies[i] = retainedOriginalBodyV2{Params: r.Params, Result: r.Result}
		e.View.Requests[i].Params = nil
		e.View.Requests[i].Result = nil
	}
	return e, true
}

func (e retainedOriginalEnvelopeV2) directionalView() (sessionruntime.PrivateDirectionalEvidenceViewV2, bool) {
	if len(e.View.Requests) != 3 || len(e.Bodies) != 3 {
		return sessionruntime.PrivateDirectionalEvidenceViewV2{}, false
	}
	v := e.View
	v.Requests = append([]sessionruntime.PrivateDirectionalRequestObservationV2(nil), e.View.Requests...)
	absent := func(raw json.RawMessage) bool { return len(raw) == 0 || bytes.Equal(raw, []byte("null")) }
	for i, b := range e.Bodies {
		if !absent(v.Requests[i].Params) || !absent(v.Requests[i].Result) || len(b.Params) == 0 || len(b.Params) > sessionruntime.PrivateDirectionalEvidenceMaxBytesV2 || len(b.Result) == 0 || len(b.Result) > sessionruntime.PrivateDirectionalEvidenceMaxBytesV2 {
			return sessionruntime.PrivateDirectionalEvidenceViewV2{}, false
		}
		v.Requests[i].Params = json.RawMessage(b.Params)
		v.Requests[i].Result = json.RawMessage(b.Result)
	}
	return v, true
}

func (b retainedOriginalBindingV2) valid() bool {
	// Quarantine the unaccepted candidate before any comparator/transfer work.
	// Preserve the prior implementation below as unaccepted historical source.
	if b.Policy == InventoryOriginalRetentionPolicyV2 {
		return false
	}
	return b.Policy == InventoryOriginalRetentionPolicyV2 && b.RunID != "" && len(b.RunID) <= 128 && hashV2(b.ParentHead) && hashV2("sha256:"+b.ConfigID) && b.BatchOrdinal >= 0 && b.BatchOrdinal < 1<<20
}

// The existing undiscounted per-query retention allocation is consumed once,
// before transfer. V2 replaces the conversion branch; it adds no grant. The
// envelope is capped at 1MiB BEFORE encoding (old originals allow 16MiB).
// Two immutable copies, their readbacks, bounded JSON/query checks, and the
// existing child terminals remain inside the prepaid mixed/bootstrap terms.
// History still counts both directional references and charges every read;
// sharing one content-addressed original is not a funding discount.
func encodeRetainedOriginalV2(v sessionruntime.PrivateDirectionalEvidenceViewV2, b retainedOriginalBindingV2) ([]byte, error) {
	if !b.valid() || !retainedOriginalLinkageV2(v) {
		return nil, ErrPrivateNativeConstructorV2
	}
	e, ok := retainedEnvelopeFromViewV2(v, b)
	if !ok {
		return nil, ErrPrivateNativeConstructorV2
	}
	if _, ok := referencegrouping.PrivateNativeEncodedBoundV2(e, retainedOriginalMaxBytesV2); !ok {
		return nil, ErrPrivateNativeConstructorV2
	}
	raw, err := json.Marshal(e)
	if err != nil || len(raw) > retainedOriginalMaxBytesV2 {
		return nil, ErrPrivateNativeConstructorV2
	}
	return raw, nil
}

// Extracted exact write/readback boundary. This function cannot mint an opaque
// result. Its caller has already retired the runtime slot under a prepaid child
// grant; errors remain failures, never a request to retry or refund that slot.
func storeRetainedOriginalReadbackV2(raw []byte, write func([]byte) (publication.StoredObject, error), read func(publication.StoredObject) ([]byte, error)) (publication.StoredObject, error) {
	ref, err := write(raw)
	if err != nil {
		return publication.StoredObject{}, err
	}
	got, err := read(ref)
	if err != nil || !bytes.Equal(got, raw) {
		return publication.StoredObject{}, ErrPrivateNativeConstructorV2
	}
	return ref, nil
}

func retainedBatchSchemaForPolicyV2(policy string) string {
	switch policy {
	case "":
		return "lsp-trace.inventory-retained-batch.v1"
	case InventoryOriginalRetentionPolicyV2:
		return "" // unsupported unaccepted candidate; never relabel as V1/V3
	case InventoryOriginalRetentionPolicyV3:
		return retainedBatchSchemaOriginalsV3
	}
	return ""
}

// Retained query linkage only: no endpoint lookup, graph construction, proof,
// source widening, or reissuance. Both directions refer to this actual prepare.
func retainedOriginalLinkageV2(v sessionruntime.PrivateDirectionalEvidenceViewV2) bool {
	if len(v.Requests) != 3 {
		return false
	}
	// Admit every byte/count bound before any JSON decoder or frame allocation.
	for _, r := range v.Requests {
		if len(r.Params) == 0 || len(r.Params) > 65536 || len(r.Result) == 0 || len(r.Result) > 65536 {
			return false
		}
		if len(r.RequestFrame) == 0 || len(r.RequestFrame) > 65536 || len(r.ResponseFrames) == 0 || len(r.ResponseFrames) > 32 {
			return false
		}
		total := len(r.RequestFrame)
		for _, frame := range r.ResponseFrames {
			if len(frame) == 0 || len(frame) > 65536 || len(frame) > 131072-total {
				return false
			}
			total += len(frame)
		}
	}
	var items []lsp.CallHierarchyItem
	if json.Unmarshal(v.Requests[0].Result, &items) != nil || len(items) != 1 || items[0].URI != v.Request.URI {
		return false
	}
	methods := [3]string{"textDocument/prepareCallHierarchy", "callHierarchy/incomingCalls", "callHierarchy/outgoingCalls"}
	for i, r := range v.Requests {
		if r.Method != methods[i] || r.RequestID == 0 || r.Generation == 0 || !retainedOriginalFramesMatchV2(r) {
			return false
		}
		if len(r.Observations) < 1+len(r.ResponseFrames) {
			return false
		}
		for j := 0; j <= len(r.ResponseFrames); j++ {
			frame, component := r.RequestFrame, "request-frame"
			if j > 0 {
				frame, component = r.ResponseFrames[j-1], "response-frame"
			}
			o := r.Observations[j]
			if o.Method != r.Method || o.RequestID != r.RequestID || o.Generation != r.Generation || o.Component != component || o.Length != uint64(len(frame)) || o.SHA256 != sha256.Sum256(frame) {
				return false
			}
		}
		last := r.ResponseFrames[len(r.ResponseFrames)-1]
		if r.Wire.RequestLengthPrivate != uint64(len(r.RequestFrame)) || r.Wire.RequestSHA256Private != sha256.Sum256(r.RequestFrame) || r.Wire.ResponseLengthPrivate != uint64(len(last)) || r.Wire.ResponseSHA256Private != sha256.Sum256(last) || r.Wire.ResultLengthPrivate != uint64(len(r.Result)) || r.Wire.ResultSHA256Private != sha256.Sum256(r.Result) {
			return false
		}
		if r.Wire.RequestIDPrivate != r.RequestID || r.Wire.GenerationPrivate != r.Generation {
			return false
		}
		if i > 0 {
			var p struct {
				Item lsp.CallHierarchyItem `json:"item"`
			}
			if json.Unmarshal(r.Params, &p) != nil || !reflect.DeepEqual(p.Item, items[0]) {
				return false
			}
		}
	}
	return true
}

// This is wire fidelity only, not proof replay or endpoint-source authority.
// Match original value bytes (including internal whitespace and literal null),
// never regenerated JSON or semantic equality. Only the final response may
// complete this request; preceding valid unrelated frames remain in order.
func retainedOriginalFramesMatchV2(r sessionruntime.PrivateDirectionalRequestObservationV2) bool {
	id := strconv.FormatUint(r.RequestID, 10)
	request, ok := retainedOriginalFrameV2(r.RequestFrame)
	if !ok || request.Kind() != lspwire.KindRequest || request.Method != r.Method || string(request.ID) != id || !bytes.Equal(request.Params, r.Params) {
		return false
	}
	for i, frame := range r.ResponseFrames {
		message, ok := retainedOriginalFrameV2(frame)
		if !ok {
			return false
		}
		matched := string(message.ID) == id && (message.Kind() == lspwire.KindSuccessResponse || message.Kind() == lspwire.KindErrorResponse)
		if i == len(r.ResponseFrames)-1 {
			if !matched || message.Kind() != lspwire.KindSuccessResponse || !bytes.Equal(message.Result, r.Result) {
				return false
			}
		} else if matched {
			return false
		}
	}
	return len(r.ResponseFrames) > 0
}

// Same bounded framing/strict-envelope contract as privateNativeFrameV2, without
// entering a constructor. Header allocation is bounded by this actual frame,
// not a fresh 64KiB allowance for every tiny frame. No transport is accessed.
func retainedOriginalFrameV2(raw []byte) (lspwire.Message, bool) {
	if len(raw) == 0 || len(raw) > 65536 {
		return lspwire.Message{}, false
	}
	source := bytes.NewReader(raw)
	m, _, _, _, err := lspwire.ReadPrivateBoundedFrame(source, lspwire.Limits{MaxBodyBytes: int64(len(raw)), MaxHeaderBytes: int64(len(raw))}, int64(len(raw)), 0)
	if err != nil || source.Len() != 0 {
		return lspwire.Message{}, false
	}
	at := 0
	for at < len(raw) {
		n := bytes.IndexByte(raw[at:], '\n')
		if n < 0 {
			return lspwire.Message{}, false
		}
		line := raw[at : at+n+1]
		at += n + 1
		if len(bytes.TrimRight(line, "\r\n")) == 0 {
			break
		}
	}
	body := raw[at:]
	fields, err := directionalraw.Fields(body)
	if err != nil || strictjson.RejectDuplicates(body) != nil {
		return lspwire.Message{}, false
	}
	for k := range fields {
		switch k {
		case "jsonrpc", "id", "method", "params", "result", "error":
		default:
			return lspwire.Message{}, false
		}
	}
	// Presence, not decoded zero values: error:null alongside result is invalid.
	_, result := fields["result"]
	_, rpcError := fields["error"]
	_, method := fields["method"]
	_, params := fields["params"]
	if result && rpcError || (result || rpcError) && (method || params) {
		return lspwire.Message{}, false
	}
	return m, true
}

// Pure version mapping, never a permission to publish or process originals.
func InventoryRetainedPrefixSchemaV2(batchSchema string) string {
	switch batchSchema {
	case "lsp-trace.inventory-retained-batch.v1":
		return "lsp-trace.inventory-retained-prefix.v1"
	case retainedBatchSchemaOriginalsV2:
		return "" // unsupported unaccepted candidate
	case retainedBatchSchemaOriginalsV3:
		return retainedPrefixSchemaOriginalsV3
	}
	return ""
}
