package sessionruntime

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"reflect"
	"sync/atomic"
	"time"

	"lsp-trace/internal/lsp"
)

// PrivateRetainedDirectionalOriginalV2 conveys actual origin, not conversion or
// graph authority. Only the completed runtime owner can mint it. JSON, copied
// descriptors, and equal session labels cannot create a live token. This is a
// same-process ownership contract, not a boundary against hostile Go code.
type PrivateRetainedDirectionalOriginalV2 struct {
	state *privateRetainedDirectionalOriginalV2
}
type privateRetainedDirectionalOriginalV2 struct {
	used     atomic.Bool
	view     PrivateDirectionalEvidenceViewV2
	deadline time.Time
}

// Take retires all copies before delivery, including failure. Downstream must
// fund serialization and immutable write/readback BEFORE requesting the token.
// The returned original is not input authority for the native proof APIs.
func (r PrivateRetainedDirectionalOriginalV2) Take(ctx context.Context) (PrivateDirectionalEvidenceViewV2, error) {
	if r.state == nil || !r.state.used.CompareAndSwap(false, true) {
		return PrivateDirectionalEvidenceViewV2{}, ErrPrivateDiscovery
	}
	s := r.state
	if ctx == nil || ctx.Err() != nil || !time.Now().Before(s.deadline) {
		return PrivateDirectionalEvidenceViewV2{}, ErrPrivateDiscovery
	}
	return s.view, nil
}

// NativeCallsSourceClosedV2 is bounded branch-selection metadata only. The old
// TakeNativeCalls still performs its unchanged guard and one-shot transfer when
// this reports true. A false result does not authorize retention by itself.
func (o PrivateDiscoveryOwnedMethods) NativeCallsSourceClosedV2(ctx context.Context, index int) bool {
	if ctx == nil || ctx.Err() != nil || !o.Available() || index < 0 || index >= 128 || index >= len(o.state.calls) {
		return false
	}
	s := o.state
	s.nativeMu.Lock()
	defer s.nativeMu.Unlock()
	if s.nativeTaken[index] {
		return false
	}
	v := s.calls[index].view
	if !nativeCallsQueryIntegrityV2(s, v) || len(v.Requests) != 3 || len(v.Requests[1].Result) > PrivateDirectionalEvidenceMaxBytesV2 || len(v.Requests[2].Result) > PrivateDirectionalEvidenceMaxBytesV2 {
		return false
	}
	var incoming []struct {
		From lsp.CallHierarchyItem `json:"from"`
	}
	var outgoing []struct {
		To lsp.CallHierarchyItem `json:"to"`
	}
	if json.Unmarshal(v.Requests[1].Result, &incoming) != nil || json.Unmarshal(v.Requests[2].Result, &outgoing) != nil {
		return false
	}
	for _, c := range incoming {
		if s.sources[c.From.URI] == nil {
			return false
		}
	}
	for _, c := range outgoing {
		if s.sources[c.To.URI] == nil {
			return false
		}
	}
	return true
}

// Query integrity is independent of endpoint closure. The documentSymbol
// observation supplies a captured digest, not another mutable content alias.
// The bounded scan uses only this operation's already supplied documents.
func nativeCallsQueryIntegrityV2(s *privateDiscoveryOwnedMethods, v PrivateDirectionalEvidenceViewV2) bool {
	q := v.Request
	source := s.sources[q.URI]
	if source == nil || q.SessionID != s.sessionID || q.Generation != s.generation || v.Session.SessionID != s.sessionID || v.Session.Generation != s.generation || v.Session.Workspace != s.workspace || !q.Deadline.Equal(s.deadline) || q.Line == nil || q.Character == nil || source.URI != q.URI || source.SessionID != s.sessionID || source.Generation != s.generation || !reflect.DeepEqual(*source, v.Supply) {
		return false
	}
	digest := fmt.Sprintf("sha256:%x", sha256.Sum256(source.Content))
	for _, p := range s.pairs {
		if p.Method == "textDocument/documentSymbol" && p.Source != nil && p.Source.URI == q.URI && p.Source.Version == source.DocumentVersion && p.Source.SHA256 == digest && p.SessionID == s.sessionID && p.Generation == s.generation && p.Key.Generation == s.generation && p.Key.ID != 0 {
			return true
		}
	}
	return false
}

// TakeNativeCallsForRetentionV2 shares retirement with TakeNativeCalls. It
// neither retries a failed old transfer nor admits endpoint source context.
// Query-source integrity is required even when endpoint closure is unavailable.
func (o PrivateDiscoveryOwnedMethods) TakeNativeCallsForRetentionV2(ctx context.Context, index int) (PrivateRetainedDirectionalOriginalV2, error) {
	bad := func() (PrivateRetainedDirectionalOriginalV2, error) {
		return PrivateRetainedDirectionalOriginalV2{}, ErrPrivateDiscovery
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
	q := v.Request
	if !nativeCallsQueryIntegrityV2(s, v) {
		return bad()
	}
	source := s.sources[q.URI]
	if q.Directions != PrivateCallsIncoming|PrivateCallsOutgoing || len(v.Requests) != 3 || !q.Deadline.Equal(s.deadline) || !time.Now().Before(s.deadline) || v.Session.SessionID != s.sessionID || v.Session.Generation != s.generation || v.Session.Workspace != s.workspace || q.SessionID != s.sessionID || q.Generation != s.generation || q.Line == nil || q.Character == nil || source == nil || source.URI != q.URI || source.SessionID != s.sessionID || source.Generation != s.generation || !reflect.DeepEqual(*source, v.Supply) {
		return bad()
	}
	var prepare lsp.PrepareCallHierarchyParams
	if len(v.Requests[0].Params) > PrivateDirectionalEvidenceMaxBytesV2 || json.Unmarshal(v.Requests[0].Params, &prepare) != nil || prepare.TextDocument.URI != q.URI || prepare.Position.Line != *q.Line || prepare.Position.Character != *q.Character {
		return bad()
	}
	var items []lsp.CallHierarchyItem
	if len(v.Requests[0].Result) > PrivateDirectionalEvidenceMaxBytesV2 || json.Unmarshal(v.Requests[0].Result, &items) != nil || len(items) != 1 || items[0].URI != q.URI {
		return bad()
	}
	for i, method := range []string{"textDocument/prepareCallHierarchy", "callHierarchy/incomingCalls", "callHierarchy/outgoingCalls"} {
		r := v.Requests[i]
		if r.Ordinal != i || r.Method != method || r.RequestID == 0 || r.Generation != s.generation || r.Wire.RequestIDPrivate != r.RequestID || r.Wire.GenerationPrivate != r.Generation || len(r.Params) > PrivateDirectionalEvidenceMaxBytesV2 || len(r.Result) > PrivateDirectionalEvidenceMaxBytesV2 {
			return bad()
		}
		for j := 0; j < i; j++ {
			if v.Requests[j].RequestID == r.RequestID {
				return bad()
			}
		}
		if i > 0 {
			var p struct {
				Item lsp.CallHierarchyItem `json:"item"`
			}
			if json.Unmarshal(r.Params, &p) != nil || !reflect.DeepEqual(p.Item, items[0]) {
				return bad()
			}
		}
	}
	return PrivateRetainedDirectionalOriginalV2{&privateRetainedDirectionalOriginalV2{view: v, deadline: s.deadline}}, nil
}
