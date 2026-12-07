package sessionruntime

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"lsp-trace/internal/acquisition"
	"lsp-trace/internal/lsp"
	"lsp-trace/internal/lspwire"
	"time"
)

// A single completed owner transaction; never reinterpret as a legacy directional triplet.
type folderSliceExchange struct {
	session        string
	key            lspwire.RequestKey
	method         string
	params, result json.RawMessage
	source         *DocumentSupply
}

// FolderSliceClient uses the coordinator's typed codec; no raw transport or manager is exported.
func (s *PrivateDiscoverySession) FolderSliceClient() acquisition.Client {
	return acquisition.WithDocumentSupply(acquisition.NewWireClient(s.folderSliceExchange), s.folderRetainedSupply)
}

// Only exposes supplies already admitted and paid for during this same discovery window.
func (s *PrivateDiscoverySession) folderRetainedSupply(ctx context.Context, ac acquisition.AcquisitionContext, l acquisition.Locator) (acquisition.Supply, error) {
	c := s.client
	w := c.w
	if ctx == nil || ctx.Err() != nil || privateDiscoveryFrom(ctx) != w || s.isClosed() || !time.Now().Before(c.deadline) || ac.SessionID != c.id || ac.Generation != c.generation || ac.PositionEncoding != c.metadata.PositionEncoding || !s.admitURI(l.URI, l.LanguageID, true) {
		return acquisition.Supply{}, ErrPrivateDiscovery
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.failed || w.ownedReleased || w.ownedMethods == nil {
		return acquisition.Supply{}, ErrPrivateDiscovery
	}
	src := w.ownedMethods.sources[l.URI]
	if src == nil || src.SessionID != c.id || src.Generation != c.generation || src.URI != l.URI {
		return acquisition.Supply{}, ErrPrivateDiscovery
	}
	n := uint64(len(src.Content)+len(src.Params)+len(src.URI)+len(src.SessionID)+4096) * 8
	if !w.reserveLocked(PrivateDiscoveryAccounting, privateDiscoveryCharge{&w.remaining.RetainedBytes, n}, privateDiscoveryCharge{&w.remaining.Work, n}) {
		return acquisition.Supply{}, ErrPrivateDiscovery
	}
	raw, err := json.Marshal(src)
	return acquisition.Supply{URI: l.URI, LanguageID: l.LanguageID, Observation: raw}, err
}

// FolderLocation issues only definition/references on an existing supplied member.
// It retains the original on the ordinary grouping owner as well as returning
// the same keyed transaction for immediate coordinator interpretation.
func (s *PrivateDiscoverySession) FolderLocation(ctx context.Context, ac acquisition.AcquisitionContext, source OwnedDocumentBinding, method string, pos lsp.Position, bytesLimit, messages int) (OwnedMethodPair, error) {
	var zero OwnedMethodPair
	c := s.client
	w := c.w
	if ctx == nil || ctx.Err() != nil || privateDiscoveryFrom(ctx) != w || s.isClosed() || ac.SessionID != c.id || ac.Generation != c.generation || ac.PositionEncoding != c.metadata.PositionEncoding || !s.admitURI(source.URI, "", true) || bytesLimit < 1 || messages < 1 {
		return zero, ErrPrivateDiscovery
	}
	dl, ok := ctx.Deadline()
	if !ok || dl.After(c.deadline) {
		dl = c.deadline
	}
	if !time.Now().Before(dl) {
		return zero, ErrPrivateDiscovery
	}
	p := privateDiscoveryRelationPosition{TextDocument: lsp.TextDocumentIdentifier{URI: source.URI}, Position: pos}
	switch method {
	case "textDocument/definition":
		if !s.SupportsDefinitions() {
			return zero, ErrPrivateDiscovery
		}
	case "textDocument/references":
		if !s.SupportsReferences() {
			return zero, ErrPrivateDiscovery
		}
		p.Context = &privateDiscoveryReferenceContext{}
	default:
		return zero, ErrPrivateDiscovery
	}
	params, err := json.Marshal(p)
	if err != nil {
		return zero, err
	}
	w.mu.Lock()
	if w.failed || w.ownedReleased || w.ownedMethods == nil {
		w.mu.Unlock()
		return zero, ErrPrivateDiscovery
	}
	b := min(uint64(bytesLimit), uint64(1<<20), w.limits.FrameBytes, w.remaining.ResponseBytes)
	m := min(uint64(messages), uint64(64), w.remaining.Messages)
	w.mu.Unlock()
	if b == 0 || m == 0 {
		return zero, ErrPrivateDiscovery
	}
	req := RoundTripRequest{SessionID: c.id, Generation: c.generation, Deadline: c.deadline, Method: method, Params: params, MaxBytes: int64(b), MaxMessages: int(m)}
	if !w.quoteOwnedMethod(&req, source.URI) || req.ExpectedOwnedDocument == nil || *req.ExpectedOwnedDocument != source {
		return zero, ErrPrivateDiscovery
	}
	r := c.m.RoundTrip(ctx, req)
	if r.Failure != "" || r.ServerError != nil || !w.retainOwnedMethod(req, r) {
		return zero, ErrPrivateDiscovery
	}
	pair, ok := r.CompletedOwnedMethodPair()
	if !ok {
		return zero, ErrPrivateDiscovery
	}
	return pair, nil
}
func (s *PrivateDiscoverySession) folderSliceExchange(ctx context.Context, q acquisition.WireRequest) (json.RawMessage, error) {
	c := s.client
	w := c.w
	if ctx == nil || ctx.Err() != nil || privateDiscoveryFrom(ctx) != w || s.isClosed() || !time.Now().Before(c.deadline) || q.Context.SessionID != c.id || q.Context.Generation != c.generation || q.Context.PositionEncoding != c.metadata.PositionEncoding || len(q.Params) > 64<<10 || q.MaxBytes < 1 || q.MaxMessages < 1 {
		return nil, ErrPrivateDiscovery
	}
	var uri string
	var direction PrivateCallDirections
	switch q.Method {
	case "textDocument/documentSymbol", "textDocument/prepareCallHierarchy":
		var p struct {
			TextDocument lsp.TextDocumentIdentifier `json:"textDocument"`
		}
		if json.Unmarshal(q.Params, &p) != nil {
			return nil, ErrPrivateDiscovery
		}
		uri = p.TextDocument.URI
	case "callHierarchy/outgoingCalls", "callHierarchy/incomingCalls":
		var p struct {
			Item lsp.CallHierarchyItem `json:"item"`
		}
		if json.Unmarshal(q.Params, &p) != nil || !boundedPrivateDiscoveryItem(p.Item) {
			return nil, ErrPrivateDiscovery
		}
		uri = p.Item.URI
		direction = PrivateCallsOutgoing
		if q.Method == "callHierarchy/incomingCalls" {
			direction = PrivateCallsIncoming
		}
	default:
		return nil, ErrPrivateDiscovery
	}
	if !s.admitURI(uri, "", true) || (q.Method == "textDocument/documentSymbol" && !c.metadata.DocumentSymbolSupport) || (q.Method != "textDocument/documentSymbol" && !c.metadata.CallHierarchySupport) {
		return nil, ErrPrivateDiscovery
	}
	w.mu.Lock()
	owned := w.ownedMethods
	if w.failed || w.ownedReleased || owned == nil || owned.directions&direction != direction || len(owned.sliceExchanges) >= 128 {
		w.mu.Unlock()
		return nil, ErrPrivateDiscovery
	}
	src := owned.sources[uri]
	if src == nil || src.SessionID != c.id || src.Generation != c.generation {
		w.mu.Unlock()
		return nil, ErrPrivateDiscovery
	}
	maxBytes := min(uint64(q.MaxBytes), w.limits.FrameBytes, w.remaining.ResponseBytes)
	maxMessages := min(uint64(q.MaxMessages), w.remaining.Messages)
	size := maxBytes + uint64(len(q.Params)) + 4096
	ok := maxBytes > 0 && maxMessages > 0 && w.reserveLocked(PrivateDiscoveryAccounting, privateDiscoveryCharge{&w.remaining.RetainedBytes, 64 * size}, privateDiscoveryCharge{&w.remaining.Work, 128 * size})
	w.mu.Unlock()
	if !ok {
		return nil, ErrPrivateDiscovery
	}
	// RoundTrip quotes Requests on this exact window before writing and matches the reply to the request key.
	req := RoundTripRequest{SessionID: c.id, Generation: c.generation, Deadline: c.deadline, Method: q.Method, Params: q.Params, MaxBytes: int64(maxBytes), MaxMessages: int(maxMessages)}
	if supply, ok := acquisition.DefinitionPrepareSource(ctx); ok {
		var d DocumentSupply
		if q.Method != "textDocument/prepareCallHierarchy" || json.Unmarshal(supply.Observation, &d) != nil || d.URI != uri || d.SessionID != c.id || d.Generation != c.generation || d.DocumentVersion != src.DocumentVersion || !bytes.Equal(d.Content, src.Content) {
			return nil, ErrPrivateDiscovery
		}
		req.ExpectedOwnedDocument = &OwnedDocumentBinding{URI: uri, Version: d.DocumentVersion, SHA256: fmt.Sprintf("sha256:%x", sha256.Sum256(src.Content))}
	}
	r := c.m.RoundTrip(ctx, req)
	if r.Failure != "" || r.ServerError != nil || r.Key.ID == 0 || r.Key.Generation != c.generation || len(r.Result) == 0 {
		return nil, ErrPrivateDiscovery
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if ctx.Err() != nil || w.failed || w.ownedReleased || owned.sources[uri] != src || len(owned.sliceExchanges) >= 128 {
		return nil, ErrPrivateDiscovery
	}
	owned.sliceExchanges = append(owned.sliceExchanges, folderSliceExchange{c.id, r.Key, q.Method, bytes.Clone(q.Params), bytes.Clone(r.Result), src})
	return r.Result, nil
}
