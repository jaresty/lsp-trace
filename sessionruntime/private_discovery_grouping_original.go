package sessionruntime

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	methodsyntax "lsp-trace/internal/adr0011methodsyntax"
	"lsp-trace/internal/adr0011querytarget"
	"strconv"
	"time"
)

// Scalar descriptors are built under the original per-request retention quote.
// They are selectors, not evidence custody or downstream processing permission.
type PrivateDiscoveryGroupingQuery struct {
	Method, URI     string
	Line, Character uint32
	ObservedEmpty   bool
}
type privateDiscoveryGroupingOriginal struct{ view PrivateGroupingOwnedView }

func (o PrivateDiscoveryOwnedMethods) GroupingSession() SessionLeaseRequest {
	if !o.Available() {
		return SessionLeaseRequest{}
	}
	return SessionLeaseRequest{SessionID: o.state.sessionID, Generation: o.state.generation, Workspace: o.state.workspace}
}
func (o PrivateDiscoveryOwnedMethods) GroupingQueryCount() int {
	if !o.Available() {
		return 0
	}
	return len(o.state.queries)
}
func (s *privateDiscoveryOwnedMethods) takeGroupingLocked(index int) {
	if s.groupingTaken == nil {
		s.groupingTaken = make(map[int]bool)
	}
	s.groupingTaken[index] = true
}

// GroupingCallBase keeps directional selectors disjoint from all method originals.
func (o PrivateDiscoveryOwnedMethods) GroupingCallBase() int {
	if o.state == nil {
		return 128
	}
	return max(128, len(o.state.queries))
}

func (o PrivateDiscoveryOwnedMethods) GroupingQuery(index int) (PrivateDiscoveryGroupingQuery, bool) {
	if !o.Available() || index < 0 {
		return PrivateDiscoveryGroupingQuery{}, false
	}
	if index < o.GroupingCallBase() {
		if index >= len(o.state.queries) {
			return PrivateDiscoveryGroupingQuery{}, false
		}
		return o.state.queries[index], true
	}
	i := index - o.GroupingCallBase()
	if i >= len(o.state.calls) {
		return PrivateDiscoveryGroupingQuery{}, false
	}
	q := o.state.calls[i].view.Request
	if q.Line == nil || q.Character == nil {
		return PrivateDiscoveryGroupingQuery{}, false
	}
	return PrivateDiscoveryGroupingQuery{Method: "CALLS", URI: q.URI, Line: *q.Line, Character: *q.Character}, true
}

// ConsumeDiscoveryGroupingOwned transfers one historical query from actual
// runtime originals. It neither reconstructs a live lease nor accepts pair DTOs.
// The fixed inventory producer must reserve conversion work before calling it.
// Failure retires the slot; copies of o share that retirement.
func (o PrivateDiscoveryOwnedMethods) ConsumeDiscoveryGroupingOwned(ctx context.Context, index int, occurrence, revision, privacy string, consume func(PrivateGroupingOwnedView) error) (PrivateGroupingSourceEvidence, error) {
	return o.ConsumeDiscoveryGroupingMethodsOwned(ctx, []int{index}, occurrence, revision, privacy, consume)
}

// ConsumeDiscoveryGroupingMethodsOwned joins at most one D and one R from this
// same opaque acquisition. Indices select originals; they confer no authority.
// All selected slots retire atomically before validation/disclosure, including
// failure. The returned evidence holds original pairs, never callback snapshots.
// C continues through its separately owned directional transfer.
func (o PrivateDiscoveryOwnedMethods) ConsumeDiscoveryGroupingMethodsOwned(ctx context.Context, indices []int, occurrence, revision, privacy string, consume func(PrivateGroupingOwnedView) error) (PrivateGroupingSourceEvidence, error) {
	return o.consumeGroupingMethods(ctx, indices, occurrence, revision, privacy, consume, nil)
}

// A retained transfer can redeem only its own already-retired slot. A nil
// transfer retains the historical claim-and-retire semantics.
func (o PrivateDiscoveryOwnedMethods) consumeGroupingMethods(ctx context.Context, indices []int, occurrence, revision, privacy string, consume func(PrivateGroupingOwnedView) error, transfer *retainedGroupingTransfer) (PrivateGroupingSourceEvidence, error) {
	fail := func(stage string) (PrivateGroupingSourceEvidence, error) {
		return PrivateGroupingSourceEvidence{}, fmt.Errorf("%w: retained %s", ErrPrivateGroupingOwned, stage)
	}
	if len(indices) < 1 || len(indices) > 2 {
		return fail("selection")
	}
	// Freeze the bounded selector before invoking any caller callback.
	var selected [2]int
	copy(selected[:], indices)
	indices = selected[:len(indices)]
	index := indices[0]
	descriptor, ok := o.GroupingQuery(index)
	if ctx == nil || ctx.Err() != nil || !ok || consume == nil || !PrivateGroupingFieldValid(occurrence) || !PrivateGroupingFieldValid(revision) || !PrivateGroupingFieldValid(privacy) {
		return fail("precheck")
	}
	if descriptor.Method != "CALLS" && descriptor.Method != "textDocument/definition" && descriptor.Method != "textDocument/references" {
		return fail("method")
	}
	if len(indices) == 2 {
		peer, ok := o.GroupingQuery(indices[1])
		if !ok || index == indices[1] || descriptor.URI != peer.URI || descriptor.Line != peer.Line || descriptor.Character != peer.Character || !((descriptor.Method == "textDocument/definition" && peer.Method == "textDocument/references") || (descriptor.Method == "textDocument/references" && peer.Method == "textDocument/definition")) {
			return fail("join-binding")
		}
	}
	s := o.state
	s.nativeMu.Lock()
	for _, i := range indices {
		if transfer != nil && (len(indices) != 1 || transfer.methods.state != s || transfer.index != i || !s.groupingTaken[i]) || transfer == nil && s.groupingTaken[i] {
			s.nativeMu.Unlock()
			return fail("spent")
		}
	}
	for _, i := range indices {
		s.takeGroupingLocked(i)
	}
	s.nativeMu.Unlock()
	supply := s.sources[descriptor.URI]
	if supply == nil || supply.SessionID != s.sessionID || supply.Generation != s.generation || supply.DocumentVersion <= 0 || s.metadata.ProviderName == "" || s.metadata.ProviderVersion == "" || !s.metadata.DocumentSymbolSupport {
		return fail("supply-metadata")
	}
	binding := OwnedDocumentBinding{URI: descriptor.URI, Version: supply.DocumentVersion, SHA256: fmt.Sprintf("sha256:%x", sha256.Sum256(supply.Content))}
	var symbol OwnedMethodPair
	found := 0
	for _, p := range s.pairs {
		if p.Method == "textDocument/documentSymbol" && p.Source != nil && *p.Source == binding {
			symbol = p
			found++
		}
	}
	if found != 1 || (len(indices) == 2 && (symbol.SessionID != s.sessionID || symbol.Generation != s.generation)) {
		return fail("symbol-binding")
	}
	query := adr0011querytarget.Query{OccurrenceID: occurrence, URI: descriptor.URI, Encoding: s.metadata.PositionEncoding, DocumentVersion: strconv.Itoa(binding.Version), SourceDigest: binding.SHA256, SessionID: s.sessionID, Generation: s.generation, Line: descriptor.Line, Character: descriptor.Character}
	target, err := adr0011querytarget.SelectDocumentSymbolCandidateV1(query, symbol.Result)
	if err != nil {
		if len(indices) != 1 || descriptor.Method != "textDocument/definition" || index >= len(s.pairs) {
			return fail("target-selection")
		}
		target, err = SelectPrivateDefinitionOccurrenceV1(query, symbol.Result, s.pairs[index])
		if err != nil {
			return fail("occurrence-selection")
		}
		// Returned targets must remain inside the retained source universe. This
		// does not relabel the containing declaration as the definition target.
		parsed, failure := methodsyntax.ParseRaw(descriptor.Method, s.pairs[index].Result, 256)
		if failure != nil {
			return fail("definition-result")
		}
		for _, item := range parsed.Items {
			if s.sources[item.URI] == nil {
				return fail("definition-target-source")
			}
		}
	}
	v := PrivateGroupingOwnedView{Query: query, Target: target, Source: supply.Content, Supply: *supply, Metadata: s.metadata, Revision: revision, Privacy: privacy, Workspace: s.workspace, Deadline: s.deadline, Symbol: symbol}
	if descriptor.Method != "CALLS" {
		for _, i := range indices {
			if i >= len(s.pairs) {
				return fail("method-binding")
			}
			pair := s.pairs[i]
			d, ok := o.GroupingQuery(i)
			if !ok || pair.Source == nil || *pair.Source != binding || pair.SessionID != s.sessionID || pair.Generation != s.generation || pair.Method != d.Method {
				return fail("method-binding")
			}
			if len(indices) == 2 {
				if pair.Key.Generation != s.generation || pair.Write.SessionID != s.sessionID || pair.Read.SessionID != s.sessionID || pair.Write.Generation != s.generation || pair.Read.Generation != s.generation || pair.Write.Key != pair.Key || pair.Read.Key != pair.Key || pair.Write.Method != pair.Method || pair.Write.FrameBytes < 1 || pair.Read.FrameBytes < 1 {
					return fail("method-receipt")
				}
				uri, ok := ownedQueryURI(RoundTripRequest{Method: pair.Method, Params: pair.Params})
				var p struct {
					Position struct{ Line, Character *uint32 }
				}
				if !ok || uri != descriptor.URI || json.Unmarshal(pair.Params, &p) != nil || p.Position.Line == nil || p.Position.Character == nil || *p.Position.Line != descriptor.Line || *p.Position.Character != descriptor.Character || pair.Key.ID == 0 || (len(v.Methods) != 0 && pair.Key == v.Methods[0].Key) {
					return fail("method-query")
				}
			}
			v.Methods = append(v.Methods, pair)
		}
	}
	if _, ok := PrivateGroupingQueryEncodedBound(v); !ok {
		return fail("bounds")
	}
	original := PrivateGroupingSourceEvidence{discovery: &privateDiscoveryGroupingOriginal{view: v}}
	// Borrow only defensive copies. A callback cannot alter the retained source.
	borrowed, err := original.Snapshot(PrivateGroupingQueryMaxBytes)
	if err != nil {
		return fail("snapshot")
	}
	if err := consume(borrowed); err != nil {
		return PrivateGroupingSourceEvidence{}, err
	}
	if ctx.Err() != nil || !time.Now().Before(s.deadline) {
		return fail("liveness")
	}
	return original, nil
}
