package sessionruntime

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"lsp-trace/internal/acquisition"
	"lsp-trace/internal/lsp"
	"lsp-trace/internal/lspwire"
	"lsp-trace/internal/prepareselector"
	"math"
	"time"
	"unsafe"
)

// admitsSliceExchange checks count policy only; ownership, work and byte
// admission remain the responsibility of the exchange operation.
func (w *privateDiscoveryWindow) admitsSliceExchange(retained int) bool {
	if w.frozenCensusTraffic {
		return retained < math.MaxInt
	}
	return retained < 128
}

// A single completed owner transaction; never reinterpret as a legacy directional triplet.
type folderSliceExchange struct {
	session        string
	key            lspwire.RequestKey
	method         string
	params, result json.RawMessage
	source         *DocumentSupply
}

func (s *PrivateDiscoverySession) FolderAcquisitionContext() acquisition.AcquisitionContext {
	c := s.client
	return acquisition.AcquisitionContext{ID: c.id, SessionID: c.id, Generation: c.generation, PositionEncoding: c.metadata.PositionEncoding}
}

// FolderDiscoveryPrepare selects roots without eagerly issuing either CALLS direction.
func (s *PrivateDiscoverySession) FolderDiscoveryPrepare(ctx context.Context, p lsp.PrepareCallHierarchyParams) ([]lsp.CallHierarchyItem, error) {
	return s.folderDiscoveryPrepare(ctx, p, decodeFolderPrepare)
}

// FolderPrepareDecision keeps the decoded reply local to the direct selector.
func (s *PrivateDiscoverySession) FolderPrepareDecision(ctx context.Context, p lsp.PrepareCallHierarchyParams, match func(lsp.CallHierarchyItem) bool) (prepareselector.Decision, error) {
	items, err := s.FolderDiscoveryPrepare(ctx, p)
	if err != nil {
		return 0, err
	}
	return prepareselector.Decide(items, match), nil
}

func (s *PrivateDiscoverySession) folderDiscoveryPrepare(ctx context.Context, p lsp.PrepareCallHierarchyParams, decode func(json.RawMessage) ([]lsp.CallHierarchyItem, error)) ([]lsp.CallHierarchyItem, error) {
	raw, e := json.Marshal(p)
	if e != nil {
		return nil, e
	}
	r, e := s.folderSliceExchange(ctx, directSelector, acquisition.WireRequest{Context: s.FolderAcquisitionContext(), Method: "textDocument/prepareCallHierarchy", Params: raw, MaxBytes: 65536, MaxMessages: 4})
	if e != nil {
		return nil, e
	}
	return decode(r)
}

func decodeFolderPrepare(r json.RawMessage) ([]lsp.CallHierarchyItem, error) {
	var items []lsp.CallHierarchyItem
	e := json.Unmarshal(r, &items)
	return items, e
}

// RunFolderMixed retains the coordinator result by transfer, not reconstruction.
// The result is released once, only through the completed discovery owner.
func (s *PrivateDiscoverySession) RunFolderMixed(ctx context.Context, q acquisition.Request, probe acquisition.DefinitionProbePrivate) error {
	return s.runFolderMixed(ctx, q, probe, claimedDocumentWriter(ctx))
}

// Ordinary callers cannot opt into detached evidence before partition receipts
// cover the durable references. Keep the alternate supplier inside this package.
type scheduledCensusKey struct{}
type scheduledCensus struct {
	owner  *PrivateDiscoverySession
	issued map[string]censusProbeScope
}

func (s *PrivateDiscoverySession) runFolderMixed(ctx context.Context, q acquisition.Request, probe acquisition.DefinitionProbePrivate, store *censusDocumentWriter) (err error) {
	w := s.client.w
	var delivery censusDelivery
	check := "mixed_request_validation"
	defer func() {
		if err != nil && w.frozenCensusTraffic {
			w.mu.Lock()
			defer w.mu.Unlock()
			if !w.refusal.Valid() && w.firstMixedCheck == "" {
				w.firstMixedCheck = check
				w.firstDelivery = delivery
			}
		}
	}()
	if store != nil && !w.frozenCensusTraffic {
		return ErrPrivateDiscovery
	}
	if ctx == nil || ctx.Err() != nil || privateDiscoveryFrom(ctx) != w || s.isClosed() || q.Context != s.FolderAcquisitionContext() || q.ValidateFolderPrivate() != nil {
		return ErrPrivateDiscovery
	}
	w.mu.Lock()
	o := w.ownedMethods
	if w.failed || w.ownedReleased || o == nil || o.mixedStarted {
		w.mu.Unlock()
		return ErrPrivateDiscovery
	}
	depths := w.folderDepths
	valid := func(t acquisition.Target) bool {
		return depths.Enabled && depths.Down == t.DownDepth && depths.Up == t.UpDepth
	}
	if !valid(q.Root) {
		w.mu.Unlock()
		return ErrPrivateDiscovery
	}
	for _, t := range q.RequiredTargets {
		if !valid(t) {
			w.mu.Unlock()
			return ErrPrivateDiscovery
		}
	}
	o.mixedStarted = true
	ok := w.reserveLocked(PrivateDiscoveryAccounting, privateDiscoveryCharge{&w.remaining.RetainedBytes, uint64(q.Limits.MaxEvidenceBytes)}, privateDiscoveryCharge{&w.remaining.Work, uint64(q.Limits.MaxPathWork)})
	w.mu.Unlock()
	if !ok {
		return ErrPrivateDiscovery
	}
	acquire := acquisition.AcquireDefinitionProbePrivate
	if w.frozenCensusTraffic {
		deadline, ok := ctx.Deadline()
		if !ok || time.Until(deadline) <= 0 {
			return ErrPrivateDiscovery
		}
		// All groups and RPCs inherit the same earlier absolute parent bound.
		q.Limits.Timeout = time.Until(deadline)
		q.Limits.RequestTimeout = q.Limits.Timeout
		acquire = acquisition.AcquireFrozenFolderPrivate
	}
	client := s.FolderSliceClient()
	if store != nil {
		if probe == nil {
			return ErrPrivateDiscovery
		}
		registry := &scheduledCensus{s, make(map[string]censusProbeScope)}
		ctx = acquisition.WithSymbolOriginal(context.WithValue(ctx, scheduledCensusKey{}, registry), PrivateDiscoveryOwnedMethods{o}.SymbolOriginal)
		next := probe
		probe = func(ctx context.Context, ac acquisition.AcquisitionContext, supply acquisition.Supply, method string, pos lsp.Position, b, m int) (acquisition.DefinitionObservation, error) {
			n := len(supply.Observation)
			w.mu.Lock()
			paid := n > 0 && n <= censusPageBytes && w.reserveLocked(PrivateDiscoveryAccounting, privateDiscoveryCharge{&w.remaining.Work, uint64(n) + 64}, privateDiscoveryCharge{&w.remaining.RetainedBytes, 64})
			w.mu.Unlock()
			if !paid {
				store.fail(ctx, "probe_accounting")
				return acquisition.DefinitionObservation{}, ErrPrivateDiscovery
			}
			scope, found := registry.issued[acquisition.ScheduledSupplyID(ctx)]
			if !found {
				store.fail(ctx, "probe_scope")
				return acquisition.DefinitionObservation{}, ErrPrivateDiscovery
			}
			return next(context.WithValue(ctx, censusProbeKey{}, scope), ac, supply, method, pos, b, m)
		}
		client = acquisition.WithDocumentSupply(client, func(ctx context.Context, ac acquisition.AcquisitionContext, l acquisition.Locator) (acquisition.Supply, error) {
			id := acquisition.ScheduledSupplyID(ctx)
			if _, dup := registry.issued[id]; id == "" || dup {
				store.fail(ctx, "capture_schedule")
				return acquisition.Supply{}, ErrPrivateDiscovery
			}
			w.mu.Lock()
			paid := w.reserveLocked(PrivateDiscoveryAccounting, privateDiscoveryCharge{&w.remaining.Work, 256}, privateDiscoveryCharge{&w.remaining.RetainedBytes, 256})
			w.mu.Unlock()
			if !paid {
				store.fail(ctx, "capture_schedule_accounting")
				return acquisition.Supply{}, ErrPrivateDiscovery
			}
			out, err := store.capture(ctx, s, ac, l)
			if err == nil {
				registry.issued[id] = censusProbeScope{store, ac, l.URI, out.LanguageID, store.bindings[len(store.bindings)-1]}
			}
			return out, err
		})
	}
	check = "mixed_acquisition"
	r, e := acquire(ctx, client, q, probe)
	if e != nil {
		return e
	}
	var manifest *FrozenDocumentManifest
	if store != nil {
		check = "document_delivery_validation"
		if delivery = store.delivery(&r); delivery.Reason != "" {
			return ErrPrivateDiscovery
		}
	}
	if store != nil {
		check = "document_manifest_seal"
		manifest, e = store.seal(ctx, s)
		if e != nil {
			return e
		}
	}
	if stage, err := r.FolderDeliveryCheckPrivate(); err != nil {
		check = stage
		return err
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	check = "mixed_transfer_state"
	if w.failed || w.ownedReleased || ctx.Err() != nil {
		return ErrPrivateDiscovery
	}
	if manifest != nil {
		o.selectedOriginals = &frozenSelectedOriginals{bindings: store.bindings, originals: store.originals}
	}
	o.documentManifest = manifest
	o.mixed = &r
	return nil
}

// HasFolderMixed remains true after consumption or expiry. Never route a spent
// mixed owner into native preparation. The released state is immutable here.
func (o PrivateDiscoveryOwnedMethods) HasFolderMixed() bool {
	return o.state != nil && o.state.mixedStarted
}

// FolderSelections reports the frozen identity and a conservative read/copy
// quote only. It cannot transfer the selection or reconstruct a released owner.
func (o PrivateDiscoveryOwnedMethods) FolderSelections() ([]string, uint64, bool) {
	x, ok := o.FolderSummary()
	if !ok {
		return nil, 0, false
	}
	return append([]string(nil), x.ids...), x.bytes, true
}

// FolderSelectionSummary is immutable pricing and identity metadata, never a take capability.
type FolderSelectionSummary struct {
	ids   []string
	bytes uint64
}

func (x FolderSelectionSummary) Count() int      { return len(x.ids) }
func (x FolderSelectionSummary) Bytes() uint64   { return x.bytes }
func (x FolderSelectionSummary) ID(i int) string { return x.ids[i] }
func (o PrivateDiscoveryOwnedMethods) FolderSummary() (FolderSelectionSummary, bool) {
	s := o.state
	if s == nil {
		return FolderSelectionSummary{}, false
	}
	s.nativeMu.Lock()
	defer s.nativeMu.Unlock()
	if s.mixed == nil || s.folderSummary.Count() == 0 || !time.Now().Before(s.deadline) {
		return FolderSelectionSummary{}, false
	}
	return s.folderSummary, true
}
func (s *privateDiscoveryOwnedMethods) freezeFolderSummary() (FolderSelectionSummary, bool) {
	r := s.mixed
	n := uint64(r.Usage.EvidenceBytes) + uint64(len(r.Requests)+len(r.Graph.Nodes)+len(r.EdgeObservations)+len(r.References)+len(r.Definitions))*4096 + 65536
	for _, p := range s.pairs {
		n += uint64(len(p.Result) + len(p.Params))
	}
	for _, v := range s.sources {
		n += uint64(len(v.Content) + len(v.Params))
	}
	ids := make([]string, len(r.Targets))
	for i, t := range r.Targets {
		if len(t.Requested.ID) > 96 {
			return FolderSelectionSummary{}, false
		}
		ids[i] = t.Requested.ID
	}
	return FolderSelectionSummary{ids, n}, true
}
func (o PrivateDiscoveryOwnedMethods) TakeFolderMixed() (acquisition.Result, bool) {
	if o.state == nil {
		return acquisition.Result{}, false
	}
	s := o.state
	s.nativeMu.Lock()
	defer s.nativeMu.Unlock()
	if s.mixed == nil || !time.Now().Before(s.deadline) {
		return acquisition.Result{}, false
	}
	r := s.mixed
	s.mixed = nil
	return *r, true
}

// FolderSliceClient uses the coordinator's typed codec; no raw transport or manager is exported.
func (s *PrivateDiscoverySession) FolderSliceClient() acquisition.Client {
	client := acquisition.NewWireClient(func(ctx context.Context, req acquisition.WireRequest) (json.RawMessage, error) {
		return s.folderSliceExchange(ctx, mixedAcquisition, req)
	})
	if s.client.w.frozenCensusTraffic {
		client.SetPrepareExchangePrivate(func(ctx context.Context, q acquisition.WireRequest) (json.RawMessage, acquisition.PreparePath, error) {
			p := acquisition.PrepareUnknown
			b, e := s.folderSliceExchangeObserved(ctx, mixedAcquisition, q, &p)
			return b, p, e
		})
	}
	return acquisition.WithDocumentSupply(client, s.folderRetainedSupply)
}

// Only exposes supplies already admitted and paid for during this same discovery window.
func (s *PrivateDiscoverySession) folderRetainedSupply(ctx context.Context, ac acquisition.AcquisitionContext, l acquisition.Locator) (acquisition.Supply, error) {
	return s.withFolderSupply(ctx, ac, l, inlineFolderSupply)
}

// withFolderSupply keeps borrowed evidence inside the owner lock.
func (s *PrivateDiscoverySession) withFolderSupply(ctx context.Context, ac acquisition.AcquisitionContext, l acquisition.Locator, capture func(*privateDiscoveryWindow, *DocumentSupply, acquisition.Locator) (acquisition.Supply, error)) (acquisition.Supply, error) {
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
	return capture(w, src, l)
}

func inlineFolderSupply(w *privateDiscoveryWindow, src *DocumentSupply, l acquisition.Locator) (acquisition.Supply, error) {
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
	acquisition.ObserveReferencesPrivate(ctx, acquisition.ReferencesLocal)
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
	acquisition.ObserveReferencesPrivate(ctx, acquisition.ReferencesUnknown)
	r := c.m.RoundTrip(ctx, req)
	if r.ServerError != nil {
		acquisition.ObserveReferencesPrivate(ctx, acquisition.ReferencesProvider)
	}
	if r.Failure != "" || r.ServerError != nil || !w.retainOwnedMethod(req, r) {
		return zero, ErrPrivateDiscovery
	}
	pair, ok := r.CompletedOwnedMethodPair()
	if !ok {
		return zero, ErrPrivateDiscovery
	}
	return pair, nil
}
func (s *PrivateDiscoverySession) folderSliceExchange(ctx context.Context, consumer sliceConsumer, q acquisition.WireRequest) (json.RawMessage, error) {
	return s.folderSliceExchangeObserved(ctx, consumer, q, nil)
}

// Caller holds w.mu. Size rejection must not attempt (or debit) the work reserve.
func (w *privateDiscoveryWindow) reserveRetainedResultLocked(n int, q acquisition.WireRequest) bool {
	size := uint64(n)
	if n > q.MaxBytes {
		if q.RetainedRefusal != nil {
			*q.RetainedRefusal = acquisition.RetainedRefusal{Reason: acquisition.RetainedSize, Requested: size, Available: uint64(q.MaxBytes)}
		}
		return false
	}
	work, available := size+1, w.remaining.Work
	if !w.reserveLocked(PrivateDiscoveryAccounting, privateDiscoveryCharge{&w.remaining.Work, work}) {
		if q.RetainedRefusal != nil {
			*q.RetainedRefusal = acquisition.RetainedRefusal{Reason: acquisition.RetainedWorkReserve, Requested: work, Available: available}
		}
		return false
	}
	return true
}

func (s *PrivateDiscoverySession) folderSliceExchangeObserved(ctx context.Context, consumer sliceConsumer, q acquisition.WireRequest, path *acquisition.PreparePath) (json.RawMessage, error) {
	c := s.client
	w := c.w
	if ctx == nil || ctx.Err() != nil || privateDiscoveryFrom(ctx) != w || s.isClosed() || !time.Now().Before(c.deadline) || q.Context.SessionID != c.id || q.Context.Generation != c.generation || q.Context.PositionEncoding != c.metadata.PositionEncoding || len(q.Params) > 64<<10 || q.MaxBytes < 1 || q.MaxMessages < 1 {
		return nil, ErrPrivateDiscovery
	}
	var uri string
	// Account params parsing and the member scan, including rejecting inputs.
	if w.frozenCensusTraffic && !w.work(16*(uint64(len(q.Params))+1)+(uint64(len(q.Params))+64)*uint64(len(s.members))) {
		return nil, ErrPrivateDiscovery
	}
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
	var verified *OwnedDocumentBinding
	supply, bound := acquisition.DefinitionPrepareSource(ctx)
	boundMethod := "textDocument/prepareCallHierarchy"
	if q.Method == "textDocument/documentSymbol" {
		supply, bound = acquisition.ScheduledSymbolSource(ctx)
		boundMethod = q.Method
	}
	if bound {
		if registry, compact := ctx.Value(scheduledCensusKey{}).(*scheduledCensus); compact {
			scope, found := registry.issued[acquisition.ScheduledSupplyID(ctx)]
			if registry.owner != s || !found || q.Method != boundMethod || scope.uri != uri {
				return nil, ErrPrivateDiscovery
			}
			b, ok, err := s.FrozenLocationBinding(context.WithValue(ctx, censusProbeKey{}, scope), q.Context, supply)
			if !ok || err != nil {
				return nil, ErrPrivateDiscovery
			}
			verified = &b
		}
	}
	w.mu.Lock()
	owned := w.ownedMethods
	if w.failed || w.ownedReleased || owned == nil || owned.directions&direction != direction || !w.admitsSliceExchange(len(owned.sliceExchanges)) {
		w.mu.Unlock()
		return nil, ErrPrivateDiscovery
	}
	src := owned.sources[uri]
	if src == nil || src.SessionID != c.id || src.Generation != c.generation {
		w.mu.Unlock()
		return nil, ErrPrivateDiscovery
	}
	// Reuse only an original from this current supplied member. A location must
	// first pass the same source check as a fresh guarded prepare.
	if verified != nil {
		if !w.reserveLocked(PrivateDiscoveryAccounting, privateDiscoveryCharge{&w.remaining.Work, uint64(len(src.Content)) + 1}) || verified.URI != uri || verified.Version != src.DocumentVersion || verified.SHA256 != fmt.Sprintf("sha256:%x", sha256.Sum256(src.Content)) {
			w.mu.Unlock()
			return nil, ErrPrivateDiscovery
		}
	} else if supply, bound := acquisition.DefinitionPrepareSource(ctx); bound {
		if w.frozenCensusTraffic && !w.reserveLocked(PrivateDiscoveryAccounting, privateDiscoveryCharge{&w.remaining.Work, 32*(uint64(len(supply.Observation))+1) + uint64(len(src.Content))}, privateDiscoveryCharge{&w.remaining.RetainedBytes, 4 * (uint64(len(supply.Observation)) + 1)}) {
			w.mu.Unlock()
			return nil, ErrPrivateDiscovery
		}
		var d DocumentSupply
		if q.Method != "textDocument/prepareCallHierarchy" || json.Unmarshal(supply.Observation, &d) != nil || d.URI != uri || d.SessionID != c.id || d.Generation != c.generation || d.DocumentVersion != src.DocumentVersion || !bytes.Equal(d.Content, src.Content) {
			w.mu.Unlock()
			return nil, ErrPrivateDiscovery
		}
	}
	if w.frozenCensusTraffic {
		k := 0
		switch q.Method {
		case "textDocument/prepareCallHierarchy":
			k = len(owned.sliceExchanges)
		case "textDocument/documentSymbol":
			k = len(owned.pairs)
		}
		if !w.reserveLocked(PrivateDiscoveryAccounting, privateDiscoveryCharge{&w.remaining.Work, uint64(k) * (uint64(len(q.Params)) + uint64(len(uri)) + 128)}) {
			w.mu.Unlock()
			return nil, ErrPrivateDiscovery
		}
	}
	var prior json.RawMessage
	pairIndex := -1
	if q.Method == "textDocument/prepareCallHierarchy" {
		for _, x := range owned.sliceExchanges {
			if x.method == q.Method && x.source == src && bytes.Equal(x.params, q.Params) {
				prior = x.result
				break
			}
		}
	} else if q.Method == "textDocument/documentSymbol" {
		for i, x := range owned.pairs {
			if x.Method == q.Method && x.Source != nil && x.Source.URI == uri && x.Source.Version == src.DocumentVersion && bytes.Equal(x.Params, q.Params) {
				prior = x.Result
				pairIndex = i
				break
			}
		}
	}
	bucket := w.retainedSpend.Slice.bucket(consumer, q.Method)
	if prior != nil {
		if path != nil {
			*path = acquisition.PrepareRetained
		}
		offer := acquisition.ScheduledSymbolOffer(ctx)
		compact := pairIndex >= 0 && verified != nil && offer != nil && path != nil && owned.pairs[pairIndex].Source.SHA256 == verified.SHA256
		bound := q
		if compact {
			bound.MaxBytes = offer.OriginalLimit
		}
		ok := w.reserveRetainedResultLocked(len(prior), bound)
		if ok && compact {
			var nonce [16]byte
			if _, e := rand.Read(nonce[:]); e != nil {
				ok = false
			} else {
				token := fmt.Sprintf("object-%x", nonce)
				record := compactSymbolBinding{request: offer.RequestID, target: offer.TargetID, supply: acquisition.ScheduledSupplyID(ctx), context: q.Context, sourceDigest: sha256.Sum256(supply.Observation), original: sha256.Sum256(prior), pairIndex: pairIndex}
				owned.nativeMu.Lock()
				ok = owned.symbolBindings.issue(token, record)
				owned.nativeMu.Unlock()
				if ok {
					offer.Token = token
				}
			}
		}
		if ok && w.retainedSpend.Initial != 0 {
			bucket.Hits++
		}
		w.mu.Unlock()
		if !ok {
			return nil, ErrPrivateDiscovery
		}
		return prior, nil
	}
	maxBytes := min(uint64(q.MaxBytes), w.limits.FrameBytes, w.remaining.ResponseBytes)
	maxMessages := min(uint64(q.MaxMessages), w.remaining.Messages)
	size := maxBytes + uint64(len(q.Params)) + 4096
	charges := []privateDiscoveryCharge{{&w.remaining.RetainedBytes, 64 * size}, {&w.remaining.Work, 128 * size}}
	if w.frozenCensusTraffic {
		// Omit the reservation itself: Charges counts retained debits, not sends.
		n := uint64(64)
		if q.Method == "textDocument/prepareCallHierarchy" {
			n = 2*uint64(len(src.Content)) + 4*uint64(len(q.Params)) + 256
		}
		charges = []privateDiscoveryCharge{{&w.remaining.Work, n}}
	}
	ok := maxBytes > 0 && maxMessages > 0 && w.reserveAttributedLocked(PrivateDiscoverySlicePreDispatch, PrivateDiscoveryAccounting, bucket, charges...)
	w.mu.Unlock()
	if !ok {
		return nil, ErrPrivateDiscovery
	}
	// RoundTrip quotes Requests on this exact window before writing and matches the reply to the request key.
	req := RoundTripRequest{SessionID: c.id, Generation: c.generation, Deadline: c.deadline, Method: q.Method, Params: q.Params, MaxBytes: int64(maxBytes), MaxMessages: int(maxMessages)}
	if q.Method == "textDocument/prepareCallHierarchy" {
		req.ExpectedOwnedDocument = &OwnedDocumentBinding{URI: uri, Version: src.DocumentVersion, SHA256: fmt.Sprintf("sha256:%x", sha256.Sum256(src.Content))}
	}
	rpcStart := time.Now()
	if w.frozenCensusTraffic && req.ExpectedOwnedDocument != nil {
		n := len(src.Content)
		req.privateSourceLength = &n
	}
	if path != nil {
		*path = acquisition.PrepareFresh
	}
	r := c.m.RoundTrip(ctx, req)
	if r.Failure != "" || r.ServerError != nil {
		w.recordFrozenRPCInterval(rpcStart)
		c.reportFailedRPC(q.Method, uri, q.Params, r)
		// Preserve this selector request's own closed cause, never a prior refusal's.
		if consumer == directSelector && q.Method == "textDocument/prepareCallHierarchy" && r.Key.ID != 0 && r.Key.Generation == c.generation {
			return nil, privateDiscoveryPrepareRPCCodeFailure(r.Failure, r.ServerError)
		}
	}
	if r.Failure != "" || r.ServerError != nil || r.Key.ID == 0 || r.Key.Generation != c.generation || len(r.Result) == 0 {
		return nil, ErrPrivateDiscovery
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if ctx.Err() != nil || w.failed || w.ownedReleased || owned.sources[uri] != src || !w.admitsSliceExchange(len(owned.sliceExchanges)) {
		return nil, ErrPrivateDiscovery
	}
	if w.frozenCensusTraffic {
		// Prepay actual clones, this entry and its exact final-freeze copy. Explicit growth keeps capacity under our control.
		k := len(owned.sliceExchanges)
		step := uint64(unsafe.Sizeof(folderSliceExchange{}))
		const ceiling = 1 << 24
		if k >= ceiling {
			return nil, ErrPrivateDiscovery
		}
		grow := 0
		if k == cap(owned.sliceExchanges) {
			grow = max(1, 2*k)
		}
		payload := uint64(len(q.Params)) + uint64(len(r.Result))
		retained := payload + step*(1+uint64(grow))
		work := 3*payload + step*(4+uint64(grow)) + uint64(len(s.members))*(uint64(len(uri))+32)
		if grow > 0 {
			work += 2 * step * uint64(k)
		}
		if !w.reserveLocked(PrivateDiscoveryAccounting, privateDiscoveryCharge{&w.remaining.Work, work}, privateDiscoveryCharge{&w.remaining.RetainedBytes, retained}) {
			return nil, ErrPrivateDiscovery
		}
		if grow > 0 {
			x := make([]folderSliceExchange, k, grow)
			copy(x, owned.sliceExchanges)
			owned.sliceExchanges = x
		}
	}
	owned.sliceExchanges = append(owned.sliceExchanges, folderSliceExchange{c.id, r.Key, q.Method, bytes.Clone(q.Params), bytes.Clone(r.Result), src})
	if w.partitionOnlyRecovery && w.frozenCensusTraffic {
		for i, member := range s.members {
			if member.URI == uri {
				w.lastSliceAt = time.Now()
				w.acquisition.Partition.LastSliceMember = i + 1
				w.acquisition.Partition.LastSliceMethod = q.Method
				break
			}
		}
	}
	return r.Result, nil
}

func (w *privateDiscoveryWindow) recordFrozenRPCInterval(start time.Time) {
	if !w.partitionOnlyRecovery || !w.frozenCensusTraffic {
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.acquisition.FirstRPCFailure.Operation == "" {
		w.acquisition.Partition.FailedRPCNS = time.Since(start).Nanoseconds()
	}
}
