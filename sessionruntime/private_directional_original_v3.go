package sessionruntime

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"reflect"
	"strconv"
	"sync/atomic"
	"time"

	"lsp-trace/internal/directionalraw"
	"lsp-trace/internal/lsp"
	"lsp-trace/internal/lspwire"
	"lsp-trace/internal/managedprocess"
)

const PrivateDirectionalFrameBytesV3 = 65536
const PrivateDirectionalExchangeBytesV3 = 2 * PrivateDirectionalFrameBytesV3
const PrivateDirectionalResponseFramesV3 = 32
const PrivateDirectionalSourceBytesV3 = 1 << 20

// PrivateDirectionalOriginalFramesV3 is a storage representation, NOT a live
// capability. Captured fields describe the original acquisition; Requests holds
// the sole protocol payload. No extracted params, results, or result checksum
// is persisted. Observations are historical acquisition observations, not an
// alternative payload or an instruction to trust a decoded cache.
type PrivateDirectionalOriginalFramesV3 struct {
	OperationID string
	StartedAt   time.Time
	Process     managedprocess.Spec
	Session     SessionLeaseRequest
	Request     DirectionalCallHierarchyRequestPrivate
	Metadata    SessionMetadata
	Supply      PrivateDirectionalOriginalSupplyV3
	Requests    []PrivateDirectionalOriginalRequestV3
}

// The original didOpen/didChange supply observation is non-directional captured
// metadata. Store its bytes explicitly so encoding cannot compact it. These are
// not extracted params/result of any of the three directional protocol frames.
type PrivateDirectionalOriginalSupplyV3 struct {
	Classification, SessionID string
	Generation                uint64
	URI                       string
	DocumentVersion           int
	Method                    string
	Content                   []byte
	ObservedSupplyParams      []byte
}

func originalSupplyV3(s DocumentSupply) PrivateDirectionalOriginalSupplyV3 {
	return PrivateDirectionalOriginalSupplyV3{s.Classification, s.SessionID, s.Generation, s.URI, s.DocumentVersion, s.Method, bytes.Clone(s.Content), bytes.Clone(s.Params)}
}
func (s PrivateDirectionalOriginalSupplyV3) documentSupply() DocumentSupply {
	return DocumentSupply{Classification: s.Classification, SessionID: s.SessionID, Generation: s.Generation, URI: s.URI, DocumentVersion: s.DocumentVersion, Method: s.Method, Content: s.Content, Params: s.ObservedSupplyParams}
}
func originalSourceBoundV3(s DocumentSupply) bool {
	return len(s.Content) <= PrivateDirectionalSourceBytesV3 && len(s.Params) <= PrivateDirectionalSourceBytesV3
}

type PrivateDirectionalOriginalRequestV3 struct {
	Ordinal               int
	RequestID, Generation uint64
	RequestFrame          []byte
	ResponseFrames        [][]byte
	Observations          []directionalraw.Observation
}

// PrivateDirectionalFramesFromCapturedV3 copies already captured frames after
// admitting all counts and byte limits. It does not manufacture observations,
// parse protocol fields, or grant acquisition/conversion permission.
func PrivateDirectionalFramesFromCapturedV3(v PrivateDirectionalEvidenceViewV2) (PrivateDirectionalOriginalFramesV3, bool) {
	var f PrivateDirectionalOriginalFramesV3
	if len(v.Requests) != 3 || !originalSourceBoundV3(v.Supply) {
		return f, false
	}
	for _, r := range v.Requests {
		if !directionalFrameBoundsV3(r.RequestFrame, r.ResponseFrames) || len(r.Observations) > 1024 {
			return f, false
		}
	}
	f = PrivateDirectionalOriginalFramesV3{OperationID: v.OperationID, StartedAt: v.StartedAt, Process: v.Process, Session: v.Session, Request: v.Request, Metadata: v.Metadata, Supply: originalSupplyV3(v.Supply)}
	f.Requests = make([]PrivateDirectionalOriginalRequestV3, 3)
	for i, r := range v.Requests {
		out := PrivateDirectionalOriginalRequestV3{Ordinal: r.Ordinal, RequestID: r.RequestID, Generation: r.Generation, RequestFrame: bytes.Clone(r.RequestFrame), Observations: append([]directionalraw.Observation(nil), r.Observations...)}
		out.ResponseFrames = make([][]byte, len(r.ResponseFrames))
		for j, b := range r.ResponseFrames {
			out.ResponseFrames[j] = bytes.Clone(b)
		}
		f.Requests[i] = out
	}
	return f, true
}

func directionalFrameBoundsV3(request []byte, responses [][]byte) bool {
	if len(request) == 0 || len(request) > PrivateDirectionalFrameBytesV3 || len(responses) == 0 || len(responses) > PrivateDirectionalResponseFramesV3 {
		return false
	}
	total := len(request)
	for _, b := range responses {
		if len(b) == 0 || len(b) > PrivateDirectionalFrameBytesV3 || len(b) > PrivateDirectionalExchangeBytesV3-total {
			return false
		}
		total += len(b)
	}
	return true
}

// directionalOriginalMessageV3 uses the existing bounded library reader. Its
// RawMessage values retain original internal whitespace and escapes. Additional
// checks establish exact frame consumption and JSON field presence; an ordinary
// struct decoder alone cannot establish those properties.
func directionalOriginalMessageV3(raw []byte) (lspwire.Message, bool) {
	if len(raw) == 0 || len(raw) > PrivateDirectionalFrameBytesV3 {
		return lspwire.Message{}, false
	}
	input := bytes.NewReader(raw)
	m, _, _, _, err := lspwire.ReadPrivateBoundedFrame(input, lspwire.Limits{MaxBodyBytes: int64(len(raw)), MaxHeaderBytes: int64(len(raw))}, int64(len(raw)), 0)
	if err != nil || input.Len() != 0 {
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
	// One library decode validates syntax, duplicate names at every depth and
	// complete input consumption. Values are disposable; framing and provenance
	// continue to use the original bytes and the bounded reader's RawMessages.
	// Match the prior v1 decoder's invalid-UTF-8 replacement semantics without
	// rewriting retained bytes. Duplicate names remain rejected by the library.
	var fields map[string]jsontext.Value
	if jsonv2.Unmarshal(body, &fields, jsontext.AllowInvalidUTF8(true)) != nil {
		return lspwire.Message{}, false
	}
	for k := range fields {
		switch k {
		case "jsonrpc", "id", "method", "params", "result", "error":
		default:
			return lspwire.Message{}, false
		}
	}
	_, id := fields["id"]
	_, method := fields["method"]
	_, params := fields["params"]
	_, result := fields["result"]
	_, rpcError := fields["error"]
	if _, version := fields["jsonrpc"]; !version {
		return lspwire.Message{}, false
	}
	if method {
		if m.Method == "" || result || rpcError {
			return lspwire.Message{}, false
		}
	} else if !id || result == rpcError || params || rpcError && m.Error == nil {
		return lspwire.Message{}, false
	}
	if id {
		// Captured request IDs are positive integers; unrelated responses may use
		// string IDs or null, but every ID must still be a JSON-RPC scalar ID.
		var value any
		dec := json.NewDecoder(bytes.NewReader(m.ID))
		dec.UseNumber()
		if dec.Decode(&value) != nil {
			return lspwire.Message{}, false
		}
		switch value.(type) {
		case nil, string, json.Number:
		default:
			return lspwire.Message{}, false
		}
	}
	return m, true
}

// DerivePrivateDirectionalOriginalV3 returns a disposable read interface. Every
// protocol decision is made from frames during this call. The caller must fund
// it before entry, including failures and every repeated history reference.
// Historical deadlines are compared elsewhere, never renewed here.
func DerivePrivateDirectionalOriginalV3(f PrivateDirectionalOriginalFramesV3) (PrivateDirectionalEvidenceViewV2, bool) {
	bad := func() (PrivateDirectionalEvidenceViewV2, bool) { return PrivateDirectionalEvidenceViewV2{}, false }
	if len(f.Requests) != 3 || !originalSourceBoundV3(f.Supply.documentSupply()) || f.Request.Line == nil || f.Request.Character == nil || f.Request.Directions != PrivateCallsIncoming|PrivateCallsOutgoing || f.Request.MaxMessages < 1 || f.Request.MaxMessages > PrivateDirectionalResponseFramesV3 || f.Request.MaxBytes < 1 || f.Request.MaxBytes > PrivateDirectionalFrameBytesV3 || f.Request.Deadline.IsZero() || f.Session.SessionID == "" || f.Session.Workspace == "" || f.Request.SessionID != f.Session.SessionID || f.Request.Generation != f.Session.Generation || f.Supply.SessionID != f.Session.SessionID || f.Supply.Generation != f.Session.Generation || f.Supply.URI != f.Request.URI {
		return bad()
	}
	for _, r := range f.Requests {
		if !directionalFrameBoundsV3(r.RequestFrame, r.ResponseFrames) || int64(len(r.RequestFrame)) > f.Request.MaxBytes || len(r.ResponseFrames) > f.Request.MaxMessages || len(r.Observations) > 1024 {
			return bad()
		}
	}
	v := PrivateDirectionalEvidenceViewV2{OperationID: f.OperationID, StartedAt: f.StartedAt, Process: f.Process, Session: f.Session, Request: f.Request, Metadata: f.Metadata, Supply: f.Supply.documentSupply(), Requests: make([]PrivateDirectionalRequestObservationV2, 3)}
	methods := [3]string{"textDocument/prepareCallHierarchy", "callHierarchy/incomingCalls", "callHierarchy/outgoingCalls"}
	for i, r := range f.Requests {
		if r.Ordinal != i || r.RequestID == 0 || r.Generation == 0 || r.Generation != f.Session.Generation {
			return bad()
		}
		for j := 0; j < i; j++ {
			if f.Requests[j].RequestID == r.RequestID {
				return bad()
			}
		}
		request, ok := directionalOriginalMessageV3(r.RequestFrame)
		expected := strconv.FormatUint(r.RequestID, 10)
		if !ok || request.Kind() != lspwire.KindRequest || string(request.ID) != expected || request.Method != methods[i] || len(request.Params) == 0 {
			return bad()
		}
		out := PrivateDirectionalRequestObservationV2{Ordinal: r.Ordinal, Method: request.Method, RequestID: r.RequestID, Generation: r.Generation, Params: request.Params, RequestFrame: r.RequestFrame, ResponseFrames: r.ResponseFrames, Observations: r.Observations}
		for j, b := range r.ResponseFrames {
			if int64(len(b)) > f.Request.MaxBytes {
				return bad()
			}
			response, ok := directionalOriginalMessageV3(b)
			if !ok {
				return bad()
			}
			matched := string(response.ID) == expected && (response.Kind() == lspwire.KindSuccessResponse || response.Kind() == lspwire.KindErrorResponse)
			if j == len(r.ResponseFrames)-1 {
				if !matched || response.Kind() != lspwire.KindSuccessResponse {
					return bad()
				}
				out.Result = response.Result
			} else if matched {
				return bad()
			}
		}
		// Frame acquisition observations remain captured facts. No result checksum
		// supplied by storage participates in the derived interface.
		if len(r.Observations) < 1+len(r.ResponseFrames) {
			return bad()
		}
		for j := 0; j <= len(r.ResponseFrames); j++ {
			frame, component := r.RequestFrame, "request-frame"
			if j > 0 {
				frame, component = r.ResponseFrames[j-1], "response-frame"
			}
			o := r.Observations[j]
			if o.Method != out.Method || o.RequestID != r.RequestID || o.Generation != r.Generation || o.Component != component || o.Length != uint64(len(frame)) || o.SHA256 != sha256.Sum256(frame) {
				return bad()
			}
		}
		last := r.ResponseFrames[len(r.ResponseFrames)-1]
		out.Wire = directionalraw.CompletionMetadataPrivate{RequestIDPrivate: r.RequestID, GenerationPrivate: r.Generation, RequestLengthPrivate: uint64(len(r.RequestFrame)), RequestSHA256Private: sha256.Sum256(r.RequestFrame), ResponseLengthPrivate: uint64(len(last)), ResponseSHA256Private: sha256.Sum256(last), ResultLengthPrivate: uint64(len(out.Result)), ResultSHA256Private: sha256.Sum256(out.Result)}
		v.Requests[i] = out
	}
	var prepare lsp.PrepareCallHierarchyParams
	if json.Unmarshal(v.Requests[0].Params, &prepare) != nil || prepare.TextDocument.URI != f.Request.URI || prepare.Position.Line != *f.Request.Line || prepare.Position.Character != *f.Request.Character {
		return bad()
	}
	var items []lsp.CallHierarchyItem
	if json.Unmarshal(v.Requests[0].Result, &items) != nil || len(items) != 1 || items[0].URI != f.Request.URI {
		return bad()
	}
	for _, r := range v.Requests[1:] {
		var params struct {
			Item lsp.CallHierarchyItem `json:"item"`
		}
		if json.Unmarshal(r.Params, &params) != nil || !directionalOriginalItemEqualV3(params.Item, items[0]) {
			return bad()
		}
	}
	return v, true
}

// Link the selected item without treating Data's presentation as its identity.
// Original raw values remain untouched; these decoded values are disposable.
func directionalOriginalItemEqualV3(a, b lsp.CallHierarchyItem) bool {
	ad, bd := a.Data, b.Data
	a.Data, b.Data = nil, nil
	if !reflect.DeepEqual(a, b) {
		return false
	}
	if len(ad) == 0 || len(bd) == 0 {
		return len(ad) == len(bd)
	}
	var av, bv any
	da, db := json.NewDecoder(bytes.NewReader(ad)), json.NewDecoder(bytes.NewReader(bd))
	da.UseNumber()
	db.UseNumber()
	return da.Decode(&av) == nil && db.Decode(&bv) == nil && reflect.DeepEqual(av, bv)
}

type PrivateRetainedDirectionalOriginalV3 struct {
	state *privateRetainedDirectionalOriginalV3
}
type privateRetainedDirectionalOriginalV3 struct {
	used     atomic.Bool
	frames   PrivateDirectionalOriginalFramesV3
	deadline time.Time
}

func (r PrivateRetainedDirectionalOriginalV3) Take(ctx context.Context) (PrivateDirectionalOriginalFramesV3, error) {
	if r.state == nil || !r.state.used.CompareAndSwap(false, true) || ctx == nil || ctx.Err() != nil || !time.Now().Before(r.state.deadline) {
		return PrivateDirectionalOriginalFramesV3{}, ErrPrivateDiscovery
	}
	return r.state.frames, nil
}

// TakeNativeCallsForRetentionV3 shares the existing nativeTaken retirement. It
// checks captured query supply, not endpoint closure, and cannot grant conversion.
// Its caller prepays copying, derivation and storage BEFORE entering this method.
func (o PrivateDiscoveryOwnedMethods) TakeNativeCallsForRetentionV3(ctx context.Context, index int) (PrivateRetainedDirectionalOriginalV3, error) {
	bad := func() (PrivateRetainedDirectionalOriginalV3, error) {
		return PrivateRetainedDirectionalOriginalV3{}, ErrPrivateDiscovery
	}
	if ctx == nil || ctx.Err() != nil || !o.Available() || index < 0 || index >= 128 || index >= len(o.state.calls) {
		return bad()
	}
	s := o.state
	s.nativeMu.Lock()
	defer s.nativeMu.Unlock()
	if s.nativeTaken[index] {
		return bad()
	}
	s.nativeTaken[index] = true
	v := s.calls[index].view
	if !time.Now().Before(s.deadline) || !originalSourceBoundV3(v.Supply) || !nativeCallsQueryIntegrityV2(s, v) {
		return bad()
	}
	f, ok := PrivateDirectionalFramesFromCapturedV3(v)
	if !ok {
		return bad()
	}
	return PrivateRetainedDirectionalOriginalV3{&privateRetainedDirectionalOriginalV3{frames: f, deadline: s.deadline}}, nil
}
