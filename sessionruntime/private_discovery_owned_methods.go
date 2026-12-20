package sessionruntime

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"lsp-trace/internal/acquisition"
	"sync"
	"time"
)

// PrivateDiscoveryOwnedMethods retains runtime-produced method originals and
// optional actual directional originals. It is NOT native/grouping admission.
// No public fields, JSON decoder,
// or constructor can turn caller observations into this process-local object.
// Release occurs only after the enclosing runtime has joined successfully.
// The accounting owner imposes its additional Complete/readback barrier.
type PrivateDiscoveryOwnedMethods struct{ state *privateDiscoveryOwnedMethods }
type privateDiscoveryOwnedMethods struct {
	symbolBindings       compactSymbolBindings
	folderSummary        FolderSelectionSummary
	mixedStarted         bool
	documentManifest     *FrozenDocumentManifest
	selectedOriginals    *frozenSelectedOriginals
	mixed                *acquisition.Result
	sliceExchanges       []folderSliceExchange
	nativeMu             sync.Mutex
	nativeTaken          [128]bool
	groupingTaken        map[int]bool
	selections           map[string][]PrivatePartitionSelection
	selectionPartial     bool
	queries              []PrivateDiscoveryGroupingQuery
	metadata             SessionMetadata
	sessionID, workspace string
	generation           uint64
	deadline             time.Time
	sources              map[string]*DocumentSupply
	pairs                []OwnedMethodPair
	directions           PrivateCallDirections
	calls                []privateDiscoveryOwnedCall
}

// Available reports retained originals, not admission/authority or completeness.
// ConsumeRetainedMethodV1 transfers a documentSymbol, D or R original without
// requiring semantic target admission. It shares retirement with grouping: the
// same original cannot subsequently be consumed by M/P/S. The encoded artifact
// contains actual supplied bytes and keyed request/response observations, not
// just a query descriptor. No decoder accepts these bytes as a new live token.
func (o PrivateDiscoveryOwnedMethods) ConsumeRetainedMethodV1(ctx context.Context, index int, consume func([]byte, OwnedMethodPair) error) error {
	if ctx == nil || ctx.Err() != nil || !o.Available() || consume == nil || index < 0 || index >= len(o.state.pairs) {
		return ErrPrivateDiscovery
	}
	s := o.state
	s.nativeMu.Lock()
	if s.groupingTaken[index] {
		s.nativeMu.Unlock()
		return ErrPrivateDiscovery
	}
	s.takeGroupingLocked(index)
	p := s.pairs[index]
	s.nativeMu.Unlock()
	if p.Source == nil || p.Key.ID == 0 || p.SessionID != s.sessionID || p.Generation != s.generation || p.Key.Generation != s.generation {
		return ErrPrivateDiscovery
	}
	source := s.sources[p.Source.URI]
	if source == nil || source.SessionID != p.SessionID || source.Generation != p.Generation || source.DocumentVersion != p.Source.Version || fmt.Sprintf("sha256:%x", sha256.Sum256(source.Content)) != p.Source.SHA256 {
		return ErrPrivateDiscovery
	}
	if p.Method != "textDocument/documentSymbol" && p.Method != "textDocument/definition" && p.Method != "textDocument/references" {
		return ErrPrivateDiscovery
	}
	raw, err := json.Marshal(struct {
		Schema    string
		Workspace string
		Deadline  time.Time
		Metadata  SessionMetadata
		Supply    DocumentSupply
		Pair      OwnedMethodPair
	}{"lsp-trace.retained-method-original.v1", s.workspace, s.deadline, s.metadata, *source, p})
	if err != nil || uint64(len(raw)) > PrivateGroupingQueryMaxBytes || ctx.Err() != nil || !s.deadline.IsZero() && !time.Now().Before(s.deadline) {
		return ErrPrivateDiscovery
	}
	// Preserve the owner's originals against callback mutation.
	p.Params, p.Result = bytes.Clone(p.Params), bytes.Clone(p.Result)
	binding := *p.Source
	p.Source = &binding
	if err := consume(raw, p); err != nil {
		return err
	}
	if ctx.Err() != nil || !s.deadline.IsZero() && !time.Now().Before(s.deadline) {
		return ErrPrivateDiscovery
	}
	return nil
}

// DocumentSymbolDisposition reports only a retained successful ordered exchange
// for this exact supplied URI in this generation, never a semantic judgment.
func (o PrivateDiscoveryOwnedMethods) DocumentSymbolDisposition(uri string) string {
	if !o.Available() {
		return "UNAVAILABLE"
	}
	for i, p := range o.state.pairs {
		if p.Method == "textDocument/documentSymbol" && p.Source != nil && p.Source.URI == uri && p.Key.ID != 0 && p.SessionID == o.state.sessionID && p.Generation == o.state.generation && p.Key.Generation == p.Generation {
			q, ok := o.GroupingQuery(i)
			if !ok || q.URI != uri || q.Method != p.Method {
				return "UNAVAILABLE"
			}
			if q.ObservedEmpty {
				return "OBSERVED_EMPTY"
			}
			return "OBSERVED_NONEMPTY"
		}
	}
	return "UNAVAILABLE"
}
func (o PrivateDiscoveryOwnedMethods) Available() bool {
	return o.state != nil && (o.state.deadline.IsZero() || time.Now().Before(o.state.deadline)) && len(o.state.pairs) > 0
}

func (w *privateDiscoveryWindow) prepayOwnedMethods(enabled bool, directions PrivateCallDirections) bool {
	if !enabled {
		return true
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if !w.reserveLocked(PrivateDiscoveryAccounting, privateDiscoveryCharge{&w.remaining.RetainedBytes, 64 << 10}, privateDiscoveryCharge{&w.remaining.Work, 64 << 10}) {
		return false
	}
	if directions != 0 && !w.reserveLocked(PrivateDiscoveryAccounting, privateDiscoveryCharge{&w.remaining.RetainedBytes, 64 << 10}, privateDiscoveryCharge{&w.remaining.Work, 64 << 10}) {
		return false
	}
	w.ownedMethods = &privateDiscoveryOwnedMethods{directions: directions, sources: make(map[string]*DocumentSupply, 16), pairs: make([]OwnedMethodPair, 0, 128)}
	return true
}

func (w *privateDiscoveryWindow) ownSupply(s *DocumentSupply) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.ownedMethods != nil && !w.ownedReleased && s != nil {
		w.ownedMethods.sources[s.URI] = s
	}
}

func (w *privateDiscoveryWindow) bindOwnedContext(metadata SessionMetadata, sessionID string, generation uint64, workspace string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.ownedMethods != nil && !w.ownedReleased {
		w.ownedMethods.metadata, w.ownedMethods.sessionID, w.ownedMethods.generation, w.ownedMethods.workspace = metadata, sessionID, generation, workspace
	}
}

// Freeze a detached private index after cleanup. Late callback work cannot
// append to a released result. Copies are covered by each pre-effect quote.
func (w *privateDiscoveryWindow) takeOwnedMethods(partitionCalls bool) PrivateDiscoveryOwnedMethods {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.ownedReleased || w.ownedMethods == nil {
		return PrivateDiscoveryOwnedMethods{}
	}
	w.ownedReleased = true
	// All supplies for this range are now frozen. Never consult another range.
	if partitionCalls {
		if !w.partitionSelections(w.ownedMethods) {
			return PrivateDiscoveryOwnedMethods{}
		}
		for i := range w.ownedMethods.calls {
			c := &w.ownedMethods.calls[i]
			observation, ok := w.observeSingletonOutgoing(w.ownedMethods, c.view)
			if !ok {
				return PrivateDiscoveryOwnedMethods{}
			}
			c.observation = observation
		}
	}
	var summary FolderSelectionSummary
	if x := w.ownedMethods; x.mixed != nil {
		// Pay the bounded index walk, retained IDs and membership encoding
		// before creating the summary; refusal must not release a partial owner.
		t, p, s := len(x.mixed.Targets), len(x.pairs), len(x.sources)
		if w.ctx == nil || t == 0 || p > 4096 || s > 4096 {
			w.failLocked(PrivateDiscoveryRefusal{Stage: PrivateDiscoveryAccounting})
			return PrivateDiscoveryOwnedMethods{}
		}
		// Target count was admitted by acquisition. Charge the actual summary,
		// rather than imposing another target limit at owner transfer.
		base := uint64(512 + 32*(p+s))
		if uint64(t) > (^uint64(0)-base)/1024 {
			w.failLocked(PrivateDiscoveryRefusal{Stage: PrivateDiscoveryAccounting})
			return PrivateDiscoveryOwnedMethods{}
		}
		cost := base + 1024*uint64(t)
		if !w.reserveLocked(PrivateDiscoveryAccounting, privateDiscoveryCharge{&w.remaining.Work, cost}, privateDiscoveryCharge{&w.remaining.RetainedBytes, cost}) {
			return PrivateDiscoveryOwnedMethods{}
		}
		var ok bool
		summary, ok = x.freezeFolderSummary()
		if !ok {
			w.failLocked(PrivateDiscoveryRefusal{Stage: PrivateDiscoveryAccounting})
			return PrivateDiscoveryOwnedMethods{}
		}
	}
	var frozen []folderSliceExchange
	if w.frozenCensusTraffic {
		frozen = make([]folderSliceExchange, len(w.ownedMethods.sliceExchanges))
		copy(frozen, w.ownedMethods.sliceExchanges)
	} else {
		frozen = append([]folderSliceExchange(nil), w.ownedMethods.sliceExchanges...)
	}
	v := &privateDiscoveryOwnedMethods{folderSummary: summary, sliceExchanges: frozen, selectionPartial: w.ownedMethods.selectionPartial, selections: w.ownedMethods.selections, queries: append([]PrivateDiscoveryGroupingQuery(nil), w.ownedMethods.queries...), directions: w.ownedMethods.directions, calls: append([]privateDiscoveryOwnedCall(nil), w.ownedMethods.calls...), metadata: w.ownedMethods.metadata, sessionID: w.ownedMethods.sessionID, generation: w.ownedMethods.generation, workspace: w.ownedMethods.workspace, deadline: w.ownedMethods.deadline, sources: make(map[string]*DocumentSupply, len(w.ownedMethods.sources)), pairs: append([]OwnedMethodPair(nil), w.ownedMethods.pairs...)}
	v.symbolBindings, w.ownedMethods.symbolBindings = w.ownedMethods.symbolBindings, nil
	v.mixedStarted = w.ownedMethods.mixedStarted
	v.documentManifest, w.ownedMethods.documentManifest = w.ownedMethods.documentManifest, nil
	v.selectedOriginals, w.ownedMethods.selectedOriginals = w.ownedMethods.selectedOriginals, nil
	v.mixed, w.ownedMethods.mixed = w.ownedMethods.mixed, nil
	for uri, s := range w.ownedMethods.sources {
		v.sources[uri] = s
	}
	return PrivateDiscoveryOwnedMethods{state: v}
}

// quoteOwnedMethod charges rejecting as well as successful retention before the
// request effect. The existing sourceLimit already paid for the supplied source
// and its copies. This debit covers pair/source checks and bounded pair copies;
// it is carved from, not added to, the original retained/work ceilings.
func (w *privateDiscoveryWindow) quoteOwnedMethod(req *RoundTripRequest, uri string) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.ownedReleased {
		return false
	}
	if w.ownedMethods == nil {
		return true
	}
	switch req.Method {
	case "textDocument/documentSymbol", "textDocument/definition", "textDocument/references":
	default:
		return true // CALLS must use its separate existing directional owner.
	}
	s := w.ownedMethods.sources[uri]
	if s == nil || req.MaxBytes < 1 || req.MaxBytes > 1<<20 {
		return false
	}
	b := uint64(req.MaxBytes) + uint64(len(req.Params)) + uint64(len(s.Content)) + 4096
	if !w.reserveLocked(PrivateDiscoveryAccounting, privateDiscoveryCharge{&w.remaining.RetainedBytes, 8 * b}, privateDiscoveryCharge{&w.remaining.Work, 64 * b}) {
		return false
	}
	req.CaptureOwnedMethodPair = true
	// Use the actual supplied bytes/version; Manager independently checks this
	// against its private document record before producing the original pair.
	req.ExpectedOwnedDocument = &OwnedDocumentBinding{URI: uri, Version: s.DocumentVersion, SHA256: fmt.Sprintf("sha256:%x", sha256.Sum256(s.Content))}
	return true
}

func (w *privateDiscoveryWindow) retainOwnedMethod(req RoundTripRequest, result RoundTripResult) bool {
	if !req.CaptureOwnedMethodPair {
		return true
	}
	pair, ok := result.CompletedOwnedMethodPair()
	if !ok || !validOwnedMethodPair(req, result, pair.Result) || pair.Source == nil || *pair.Source != *req.ExpectedOwnedDocument {
		return false
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.ownedReleased || w.ownedMethods == nil {
		return false
	}
	var p struct {
		Position struct{ Line, Character uint32 } `json:"position"`
	}
	if json.Unmarshal(pair.Params, &p) != nil {
		return false
	}
	trimmed := bytes.TrimSpace(pair.Result)
	w.ownedMethods.queries = append(w.ownedMethods.queries, PrivateDiscoveryGroupingQuery{Method: pair.Method, URI: pair.Source.URI, Line: p.Position.Line, Character: p.Position.Character, ObservedEmpty: bytes.Equal(trimmed, []byte("[]")) || bytes.Equal(trimmed, []byte("null"))})
	w.ownedMethods.pairs = append(w.ownedMethods.pairs, pair)
	return true
}
