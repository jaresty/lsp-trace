package censusacquisition

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"reflect"
	"sort"
	"strings"

	ac "lsp-trace/internal/acquisition"
	syntax "lsp-trace/internal/adr0011methodsyntax"
	"lsp-trace/internal/directionalraw"
	"lsp-trace/internal/lsp"
	wa "lsp-trace/internal/workspaceacquisition"
	"lsp-trace/sessionruntime"
)

func supplyDocument(s WorkspaceSourceObservation) sessionruntime.DocumentSupply {
	p := s.Supply
	return sessionruntime.DocumentSupply{Classification: p.Classification, SessionID: p.SessionID, Generation: p.Generation, URI: p.URI, DocumentVersion: p.DocumentVersion, Method: p.Method, Content: bytes.Clone(p.Content), Params: bytes.Clone(p.Params)}
}
func pairProof(p WorkspaceNativePair) []byte {
	pair := sessionruntime.OwnedMethodPair{SessionID: p.SessionID, Generation: p.Generation, Key: p.Key, Method: p.Method, Write: p.Write, Read: p.Read, Source: p.Source}
	raw, _ := json.Marshal(pair)
	raw = bytes.Replace(raw, []byte(`"Params":null`), append([]byte(`"Params":`), p.Params...), 1)
	return bytes.Replace(raw, []byte(`"Result":null`), append([]byte(`"Result":`), p.Result...), 1)
}

// The constructor rejects contradictory inspection views before dropping live
// capabilities. NativeProof and typed values must agree with the unique native
// execution; serialization is not permission to silently discard substitutions.
func equalDTO(a, b any) bool {
	x, e := json.Marshal(a)
	y, f := json.Marshal(b)
	return e == nil && f == nil && bytes.Equal(x, y)
}

func validateMixedCollection(ctx context.Context, c MixedCollection) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	n := c.Namespace
	if strings.TrimSpace(n.SessionID) == "" || n.Generation == 0 || strings.TrimSpace(n.CollectionEpoch) == "" || (n.PositionEncoding != "utf-8" && n.PositionEncoding != "utf-16" && n.PositionEncoding != "utf-32") {
		return errors.New("invalid mixed namespace")
	}
	if c.ExchangeLimits.MaxResponseBytes < 1 || c.ExchangeLimits.MaxResponseBytes > 1<<20 || c.ExchangeLimits.MaxMessages < 1 || c.ExchangeLimits.MaxMessages > 64 {
		return errors.New("invalid exchange bounds")
	}
	if c.Discovery.Discovery.Session != (SessionIdentity{n.SessionID, n.Generation}) {
		return errors.New("discovery namespace mismatch")
	}
	r := &mixedReplay{collection: c, sources: map[string]WorkspaceSourceObservation{}, executions: map[string]MixedExecution{}, issued: map[string]bool{}}
	for i, s := range c.Discovery.Sources {
		if i > 0 && c.Discovery.Sources[i-1].Supply.URI >= s.Supply.URI {
			return errors.New("source order/duplicate")
		}
		if err := validateObservationSupply(s, n); err != nil {
			return err
		}
		r.sources[s.Supply.URI] = s
	}
	if c.Version == MixedCollectionVersionV4 {
		if c.ScopePolicy == nil || c.ScopePolicy.ValidateRetained() != nil || c.ScopePolicy.Workspace != c.Discovery.Discovery.Workspace || len(c.SourceBoundaries) == 0 {
			return errors.New("invalid retained scope policy")
		}
	} else if c.ScopePolicy != nil || len(c.SourceBoundaries) != 0 {
		return errors.New("scope boundaries require v4")
	}
	if len(c.ReachedSources) != 0 && c.Version != MixedCollectionVersionV3 && c.Version != MixedCollectionVersionV4 {
		return errors.New("reached sources require v3")
	}
	for i, s := range c.ReachedSources {
		if _, exists := r.sources[s.Supply.URI]; exists || i > 0 && c.ReachedSources[i-1].Supply.URI >= s.Supply.URI {
			return errors.New("reached source duplicate/order")
		}
		if err := validateReachedSource(s, c); err != nil {
			return err
		}
		r.sources[s.Supply.URI] = s
	}
	keys := map[string]bool{}
	attempts := MixedAttempts{OwnerCharged: c.Attempts.OwnerCharged}
	for i, e := range c.Executions {
		if err := ctx.Err(); err != nil {
			return err
		}
		if i > 0 && c.Executions[i-1].ID >= e.ID {
			return errors.New("execution order/duplicate")
		}
		if err := r.validateExecution(e, keys); err != nil {
			return fmt.Errorf("execution %s: %w", e.ID, err)
		}
		r.executions[e.ID] = e
		switch e.Result.NativeAttempt {
		case "WRITTEN":
			attempts.KnownWrites++
		case "NO_WRITE":
			attempts.KnownNoWrite++
		case "UNKNOWN":
			attempts.Unknown++
		default:
			return errors.New("unknown native attempt state")
		}
	}
	if attempts.KnownWrites > math.MaxUint64-attempts.Unknown || attempts.OwnerCharged != attempts.KnownWrites+attempts.Unknown || attempts != c.Attempts {
		return errors.New("native attempt accounting mismatch")
	}
	for _, src := range c.ReachedSources {
		count := 0
		for _, e := range c.Executions {
			if e.Kind == "SOURCE_PREPARATION" && e.Query.Source.URI == src.Supply.URI && e.Result.Outcome == "SUCCESS" {
				count++
			}
		}
		if count != 1 {
			return errors.New("reached source requires one successful preparation")
		}
	}
	r.events = c.DiscoveryOperations
	discovery := &mixedDiscoveryReplay{owner: r, supplies: map[string]ac.OperationResult{}}
	adapter := DiscoveryAdapter{Workspace: c.Discovery.Discovery.Workspace, Files: StaticFiles(c.Discovery.Files), Filters: c.Discovery.Filters, Limits: c.Discovery.Limits, Supplier: discovery, Client: discovery}
	got, err := adapter.discoverRetained(ctx, c.Discovery.Discovery.Session)
	if err != nil {
		return fmt.Errorf("discovery replay: %w", err)
	}
	if r.index != len(r.events) || discovery.pairIndex != len(c.Discovery.Dependencies) || len(discovery.supplies) != len(c.Discovery.Sources) || !equalDTO(got, c.Discovery.Discovery) {
		return errors.New("discovery selection/dependency/source denominator mismatch")
	}
	batches, _, err := planWorkspace(got.Session, got, &c.Planning)
	if err != nil {
		return err
	}
	if !equalDTO(batches, c.Batches) || len(c.Batches) != len(c.Results) {
		return errors.New("mixed planned batch denominator/order mismatch")
	}
	for i, b := range c.Results {
		r.events, r.index, r.locals, r.localIndex = b.Operations, 0, b.LocalUses, 0
		r.boundaries, r.boundaryIndex = b.SourceBoundaries, 0
		if b.Request.Context.PositionEncoding != n.PositionEncoding || b.Request.TopmostSiblings {
			return errors.New("batch request context/expansion mismatch")
		}
		result, err := ac.AcquireMixedWithBoundary(ctx, b.Request, r)
		if err != nil {
			return fmt.Errorf("batch %d replay: %w", i, err)
		}
		if err = validateMixedBatch(result, c.Batches[i]); err != nil {
			return err
		}
		projected, err := projectionBytes(result)
		if err != nil {
			return err
		}
		if r.index != len(r.events) || r.localIndex != len(r.locals) || r.boundaryIndex != len(r.boundaries) || !bytes.Equal(projected, b.Projection) {
			return fmt.Errorf("batch %d projection/use replay mismatch", i)
		}
	}
	if r.nativeIndex != len(c.NativeUses) || r.globalLocal != len(c.LocalUses) || r.globalBoundary != len(c.SourceBoundaries) || len(r.issued) != len(c.Executions) {
		return errors.New("phantom/missing native execution/use/local use")
	}
	return ctx.Err()
}
func (r *mixedReplay) validateExecution(e MixedExecution, keys map[string]bool) error {
	src, ok := r.sources[e.Query.Source.URI]
	preparation := (r.collection.Version == MixedCollectionVersionV3 || r.collection.Version == MixedCollectionVersionV4) && e.Kind == "SOURCE_PREPARATION" && e.Query.Method == "source/prepareDocument"
	validSource := ok && e.Query.Source == sourceID(src)
	if preparation {
		validSource = e.Query.Source == (wa.SourceIdentity{URI: e.Query.Source.URI}) && (e.Result.Outcome != "SUCCESS" || ok)
		for _, selected := range r.collection.Discovery.Sources {
			if selected.Supply.URI == e.Query.Source.URI {
				validSource = false
			}
		}
		if len(e.SourceDependencies) != 0 {
			return errors.New("unresolved preparation has source dependencies")
		}
	}
	if !validSource || e.Query.Namespace != r.collection.Namespace || e.QueryKey != queryKey(e.Query, e.SourceDependencies) || e.ID != rawDigest([]byte("workspace-execution-v1\x00"+e.QueryKey)) {
		return errors.New("query/source/key mismatch")
	}
	if !preparation && len(e.SourceDependencies) == 0 {
		return errors.New("source dependencies missing")
	}
	for i, s := range e.SourceDependencies {
		known, ok := r.sources[s.URI]
		if !ok || sourceID(known) != s || i > 0 && e.SourceDependencies[i-1].URI >= s.URI {
			return errors.New("source dependency identity/order")
		}
	}
	m := e.Result
	if m.ResponseBytes < 0 || m.EvidenceBytes < m.ResponseBytes || m.TransportBytes < 0 || m.ResponseMessages < 0 {
		return errors.New("invalid exchange accounting")
	}
	switch m.Outcome {
	case "SUCCESS":
		if !m.CaptureComplete || m.Reason != "" {
			return errors.New("invalid success")
		}
	case "FAILED", "UNSUPPORTED", "BUDGET_BLOCKED", "CAPTURE_FAILED", "CAPTURE_INCOMPLETE":
		if m.Reason == "" {
			return errors.New("failure reason missing")
		}
	default:
		return errors.New("invalid outcome")
	}
	if e.Query.Method == "source/prepareDocument" {
		if preparation && m.Outcome == "SUCCESS" && m.NativeAttempt != "WRITTEN" && m.NativeAttempt != "NO_WRITE" {
			return errors.New("successful preparation requires known write accounting")
		}
		if (!preparation && (e.Kind != "SOURCE_OBSERVATION" || m.NativeAttempt != "NO_WRITE")) || e.Pair != nil || m.TransportBytes != 0 || m.ResponseMessages != 0 {
			return errors.New("source observation is not a new wire dispatch")
		}
		if m.Outcome == "SUCCESS" {
			raw, _ := json.Marshal(supplyDocument(src))
			if !bytes.Equal(raw, e.Proof) || m.ResponseBytes != len(raw) || m.EvidenceBytes != len(raw)+len(e.Query.Params) {
				return errors.New("source observation proof mismatch")
			}
		}
	} else {
		if e.Kind != "NATIVE_EXCHANGE" {
			return errors.New("native exchange kind mismatch")
		}
		switch e.Query.Method {
		case "textDocument/documentSymbol", "textDocument/prepareCallHierarchy", "textDocument/definition", "textDocument/references", "callHierarchy/incomingCalls", "callHierarchy/outgoingCalls":
		default:
			return errors.New("unknown native method")
		}
		if m.Outcome == "SUCCESS" {
			if m.TransportBytes > int64(r.collection.ExchangeLimits.MaxResponseBytes) || m.ResponseMessages > r.collection.ExchangeLimits.MaxMessages {
				return errors.New("native capture exceeds retained owner exchange bounds")
			}
			if e.Pair == nil || m.NativeAttempt != "WRITTEN" {
				return errors.New("successful native proof/attempt unavailable")
			}
			p := e.Pair
			n := r.collection.Namespace
			key := fmt.Sprintf("%d/%d", p.Key.Generation, p.Key.ID)
			if keys[key] || p.Key.ID == 0 || p.Key.Generation != n.Generation || p.SessionID != n.SessionID || p.Generation != n.Generation || p.Method != e.Query.Method || !bytes.Equal(p.Params, e.Query.Params) || p.Source == nil || p.Source.URI != src.Supply.URI || p.Source.Version != src.Supply.DocumentVersion || p.Source.SHA256 != rawDigest(src.Supply.Content) {
				return errors.New("native pair/query/source/key mismatch")
			}
			if p.Write.SessionID != p.SessionID || p.Read.SessionID != p.SessionID || p.Write.Generation != p.Generation || p.Read.Generation != p.Generation || p.Write.Key != p.Key || p.Read.Key != p.Key || p.Write.Method != p.Method || p.Write.FrameBytes <= 0 || p.Read.FrameBytes <= 0 || !observationDigest(p.Write.FrameSHA256) || !observationDigest(p.Read.FrameSHA256) {
				return errors.New("native write/read metadata mismatch")
			}
			if !json.Valid(p.Result) || !bytes.Equal(pairProof(*p), e.Proof) || m.ResponseBytes != len(p.Result) || m.EvidenceBytes != len(p.Params)+len(p.Result) || m.TransportBytes <= 0 || m.ResponseMessages < 1 {
				return fmt.Errorf("native proof bytes/accounting mismatch: method=%s valid=%t proof=%t response=%d/%d evidence=%d/%d transport=%d frame=%d messages=%d", p.Method, json.Valid(p.Result), bytes.Equal(pairProof(*p), e.Proof), m.ResponseBytes, len(p.Result), m.EvidenceBytes, len(p.Params)+len(p.Result), m.TransportBytes, p.Read.FrameBytes, m.ResponseMessages)
			}
			keys[key] = true
		}
	}
	if m.Outcome != "SUCCESS" && (e.Pair != nil || len(e.Proof) != 0) {
		return errors.New("failed execution cannot claim a retained successful result")
	}
	return nil
}

// mixedEvidenceItem is an offline ordinal link, not a WorkspaceItem. Its owner
// pointer scopes replay only. Consumer's concrete runtime type check rejects it.
type mixedEvidenceItem struct {
	owner  *mixedReplay
	origin ac.OperationDependency
}
type mixedReplay struct {
	collection                    MixedCollection
	sources                       map[string]WorkspaceSourceObservation
	executions                    map[string]MixedExecution
	issued                        map[string]bool
	events                        []MixedUse
	index                         int
	locals                        []ac.LocalUseEvent
	localIndex                    int
	nativeIndex, globalLocal      int
	boundaries                    []MixedSourceBoundary
	boundaryIndex, globalBoundary int
	useSequence                   uint64
}

func (r *mixedReplay) nextUse(binding ac.OperationBinding) error {
	if r.useSequence == math.MaxUint64 {
		return errors.New("use sequence overflow")
	}
	r.useSequence++
	if binding.UseID != fmt.Sprintf("mixed-use:%d", r.useSequence) {
		return errors.New("missing/duplicate/reordered use ordinal")
	}
	return nil
}
func (r *mixedReplay) Reserve(ctx context.Context, op ac.ScheduledOperation) (ac.OperationAdmission, error) {
	bad := func(s string) (ac.OperationAdmission, error) { return ac.OperationAdmission{}, errors.New(s) }
	if err := ctx.Err(); err != nil {
		return ac.OperationAdmission{}, err
	}
	if r.index >= len(r.events) || r.nativeIndex >= len(r.collection.NativeUses) {
		return bad("unretained scheduler operation")
	}
	event := r.events[r.index]
	r.index++
	if !equalDTO(scheduledDTO(op), event.Scheduled) {
		return bad("scheduled query/root/direction/depth/dependency mismatch")
	}
	e, ok := r.executions[event.Binding.ExecutionID]
	if !ok {
		return bad("use references absent execution")
	}
	native := scheduledDTO(op)
	uri, err := queryURI(op.Params)
	if err != nil {
		return ac.OperationAdmission{}, err
	}
	src, ok := r.sources[uri]
	preparation := (r.collection.Version == MixedCollectionVersionV3 || r.collection.Version == MixedCollectionVersionV4) && e.Kind == "SOURCE_PREPARATION"
	if !ok && !preparation {
		return bad("scheduled source absent")
	}
	if op.Source != nil {
		proof, _ := json.Marshal(supplyDocument(src))
		if op.Source.URI != uri || op.Source.LanguageID != src.Language || !bytes.Equal(op.Source.Observation, proof) {
			return bad("scheduled source observation mismatch")
		}
	}
	deps := map[wa.SourceIdentity]bool{}
	if !preparation {
		deps[sourceID(src)] = true
	}
	if preparation && (op.Source != nil || len(op.Dependencies) != 0 || op.ItemCapability != nil) {
		return bad("invalid preparation intent")
	}
	for _, d := range op.Dependencies {
		origin, ok := r.executions[d.ExecutionID]
		if !ok || !r.issued[d.ExecutionID] || origin.Query.Method != d.Method || origin.Result.Outcome != "SUCCESS" {
			return bad("dependency not previously completed")
		}
		ds := origin.Query.Source
		if origin.Kind == "SOURCE_PREPARATION" {
			ds = sourceID(r.sources[ds.URI])
		}
		deps[ds] = true
		if d.Method == "source/prepareDocument" && d.Ordinal != -1 {
			return bad("source ordinal mismatch")
		}
	}
	switch op.Method {
	case "source/prepareDocument":
		native.Params, _ = json.Marshal(struct {
			URI string `json:"uri"`
		}{uri})
	case "callHierarchy/incomingCalls", "callHierarchy/outgoingCalls":
		h, ok := op.ItemCapability.(*mixedEvidenceItem)
		if !ok || h.owner != r {
			return bad("offline evidence origin absent")
		}
		var itemOrigin *ac.OperationDependency
		for i := range op.Dependencies {
			if op.Dependencies[i].Method != "source/prepareDocument" {
				if itemOrigin != nil {
					return bad("multiple item origins")
				}
				itemOrigin = &op.Dependencies[i]
			}
		}
		if itemOrigin == nil || *itemOrigin != h.origin {
			return bad("item origin ordinal mismatch")
		}
		origin := r.executions[h.origin.ExecutionID]
		if origin.Pair == nil {
			return bad("item origin native result missing")
		}
		token, err := directionalraw.ItemToken(origin.Pair.Result, h.origin.Method, h.origin.Ordinal)
		if err != nil {
			return ac.OperationAdmission{}, err
		}
		var provided struct {
			Item lsp.CallHierarchyItem `json:"item"`
		}
		var retained lsp.CallHierarchyItem
		if json.Unmarshal(op.Params, &provided) != nil || json.Unmarshal(token, &retained) != nil || !equalDTO(provided.Item, retained) {
			return bad("item native projection mismatch")
		}
		native.Params = append(append([]byte(`{"item":`), token...), '}')
	default:
		if op.ItemCapability != nil {
			return bad("unexpected offline item")
		}
	}
	global := r.collection.NativeUses[r.nativeIndex]
	r.nativeIndex++
	if !equalDTO(native, global.Scheduled) || event.Binding != global.Binding {
		return bad("native use lexical/query join mismatch")
	}
	if err := r.nextUse(event.Binding); err != nil {
		return ac.OperationAdmission{}, err
	}
	sources := make([]wa.SourceIdentity, 0, len(deps))
	for d := range deps {
		sources = append(sources, d)
	}
	sort.Slice(sources, func(i, j int) bool { return sources[i].URI < sources[j].URI })
	identity := sourceID(src)
	if preparation {
		identity = wa.SourceIdentity{URI: uri}
	}
	q := wa.QueryIdentity{Namespace: r.collection.Namespace, Source: identity, Method: op.Method, Params: native.Params}
	if preparation && len(sources) == 0 {
		sources = nil
	}
	if !equalDTO(q, e.Query) || !equalDTO(sources, e.SourceDependencies) {
		return bad("native execution query/dependency mismatch")
	}
	wasIssued := r.issued[e.ID]
	disposition := ac.OperationIssued
	meta := e.Result
	if wasIssued {
		disposition = ac.OperationReused
		if e.Result.Outcome != "SUCCESS" {
			disposition = ac.OperationSpent
		}
		if e.Result.ResponseBytes > op.Limits.MaxResponseBytes || e.Result.EvidenceBytes > op.Limits.MaxEvidenceBytes || e.Result.TransportBytes > int64(op.Limits.MaxResponseBytes) || e.Result.ResponseMessages > op.Limits.MaxMessages {
			disposition = ac.OperationRefused
			meta = MixedResultMeta{Outcome: "CAPTURE_INCOMPLETE", Reason: "incompatible retained exchange", NativeAttempt: "UNKNOWN"}
		}
	}
	if event.Binding.Disposition != disposition || meta != event.Result {
		return bad("execution disposition/result/attempt substitution")
	}
	result, err := r.result(e, event.Binding, meta)
	if err != nil {
		return ac.OperationAdmission{}, err
	}
	r.issued[e.ID] = true
	if !wasIssued {
		return ac.OperationAdmission{Binding: event.Binding, Native: mixedFrozenResult{result}}, nil
	}
	return ac.OperationAdmission{Binding: event.Binding, Completed: &result}, nil
}

// This executor only returns frozen evidence. It has no runtime or IO reference.
type mixedFrozenResult struct{ result ac.OperationResult }

func (f mixedFrozenResult) Execute(context.Context) ac.OperationResult { return f.result }
func (r *mixedReplay) result(e MixedExecution, b ac.OperationBinding, m MixedResultMeta) (ac.OperationResult, error) {
	out := ac.OperationResult{Binding: b, Outcome: m.Outcome, Reason: m.Reason, CaptureComplete: m.CaptureComplete, EvidenceBytes: m.EvidenceBytes, ResponseBytes: m.ResponseBytes, TransportBytes: m.TransportBytes, ResponseMessages: m.ResponseMessages}
	if m.NativeAttempt != "UNKNOWN" {
		v := m.NativeAttempt == "WRITTEN"
		out.Attempted = &v
	}
	if m.Outcome != "SUCCESS" {
		return out, nil
	}
	if e.Result.Outcome != "SUCCESS" || (e.Kind != "SOURCE_OBSERVATION" && e.Kind != "SOURCE_PREPARATION" && e.Pair == nil) {
		return out, errors.New("successful view without native result")
	}
	out.NativeProof = bytes.Clone(e.Proof)
	if e.Kind == "SOURCE_OBSERVATION" || e.Kind == "SOURCE_PREPARATION" {
		src := r.sources[e.Query.Source.URI]
		out.Value.Supply = &ac.Supply{URI: src.Supply.URI, LanguageID: src.Language, Observation: bytes.Clone(e.Proof)}
		return out, nil
	}
	raw := e.Pair.Result
	count := 0
	switch e.Query.Method {
	case "textDocument/documentSymbol":
		var v []lsp.DocumentSymbol
		if err := json.Unmarshal(raw, &v); err != nil {
			return out, err
		}
		out.Value.Symbols = &v
	case "textDocument/prepareCallHierarchy":
		var v []lsp.CallHierarchyItem
		if err := json.Unmarshal(raw, &v); err != nil {
			return out, err
		}
		out.Value.Prepared = &v
		count = len(v)
	case "callHierarchy/incomingCalls":
		var v []lsp.CallHierarchyIncomingCall
		if err := json.Unmarshal(raw, &v); err != nil {
			return out, err
		}
		out.Value.Incoming = &v
		count = len(v)
	case "callHierarchy/outgoingCalls":
		var v []lsp.CallHierarchyOutgoingCall
		if err := json.Unmarshal(raw, &v); err != nil {
			return out, err
		}
		out.Value.Outgoing = &v
		count = len(v)
	case "textDocument/definition", "textDocument/references":
		if len(raw) == math.MaxInt {
			return out, errors.New("native length overflow")
		}
		parsed, err := syntax.ParseRaw(e.Query.Method, raw, len(raw)+1)
		if err != nil {
			return out, err
		}
		out.Value.Locations = &ac.DefinitionObservation{Pair: bytes.Clone(e.Proof), Locations: parsed}
	}
	for i := 0; i < count; i++ {
		out.Value.ItemCapabilities = append(out.Value.ItemCapabilities, &mixedEvidenceItem{r, ac.OperationDependency{ExecutionID: e.ID, Method: e.Query.Method, Ordinal: i}})
	}
	return out, nil
}
func (r *mixedReplay) RecordLocalUse(ctx context.Context, u ac.LocalOperationUse) (ac.OperationBinding, error) {
	if err := ctx.Err(); err != nil {
		return ac.OperationBinding{}, err
	}
	if r.localIndex >= len(r.locals) || r.globalLocal >= len(r.collection.LocalUses) {
		return ac.OperationBinding{}, errors.New("phantom local use")
	}
	local := r.locals[r.localIndex]
	global := r.collection.LocalUses[r.globalLocal]
	r.localIndex++
	r.globalLocal++
	if !reflect.DeepEqual(local.Use, u) || !reflect.DeepEqual(local, global) || local.Binding.ExecutionID != u.ExecutionID || local.Binding.Disposition != ac.OperationReused || !r.issued[u.ExecutionID] || r.executions[u.ExecutionID].Result.Outcome != "SUCCESS" {
		return ac.OperationBinding{}, errors.New("local-use root/direction/depth/execution mismatch")
	}
	if err := r.nextUse(local.Binding); err != nil {
		return ac.OperationBinding{}, err
	}
	return local.Binding, nil
}

type mixedDiscoveryReplay struct {
	owner     *mixedReplay
	supplies  map[string]ac.OperationResult
	pairIndex int
}

func (*mixedDiscoveryReplay) SupportsDocumentSymbols() bool { return true }
func (*mixedDiscoveryReplay) SupportsCallHierarchy() bool   { return true }
func (d *mixedDiscoveryReplay) Supply(ctx context.Context, f SourceFile) error {
	src, ok := d.owner.sources[f.URI]
	if !ok || src.Language != f.LanguageID {
		return errors.New("discovery supplied source missing")
	}
	if _, ok := d.supplies[f.URI]; ok {
		return nil
	}
	v, err := d.call(ctx, f.URI, "source/prepareDocument", struct {
		URI string `json:"uri"`
	}{f.URI})
	if err == nil {
		d.supplies[f.URI] = v
	}
	return err
}
func (d *mixedDiscoveryReplay) call(ctx context.Context, uri, method string, params any) (ac.OperationResult, error) {
	raw, err := json.Marshal(params)
	if err != nil {
		return ac.OperationResult{}, err
	}
	r := d.owner
	n := r.collection.Namespace
	l := r.collection.ExchangeLimits
	if len(raw) > math.MaxInt-l.MaxResponseBytes {
		return ac.OperationResult{}, errors.New("discovery exchange length overflow")
	}
	op := ac.ScheduledOperation{Context: ac.AcquisitionContext{ID: "discovery:" + n.CollectionEpoch, SessionID: n.SessionID, Generation: n.Generation, PositionEncoding: n.PositionEncoding}, Sequence: r.index, TargetID: uri, Method: method, Params: raw, Limits: ac.Limits{MaxResponseBytes: l.MaxResponseBytes, MaxMessages: l.MaxMessages, MaxEvidenceBytes: l.MaxResponseBytes + len(raw)}}
	if method != "source/prepareDocument" {
		s, ok := d.supplies[uri]
		if !ok {
			return ac.OperationResult{}, errors.New("missing discovery source dependency")
		}
		op.Source = s.Value.Supply
		op.Dependencies = []ac.OperationDependency{{ExecutionID: s.Binding.ExecutionID, Method: "source/prepareDocument", Ordinal: -1}}
	}
	a, err := r.Reserve(ctx, op)
	if err != nil {
		return ac.OperationResult{}, err
	}
	var result ac.OperationResult
	if a.Native != nil {
		result = a.Native.Execute(ctx)
	} else if a.Completed != nil {
		result = *a.Completed
	} else {
		return result, errors.New("missing discovery replay result")
	}
	result.Binding = a.Binding
	if result.Outcome != "SUCCESS" || !result.CaptureComplete {
		return result, fmt.Errorf("managed discovery %s: %s %s", method, result.Outcome, result.Reason)
	}
	if method != "source/prepareDocument" {
		if d.pairIndex >= len(r.collection.Discovery.Dependencies) || !equalDTO(r.collection.Discovery.Dependencies[d.pairIndex], r.executions[a.Binding.ExecutionID].Pair) {
			return result, errors.New("discovery native pair mismatch")
		}
		d.pairIndex++
	}
	return result, nil
}
func (d *mixedDiscoveryReplay) DocumentSymbols(ctx context.Context, p lsp.DocumentSymbolParams) ([]lsp.DocumentSymbol, error) {
	v, e := d.call(ctx, p.TextDocument.URI, "textDocument/documentSymbol", p)
	if e != nil {
		return nil, e
	}
	if v.Value.Symbols == nil {
		return nil, errors.New("symbol result unavailable")
	}
	return *v.Value.Symbols, nil
}
func (d *mixedDiscoveryReplay) PrepareCallHierarchy(ctx context.Context, p lsp.PrepareCallHierarchyParams) ([]lsp.CallHierarchyItem, error) {
	v, e := d.call(ctx, p.TextDocument.URI, "textDocument/prepareCallHierarchy", p)
	if e != nil {
		return nil, e
	}
	if v.Value.Prepared == nil {
		return nil, errors.New("preparation result unavailable")
	}
	return *v.Value.Prepared, nil
}
