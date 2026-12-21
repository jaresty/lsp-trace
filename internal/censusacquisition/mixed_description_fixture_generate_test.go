//go:build fixturegen

package censusacquisition

// This producer invents synthetic wire/source literals. It does not run a
// provider or create runtime capabilities. OpenMixedSeal must independently
// replay every recorded join before any output is written.
import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"sort"
	"strings"
	"testing"
	"time"

	ac "lsp-trace/internal/acquisition"
	"lsp-trace/internal/directionalraw"
	"lsp-trace/internal/lsp"
	"lsp-trace/internal/lspwire"
	wa "lsp-trace/internal/workspaceacquisition"
	"lsp-trace/sessionruntime"
)

var descriptionFixtureOutput = flag.String("description-fixture-output", "", "explicit synthetic fixture output path (required)")
var descriptionFixtureCalls = flag.Bool("description-fixture-calls", false, "include controlled cross-file calls, definitions and unavailable references")

func fixtureJSON(v any) []byte {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return b
}

type descriptionFixtureProducer struct {
	c        MixedCollection
	replay   *mixedReplay
	events   []MixedUse
	locals   []ac.LocalUseEvent
	supplies map[string]ac.OperationResult
	sequence uint64
}

func (p *descriptionFixtureProducer) Reserve(ctx context.Context, op ac.ScheduledOperation) (ac.OperationAdmission, error) {
	native := scheduledDTO(op)
	uri, err := queryURI(op.Params)
	if err != nil {
		return ac.OperationAdmission{}, err
	}
	src, ok := p.replay.sources[uri]
	if !ok {
		return ac.OperationAdmission{}, fmt.Errorf("synthetic source missing: %s", uri)
	}
	deps := map[wa.SourceIdentity]bool{sourceID(src): true}
	for _, d := range op.Dependencies {
		deps[p.replay.executions[d.ExecutionID].Query.Source] = true
	}
	sources := make([]wa.SourceIdentity, 0, len(deps))
	for s := range deps {
		sources = append(sources, s)
	}
	sort.Slice(sources, func(i, j int) bool { return sources[i].URI < sources[j].URI })
	switch op.Method {
	case "source/prepareDocument":
		native.Params = fixtureJSON(struct {
			URI string `json:"uri"`
		}{uri})
	case "callHierarchy/incomingCalls", "callHierarchy/outgoingCalls":
		h, ok := op.ItemCapability.(*mixedEvidenceItem)
		if !ok {
			return ac.OperationAdmission{}, fmt.Errorf("synthetic item origin missing")
		}
		origin := p.replay.executions[h.origin.ExecutionID]
		token, e := directionalraw.ItemToken(origin.Pair.Result, h.origin.Method, h.origin.Ordinal)
		if e != nil {
			return ac.OperationAdmission{}, e
		}
		native.Params = append(append([]byte(`{"item":`), token...), '}')
	}
	q := wa.QueryIdentity{Namespace: p.c.Namespace, Source: sourceID(src), Method: op.Method, Params: native.Params}
	key := queryKey(q, sources)
	id := rawDigest([]byte("workspace-execution-v1\x00" + key))
	e, reused := p.replay.executions[id]
	if !reused {
		e = MixedExecution{ID: id, QueryKey: key, Query: q, SourceDependencies: sources}
		if op.Method == "source/prepareDocument" {
			e.Kind = "SOURCE_OBSERVATION"
			e.Proof = fixtureJSON(supplyDocument(src))
			e.Result = MixedResultMeta{Outcome: "SUCCESS", CaptureComplete: true, ResponseBytes: len(e.Proof), EvidenceBytes: len(e.Proof) + len(q.Params), NativeAttempt: "NO_WRITE"}
			p.c.Attempts.KnownNoWrite++
		} else {
			item := lsp.CallHierarchyItem{Name: "Synthetic", Kind: 12, URI: uri, Range: lsp.Range{Start: lsp.Position{Line: 1}, End: lsp.Position{Line: 1, Character: 19}}, SelectionRange: lsp.Range{Start: lsp.Position{Line: 1, Character: 5}, End: lsp.Position{Line: 1, Character: 14}}}
			result := []byte(`[]`)
			switch op.Method {
			case "textDocument/documentSymbol":
				result = fixtureJSON([]lsp.DocumentSymbol{{Name: item.Name, Kind: item.Kind, Range: item.Range, SelectionRange: item.SelectionRange}})
			case "textDocument/prepareCallHierarchy":
				result = fixtureJSON([]lsp.CallHierarchyItem{item})
			case "textDocument/definition", "textDocument/references", "callHierarchy/incomingCalls", "callHierarchy/outgoingCalls":
				if *descriptionFixtureCalls {
					peer := item
					peer.URI = strings.Replace(uri, "a.go", "b.go", 1)
					switch op.Method {
					case "textDocument/definition":
						result = fixtureJSON([]lsp.Location{{URI: uri, Range: &item.SelectionRange}})
					case "callHierarchy/outgoingCalls":
						if strings.HasSuffix(uri, "a.go") {
							result = fixtureJSON([]lsp.CallHierarchyOutgoingCall{{To: peer, FromRanges: []lsp.Range{item.SelectionRange}}})
						}
					case "callHierarchy/incomingCalls":
						if strings.HasSuffix(uri, "b.go") {
							peer.URI = strings.Replace(uri, "b.go", "a.go", 1)
							result = fixtureJSON([]lsp.CallHierarchyIncomingCall{{From: peer, FromRanges: []lsp.Range{peer.SelectionRange}}})
						}
					}
				}
			default:
				return ac.OperationAdmission{}, fmt.Errorf("unexpected synthetic method %s", op.Method)
			}
			requestKey := lspwire.RequestKey{Generation: p.c.Namespace.Generation, ID: uint64(len(p.replay.executions) + 1)}
			requestFrame := fixtureJSON(map[string]any{"jsonrpc": "2.0", "id": requestKey.ID, "method": op.Method, "params": json.RawMessage(native.Params)})
			responseFrame := fixtureJSON(map[string]any{"jsonrpc": "2.0", "id": requestKey.ID, "result": json.RawMessage(result)})
			requestFrame = append([]byte(fmt.Sprintf("Content-Length: %d\r\n\r\n", len(requestFrame))), requestFrame...)
			responseFrame = append([]byte(fmt.Sprintf("Content-Length: %d\r\n\r\n", len(responseFrame))), responseFrame...)
			pair := WorkspaceNativePair{SessionID: p.c.Namespace.SessionID, Generation: p.c.Namespace.Generation, Key: requestKey, Method: op.Method, Params: native.Params, Result: result, Source: &sessionruntime.OwnedDocumentBinding{URI: uri, Version: 1, SHA256: rawDigest(src.Supply.Content)}}
			pair.Write = sessionruntime.RequestWriteObservation{SessionID: pair.SessionID, Generation: pair.Generation, Key: requestKey, Method: op.Method, FrameBytes: int64(len(requestFrame)), FrameSHA256: rawDigest(requestFrame)}
			pair.Read = sessionruntime.ResponseReadObservation{SessionID: pair.SessionID, Generation: pair.Generation, Key: requestKey, FrameBytes: int64(len(responseFrame)), FrameSHA256: rawDigest(responseFrame)}
			e.Kind = "NATIVE_EXCHANGE"
			e.Pair = &pair
			e.Proof = pairProof(pair)
			e.Result = MixedResultMeta{Outcome: "SUCCESS", CaptureComplete: true, ResponseBytes: len(result), EvidenceBytes: len(native.Params) + len(result), TransportBytes: int64(len(responseFrame)), ResponseMessages: 1, NativeAttempt: "WRITTEN"}
			p.c.Attempts.KnownWrites++
			p.c.Attempts.OwnerCharged++
			if *descriptionFixtureCalls && op.Method == "textDocument/references" && strings.HasSuffix(uri, "b.go") {
				e.Pair = nil
				e.Proof = nil
				e.Result = MixedResultMeta{Outcome: "UNSUPPORTED", Reason: "controlled unavailable reference facet", NativeAttempt: "NO_WRITE"}
				p.c.Attempts.KnownWrites--
				p.c.Attempts.OwnerCharged--
				p.c.Attempts.KnownNoWrite++
			}
		}
		p.replay.executions[id] = e
	}
	p.sequence++
	binding := ac.OperationBinding{ExecutionID: id, UseID: fmt.Sprintf("mixed-use:%d", p.sequence), Disposition: ac.OperationIssued}
	if reused {
		binding.Disposition = ac.OperationReused
	}
	result, err := p.replay.result(e, binding, e.Result)
	if err != nil {
		return ac.OperationAdmission{}, err
	}
	p.events = append(p.events, MixedUse{Scheduled: scheduledDTO(op), Binding: binding, Result: e.Result})
	p.c.NativeUses = append(p.c.NativeUses, MixedNativeUse{Scheduled: native, Binding: binding})
	if reused {
		return ac.OperationAdmission{Binding: binding, Completed: &result}, nil
	}
	return ac.OperationAdmission{Binding: binding, Native: mixedFrozenResult{result}}, nil
}
func (p *descriptionFixtureProducer) RecordLocalUse(_ context.Context, u ac.LocalOperationUse) (ac.OperationBinding, error) {
	p.sequence++
	b := ac.OperationBinding{ExecutionID: u.ExecutionID, UseID: fmt.Sprintf("mixed-use:%d", p.sequence), Disposition: ac.OperationReused}
	e := ac.LocalUseEvent{Use: u, Binding: b}
	p.locals = append(p.locals, e)
	p.c.LocalUses = append(p.c.LocalUses, e)
	return b, nil
}
func (*descriptionFixtureProducer) SupportsDocumentSymbols() bool { return true }
func (*descriptionFixtureProducer) SupportsCallHierarchy() bool   { return true }
func (p *descriptionFixtureProducer) call(ctx context.Context, uri, method string, params any) (ac.OperationResult, error) {
	raw := fixtureJSON(params)
	n := p.c.Namespace
	l := p.c.ExchangeLimits
	op := ac.ScheduledOperation{Context: ac.AcquisitionContext{ID: "discovery:" + n.CollectionEpoch, SessionID: n.SessionID, Generation: n.Generation, PositionEncoding: n.PositionEncoding}, Sequence: len(p.events), TargetID: uri, Method: method, Params: raw, Limits: ac.Limits{MaxResponseBytes: l.MaxResponseBytes, MaxMessages: l.MaxMessages, MaxEvidenceBytes: l.MaxResponseBytes + len(raw)}}
	if method != "source/prepareDocument" {
		s := p.supplies[uri]
		op.Source = s.Value.Supply
		op.Dependencies = []ac.OperationDependency{{ExecutionID: s.Binding.ExecutionID, Method: "source/prepareDocument", Ordinal: -1}}
	}
	a, err := p.Reserve(ctx, op)
	if err != nil {
		return ac.OperationResult{}, err
	}
	var result ac.OperationResult
	if a.Completed != nil {
		result = *a.Completed
	} else {
		result = a.Native.Execute(ctx)
	}
	if method != "source/prepareDocument" {
		p.c.Discovery.Dependencies = append(p.c.Discovery.Dependencies, *p.replay.executions[a.Binding.ExecutionID].Pair)
	}
	return result, nil
}
func (p *descriptionFixtureProducer) Supply(ctx context.Context, f SourceFile) error {
	if _, ok := p.supplies[f.URI]; ok {
		return nil
	}
	v, e := p.call(ctx, f.URI, "source/prepareDocument", struct {
		URI string `json:"uri"`
	}{f.URI})
	if e == nil {
		p.supplies[f.URI] = v
	}
	return e
}
func (p *descriptionFixtureProducer) DocumentSymbols(ctx context.Context, v lsp.DocumentSymbolParams) ([]lsp.DocumentSymbol, error) {
	r, e := p.call(ctx, v.TextDocument.URI, "textDocument/documentSymbol", v)
	if e != nil {
		return nil, e
	}
	return *r.Value.Symbols, nil
}
func (p *descriptionFixtureProducer) PrepareCallHierarchy(ctx context.Context, v lsp.PrepareCallHierarchyParams) ([]lsp.CallHierarchyItem, error) {
	r, e := p.call(ctx, v.TextDocument.URI, "textDocument/prepareCallHierarchy", v)
	if e != nil {
		return nil, e
	}
	return *r.Value.Prepared, nil
}

func TestGenerateDescriptionReviewFixture(t *testing.T) {
	if *descriptionFixtureOutput == "" {
		t.Fatal("explicit -description-fixture-output required")
	}
	ctx := context.Background()
	n := wa.Namespace{SessionID: "synthetic-description-review", Generation: 1, CollectionEpoch: "synthetic-v1", PositionEncoding: "utf-16"}
	p := &descriptionFixtureProducer{c: MixedCollection{Version: MixedCollectionVersion, SchemaSHA256: MixedCollectionSchemaSHA256, ClaimCeiling: MixedCollectionCeiling, Namespace: n, ExchangeLimits: wa.Limits{MaxResponseBytes: 1 << 20, MaxMessages: 64}, Planning: PlanningConfig{DownDepth: 1, UpDepth: 1, MaxBatchTargets: 1}}, supplies: map[string]ac.OperationResult{}}
	p.replay = &mixedReplay{sources: map[string]WorkspaceSourceObservation{}, executions: map[string]MixedExecution{}}
	for _, name := range []string{"a.go", "b.go"} {
		uri := "file:///synthetic/description-review/" + name
		content := []byte("package synthetic\nfunc Synthetic() {}\n")
		params := fixtureJSON(map[string]any{"textDocument": map[string]any{"uri": uri, "languageId": "go", "version": 1, "text": string(content)}})
		s := WorkspaceSourceObservation{Language: "go", Encoding: n.PositionEncoding, Supply: WorkspaceSupplyEvidence{Classification: "LSP_SUPPLIED", SessionID: n.SessionID, Generation: n.Generation, URI: uri, DocumentVersion: 1, Method: "textDocument/didOpen", Content: content, Params: params}}
		p.replay.sources[uri] = s
		p.c.Discovery.Sources = append(p.c.Discovery.Sources, s)
		p.c.Discovery.Files = append(p.c.Discovery.Files, SourceFile{Path: name, URI: uri, LanguageID: "go"})
	}
	if *descriptionFixtureCalls {
		p.c.Discovery.Files = append(p.c.Discovery.Files, SourceFile{Path: "excluded.go", URI: "file:///synthetic/description-review/excluded.go", LanguageID: "go"})
		p.c.Discovery.Filters = Filters{Excludes: []string{"excluded.go"}}
	}
	d, err := (DiscoveryAdapter{Workspace: "/synthetic/description-review", Files: StaticFiles(p.c.Discovery.Files), Filters: p.c.Discovery.Filters, Supplier: p, Client: p}).Discover(ctx, SessionIdentity{n.SessionID, n.Generation})
	if err != nil {
		t.Fatal(err)
	}
	p.c.Discovery.Discovery = d
	p.c.DiscoveryOperations = p.events
	p.events = nil
	if len(d.Targets) != 2 {
		t.Fatalf("synthetic discovery roots=%d", len(d.Targets))
	}
	p.c.Batches, _, err = planWorkspace(d.Session, d, &p.c.Planning)
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range p.c.Batches {
		q := ac.Request{Mode: ac.Slice, Context: ac.AcquisitionContext{ID: b.BatchID, SessionID: n.SessionID, Generation: n.Generation, PositionEncoding: n.PositionEncoding}, Limits: ac.Limits{MaxNodes: 100, MaxRequests: new(100), MaxEvidenceBytes: 1 << 20, MaxPathWork: 1000, Timeout: time.Second, RequestTimeout: time.Second, MaxResponseBytes: 1 << 20, MaxMessages: 64}}
		for i, target := range b.Targets {
			line, ch := target.Position().Line, target.Position().Character
			a := ac.Target{ID: batchTargetID(i, target), Locator: ac.Locator{URI: target.URI, LanguageID: target.LanguageID, Line: &line, Character: &ch}, DownDepth: b.DownDepth, UpDepth: b.UpDepth}
			if i == 0 {
				q.Root = a
			} else {
				q.RequiredTargets = append(q.RequiredTargets, a)
			}
		}
		r, e := ac.AcquireMixedWithBoundary(ctx, q, p)
		if e != nil {
			t.Fatal(e)
		}
		if e = validateMixedBatch(r, b); e != nil {
			t.Fatal(e)
		}
		projection, e := projectionBytes(r)
		if e != nil {
			t.Fatal(e)
		}
		p.c.Results = append(p.c.Results, MixedBatch{Request: r.Request, Projection: projection, Operations: p.events, LocalUses: p.locals})
		p.events = nil
		p.locals = nil
	}
	for _, e := range p.replay.executions {
		p.c.Executions = append(p.c.Executions, e)
	}
	sort.Slice(p.c.Executions, func(i, j int) bool { return p.c.Executions[i].ID < p.c.Executions[j].ID })
	raw := append(fixtureJSON(p.c), '\n')
	digest := rawDigest(raw)
	if _, err = OpenMixedSeal(ctx, raw, digest); err != nil {
		t.Fatal("synthetic seal replay:", err)
	}
	if err = os.WriteFile(*descriptionFixtureOutput, raw, 0600); err != nil {
		t.Fatal(err)
	}
	t.Logf("SYNTHETIC ONLY digest=%s bytes=%d roots=%d", digest, len(raw), len(d.Targets))
}
