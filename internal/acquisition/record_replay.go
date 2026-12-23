package acquisition

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	syntax "lsp-trace/internal/adr0011methodsyntax"
	"strings"

	"lsp-trace/internal/graph"
	"lsp-trace/internal/lsp"
)

// Replay consumes only observation inputs, never resolution/expansion reports.
// Explicit interruptions are consistency declarations, not event authentication.
type recordReplay struct {
	supplies   map[string]SupplyMetadata
	protocols  map[string]json.RawMessage
	owner      SymbolOriginal
	input      ReplayInput
	cacheStops map[cacheQueryCoordinate]CacheQueryStop
	next       int
	err        error
	ctx        *replayContext
	visits     map[string]int
	// Closed constructor normalization; nil for all ordinary validation replay.
	privateNormalize func(*runner, string, string, string, any) (RequestRecord, error)
}
type cacheQueryCoordinate struct {
	target    string
	direction Direction
	visit     int
}

type replayContext struct {
	context.Context
	cancelled error
}

func (c *replayContext) Err() error { return c.cancelled }
func (c *replayContext) cancel(reason string) {
	if c.cancelled != nil {
		return
	}
	if reason == context.DeadlineExceeded.Error() {
		c.cancelled = context.DeadlineExceeded
	} else {
		c.cancelled = context.Canceled
	}
}

type replaySupplier struct{ Client }

type normalizedDocumentSymbol struct {
	Name           string                     `json:"name"`
	Detail         string                     `json:"detail,omitempty"`
	Kind           int                        `json:"kind"`
	Range          lsp.Range                  `json:"range"`
	SelectionRange lsp.Range                  `json:"selectionRange"`
	Children       []normalizedDocumentSymbol `json:"children,omitempty"`
	Flat           bool                       `json:"flat,omitempty"`
	ContainerName  string                     `json:"containerName,omitempty"`
}

func replayDocumentSymbols(symbols []normalizedDocumentSymbol) []lsp.DocumentSymbol {
	out := make([]lsp.DocumentSymbol, len(symbols))
	for i, symbol := range symbols {
		out[i] = lsp.DocumentSymbol{
			Name:           symbol.Name,
			Detail:         symbol.Detail,
			Kind:           symbol.Kind,
			Range:          symbol.Range,
			SelectionRange: symbol.SelectionRange,
			Children:       replayDocumentSymbols(symbol.Children),
			Flat:           symbol.Flat,
			ContainerName:  symbol.ContainerName,
		}
	}
	return out
}

func (replaySupplier) PrepareDocument(context.Context, AcquisitionContext, Locator) (Supply, error) {
	return Supply{}, errors.New("replay must not call a supplier")
}
func sameJSON(a, b any) bool {
	x, e := json.Marshal(a)
	y, f := json.Marshal(b)
	return e == nil && f == nil && bytes.Equal(x, y)
}

func validateRecordReplay(r Result) error { return validateRecordReplayWithOwner(r, nil) }
func validateRecordReplayWithOwner(r Result, owner SymbolOriginal) error {
	_, err := replayRecordResultWithOwner(r, owner)
	return err
}

// ReplaySiblingCandidatesForProjection recovers the exact declaration-bearing
// sibling evidence from admitted operation records. Native V3 serialization omits
// document_symbol, so later projections must not infer it from candidate nodes.
// This reuses ordinary replay and never invokes providers or source suppliers.
func ReplaySiblingCandidatesForProjection(r Result) ([]graph.SiblingCandidate, error) {
	if err := ValidateResult(r); err != nil {
		return nil, err
	}
	replayed, err := replayRecordResultWithOwner(r, nil)
	if err != nil {
		return nil, err
	}
	return replayed.Graph.SiblingCandidates, nil
}

// ReplayRecords reconstructs acquisition views without a retained Result, a
// provider, a workspace, or a V2 envelope. Original record bytes/charges remain
// authoritative observations. It is a replay constructor, not source admission.
func ReplayRecords(in ReplayInput) (ReplayedAcquisition, error) {
	return replayRecordsWithOwner(in, nil)
}

// The existing compact-symbol legacy owner can resolve original observation
// bytes; it supplies no target, graph, connection or completeness reports.
func replayRecordsWithOwner(in ReplayInput, owner SymbolOriginal) (ReplayedAcquisition, error) {
	return replayRecordsWithMetadata(in, owner, nil, nil)
}
func replayRecordsWithMetadata(in ReplayInput, owner SymbolOriginal, supplies map[string]SupplyMetadata, protocols map[string]json.RawMessage) (ReplayedAcquisition, error) {
	if in.Policy != Policy && in.Policy != MixedRelationPolicy {
		return ReplayedAcquisition{}, errors.New("unknown replay policy")
	}
	if in.Request.SelfResolutionPolicy != "" && in.Policy != MixedRelationPolicy {
		return ReplayedAcquisition{}, errors.New("self-resolution policy requires mixed acquisition")
	}
	if err := validateRequest(in.Request, in.Policy == MixedRelationPolicy && in.Request.folderGroupWidth != 0); err != nil {
		return ReplayedAcquisition{}, err
	}
	rc := &replayContext{Context: context.Background()}
	p := &recordReplay{protocols: protocols, supplies: supplies, owner: owner, input: in, ctx: rc, visits: map[string]int{}, cacheStops: map[cacheQueryCoordinate]CacheQueryStop{}}
	for _, stop := range in.CacheStops {
		key := cacheQueryCoordinate{stop.TargetID, stop.Direction, stop.Visit}
		if _, duplicate := p.cacheStops[key]; duplicate || stop.Visit < 0 || (stop.Direction != Outgoing && stop.Direction != IncomingDirection) || !cancellationReason(stop.Reason) {
			return ReplayedAcquisition{}, errors.New("invalid or duplicate cache-stop coordinate")
		}
		p.cacheStops[key] = stop
	}
	c := &runner{ctx: rc, replay: p, result: Result{Request: in.Request, Policy: in.Policy, PathProjection: "NATIVE_CALLS_CALLER_TO_CALLEE_UNIT_GROUP_HOPS_V1", AcquisitionComplete: true}, items: map[string]lsp.CallHierarchyItem{}, nodes: map[string]graph.Node{}, resolutions: map[string]Resolution{}, queries: map[string]queryResult{}}
	for _, rec := range in.Records {
		if rec.Method == "source/prepareDocument" {
			c.client = replaySupplier{}
			break
		}
	}
	err := c.acquireEvidence()
	if p.err != nil {
		return ReplayedAcquisition{}, p.err
	}
	if err != nil {
		return ReplayedAcquisition{}, fmt.Errorf("record replay: %w", err)
	}
	if p.next != len(in.Records) || len(p.cacheStops) != 0 {
		return ReplayedAcquisition{}, errors.New("unconsumed acquisition records or cache-stop coordinates")
	}
	if err := replayPathAccounting(&c.result, rc.Err() != nil, in.PathStop); err != nil {
		return ReplayedAcquisition{}, err
	}
	c.result.finalizeRequestCompletion()
	return ReplayedAcquisition{Result: c.result, Siblings: c.result.Graph.SiblingCandidates}, nil
}

func replayRecordResultWithOwner(r Result, owner SymbolOriginal) (Result, error) {
	out, err := replayRecordsWithOwner(legacyReplayInput(r), owner)
	if err != nil {
		return Result{}, err
	}
	replayed := out.Result
	if !sameJSON(r.RequestCompletion, replayed.RequestCompletion) {
		return Result{}, errors.New("request completion differs from deterministic replay")
	}
	if r.PathProjection != replayed.PathProjection || len(r.Targets) != len(replayed.Targets) {
		return Result{}, errors.New("replay projection or target count mismatch")
	}
	for i, t := range r.Targets {
		got := replayed.Targets[i]
		if !sameJSON(t.Connection, got.Connection) {
			return Result{}, errors.New("connection differs from shared path-budget replay")
		}
		if !sameJSON(t.Resolution, got.Resolution) || t.Admission != got.Admission || !sameJSON(t.Outgoing, got.Outgoing) || !sameJSON(t.Incoming, got.Incoming) {
			return Result{}, fmt.Errorf("target %s differs from retained-request replay", t.Requested.ID)
		}
	}
	if !sameJSON(r.References, replayed.References) || !sameJSON(r.Definitions, replayed.Definitions) || !sameJSON(r.DefinitionGaps, replayed.DefinitionGaps) {
		return Result{}, errors.New("definition bindings differ from retained operations")
	}
	if !sameJSON(r.Supplies, replayed.Supplies) {
		return Result{}, errors.New("supplies differ from actual supply operation results")
	}
	if !sameJSON(r.EdgeObservations, replayed.EdgeObservations) {
		return Result{}, errors.New("observations differ from admitted response replay")
	}
	if !sameJSON(r.Omissions, replayed.Omissions) {
		return Result{}, errors.New("omissions differ from deterministic acquisition replay")
	}
	if !sameJSON(r.Graph, replayed.Graph) {
		return Result{}, errors.New("native graph differs from deterministic acquisition replay")
	}
	if r.Usage != replayed.Usage || r.AcquisitionComplete != replayed.AcquisitionComplete {
		return Result{}, errors.New("usage/completeness differs from acquisition replay")
	}
	return replayed, nil
}
func (p *recordReplay) fail(format string, args ...any) (any, *RequestRecord) {
	if p.err == nil {
		p.err = fmt.Errorf(format, args...)
	}
	return nil, &RequestRecord{ID: "invalid-replay", Outcome: "FAILED", Reason: "INVALID_REPLAY"}
}
func (p *recordReplay) beforeQuery(c *runner, target, id string, d Direction) {
	key := string(d) + ":" + target
	n := p.visits[key]
	p.visits[key]++
	// Frontiers do not call query. Coordinates address only actual/cache visits.
	coordinate := cacheQueryCoordinate{target, d, n}
	if stop, ok := p.cacheStops[coordinate]; ok {
		delete(p.cacheStops, coordinate)
		_, cached := c.queries[string(d)+":"+id]
		if stop.NodeID != id || !cached || p.ctx.Err() != nil && p.ctx.Err().Error() != stop.Reason {
			p.fail("cache-stop coordinate does not match an existing cache use")
			return
		}
		p.ctx.cancel(stop.Reason)
	}
}

// invokeOperation adapts an actual retained legacy request to the scheduler's
// typed view. Legacy replay still consumes and accounts the original record;
// it never constructs a reused native request or interprets workspace evidence.
func (p *recordReplay) invokeOperation(c *runner, target, method, id string, params any) (OperationValue, *OperationResult) {
	value, record := p.invoke(c, target, method, id, params)
	return legacyOperationResult(method, value, record)
}

func (p *recordReplay) invoke(c *runner, target, method, id string, params any) (any, *RequestRecord) {
	if p.err != nil {
		return p.fail("replay already invalid")
	}
	if p.next >= len(p.input.Records) {
		return p.fail("missing request for %s %s", target, method)
	}
	rec := p.input.Records[p.next]
	if p.privateNormalize != nil {
		var err error
		rec, err = p.privateNormalize(c, target, method, id, params)
		if err != nil {
			p.err = fmt.Errorf("private actual-record normalization: %w", err)
			return p.fail("private actual-record normalization")
		}
	}
	if rec.ID != fmt.Sprintf("request-%06d", p.next+1) || rec.TargetID != target || rec.Method != method || rec.NodeID != id || rec.Context != c.result.Request.Context || rec.Before != c.result.Usage {
		return p.fail("request %s owner/operation/pre-usage mismatch", rec.ID)
	}
	l := c.result.Request.Limits
	// A global cancellation boundary can be declared by an unattempted record.
	// Once encountered it remains sticky; subsequent attempts cannot be replayed.
	if rec.Outcome == "BUDGET_BLOCKED" && cancellationReason(rec.Reason) {
		p.ctx.cancel(rec.Reason)
	}
	blocked := ""
	if err := c.ctx.Err(); err != nil {
		blocked = err.Error()
	} else if reason := requestCountStop(c.result.Usage.Requests, l.MaxRequests); reason != "" {
		blocked = reason
	} else if c.result.Usage.EvidenceBytes >= l.MaxEvidenceBytes {
		blocked = "EVIDENCE_BYTES"
	} else if method == "textDocument/prepareCallHierarchy" && c.result.globalPrepareLimitReached() {
		blocked = "MAX_PREPARE_PROBES"
	}
	var raw json.RawMessage
	paramBytes := 0
	if blocked == "" {
		var err error
		raw, paramBytes, err = boundedJSON(params, l.MaxEvidenceBytes-c.result.Usage.EvidenceBytes)
		if err != nil || c.result.Usage.EvidenceBytes+paramBytes >= l.MaxEvidenceBytes {
			blocked = "EVIDENCE_BYTES"
		}
	}
	if !bytes.Equal(raw, rec.Params) {
		return p.fail("request %s parameters differ from scheduled query", rec.ID)
	}
	if blocked != "" {
		if rec.Outcome != "BUDGET_BLOCKED" || rec.Attempted || rec.Reason != blocked || rec.CaptureComplete || len(rec.Response) != 0 || rec.EvidenceBytes != paramBytes {
			return p.fail("request %s false blocked disposition", rec.ID)
		}
	} else if !rec.Attempted || rec.Outcome == "BUDGET_BLOCKED" {
		return p.fail("request %s unmotivated block", rec.ID)
	}
	responseLimit := l.MaxEvidenceBytes - c.result.Usage.EvidenceBytes - paramBytes
	if responseLimit > l.MaxResponseBytes {
		responseLimit = l.MaxResponseBytes
	}
	responseBytes := rec.EvidenceBytes - paramBytes
	if responseBytes < 0 || responseBytes > responseLimit {
		return p.fail("request %s response consumption outside cap", rec.ID)
	}
	var value any
	if blocked == "" {
		switch rec.Outcome {
		case "SUCCESS":
			if !rec.CaptureComplete || rec.Reason != "" {
				return p.fail("request %s false successful capture", rec.ID)
			}
			if metadata, ok := p.supplies[rec.ID]; ok {
				if method != "source/prepareDocument" || len(rec.Response) != 0 || metadata.OperationID != rec.ID || metadata.EvidenceBytes != rec.EvidenceBytes {
					return p.fail("native supply operation mismatch")
				}
				m := copySupplyMetadata(metadata)
				value = Supply{URI: m.URI, LanguageID: m.LanguageID, metadata: &m}
				break
			}
			var dst any
			switch method {
			case "textDocument/definition", "textDocument/references":
				if rPolicy := p.input.Policy; rPolicy != definitionProbePolicy {
					return p.fail("unexpected definition record")
				}
				dst = new(DefinitionObservation)
			case "source/prepareDocument":
				dst = &Supply{}
			case "textDocument/documentSymbol":
				dst = &[]normalizedDocumentSymbol{}
			case "textDocument/prepareCallHierarchy":
				dst = &[]lsp.CallHierarchyItem{}
			case "callHierarchy/outgoingCalls":
				dst = &[]lsp.CallHierarchyOutgoingCall{}
			case "callHierarchy/incomingCalls":
				dst = &[]lsp.CallHierarchyIncomingCall{}
			default:
				return p.fail("unknown acquisition operation %s", method)
			}
			payload, decodeLimit, expected := rec.Response, responseLimit, responseBytes
			if admitted, ok := p.protocols[rec.ID]; ok {
				if method != "textDocument/documentSymbol" || len(payload) == 0 || payload[0] != '"' || responseBytes != len(payload)+1 {
					return p.fail("invalid admitted protocol binding")
				}
				payload, decodeLimit, expected = admitted, l.MaxResponseBytes, len(admitted)+1
			} else if method == "textDocument/documentSymbol" && len(payload) > 0 && payload[0] == '"' {
				if p.owner == nil || !p.input.Request.frozenFolderOwner || responseBytes != len(payload)+1 {
					return p.fail("request %s unauthorized compact symbol", rec.ID)
				}
				sp, ok := params.(lsp.DocumentSymbolParams)
				if !ok {
					return p.fail("invalid symbol params")
				}
				prior := c.sourceBindings[sp.TextDocument.URI]
				if prior.record == "" {
					return p.fail("missing scheduled symbol supply")
				}
				raw, e := p.owner(rec, prior.record, prior.supply, l.MaxResponseBytes)
				if e != nil {
					return p.fail("request %s unavailable symbol original", rec.ID)
				}
				payload, e = normalizedSymbolOriginal(rec, raw, l.MaxResponseBytes)
				if e != nil {
					return p.fail("request %s invalid symbol original", rec.ID)
				}
				decodeLimit, expected = l.MaxResponseBytes, len(payload)+1
			}
			decoder := json.NewDecoder(bytes.NewReader(payload))
			decoder.DisallowUnknownFields()
			if err := decoder.Decode(dst); err != nil {
				return p.fail("request %s invalid normalized response: %v", rec.ID, err)
			}
			switch v := dst.(type) {
			case *DefinitionObservation:
				var pair struct{ ResultBase64 []byte }
				if json.Unmarshal(v.Pair, &pair) != nil {
					return p.fail("invalid definition observation")
				}
				locations, failure := syntax.ParseRaw(method, pair.ResultBase64, 1000)
				if failure != nil {
					return p.fail("invalid definition result")
				}
				v.Locations = locations
				value = *v
			case *Supply:
				value = *v
			case *[]normalizedDocumentSymbol:
				value = replayDocumentSymbols(*v)
			case *[]lsp.CallHierarchyItem:
				value = *v
			case *[]lsp.CallHierarchyOutgoingCall:
				value = *v
			case *[]lsp.CallHierarchyIncomingCall:
				value = *v
			}
			normalized, n, err := boundedJSON(value, decodeLimit)
			if err != nil || !bytes.Equal(normalized, payload) || n != expected {
				return p.fail("request %s noncanonical normalized capture", rec.ID)
			}
		case "FAILED", "UNSUPPORTED":
			capture := struct {
				Error string `json:"error"`
			}{rec.Reason}
			normalized, n, err := boundedJSON(capture, responseLimit)
			outcome := "FAILED"
			if strings.Contains(rec.Reason, "-32601") {
				outcome = "UNSUPPORTED"
			}
			if err != nil || !rec.CaptureComplete || rec.Outcome != outcome || !bytes.Equal(normalized, rec.Response) || n != responseBytes {
				return p.fail("request %s inconsistent failure capture", rec.ID)
			}
		case "CAPTURE_INCOMPLETE":
			if rec.CaptureComplete || len(rec.Response) != 0 || rec.Reason != "EVIDENCE_BYTES" || responseBytes != responseLimit {
				return p.fail("request %s invalid truncation accounting", rec.ID)
			}
		case "CAPTURE_FAILED":
			if rec.CaptureComplete || len(rec.Response) != 0 || !strings.HasPrefix(rec.Reason, "MALFORMED_EVIDENCE: ") {
				return p.fail("request %s invalid malformed capture", rec.ID)
			}
		default:
			return p.fail("request %s invalid outcome", rec.ID)
		}
	}
	p.next++
	c.result.Usage.EvidenceBytes += rec.EvidenceBytes
	if rec.Attempted {
		c.result.Usage.Requests++
		if method == "textDocument/prepareCallHierarchy" {
			c.result.Usage.PrepareProbes++
		}
	}
	c.result.Requests = append(c.result.Requests, rec)
	return value, &c.result.Requests[len(c.result.Requests)-1]
}
