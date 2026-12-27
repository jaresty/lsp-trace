package acquisition

import (
	bytes "bytes"
	context "context"
	json "encoding/json"
	fmt "fmt"
	syntax "lsp-trace/internal/adr0011methodsyntax"
	lsp "lsp-trace/internal/lsp"
	strings "strings"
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
