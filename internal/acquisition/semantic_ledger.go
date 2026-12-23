package acquisition

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"strings"

	syntax "lsp-trace/internal/adr0011methodsyntax"
	"lsp-trace/internal/graph"
	"lsp-trace/internal/lsp"
	"lsp-trace/internal/sourceobject"
	"lsp-trace/internal/strictjson"
)

// SemanticIntent records replay policy, never a live frozen-owner credential.
// Limits remain the caller's operational intent. Byte-cost replay is deliberately
// absent: recorded byte stops describe observations, not recomputed expenditure.
type SemanticIntent struct {
	Request              Request  `json:"request"`
	Policy               string   `json:"policy"`
	ResolutionGroupWidth int      `json:"resolution_group_width"`
	QueryScope           []string `json:"query_scope"`
	ScopedPrepare        bool     `json:"scoped_prepare"`
}

type SourceObservation struct {
	URI                string                 `json:"uri"`
	LanguageID         string                 `json:"language_id"`
	SessionID          string                 `json:"session_id"`
	Generation         uint64                 `json:"generation"`
	Version            *int64                 `json:"version"`
	ObservationPresent bool                   `json:"observation_present"`
	Status             string                 `json:"status"`
	NotificationMethod string                 `json:"notification_method"`
	Content            *sourceobject.Identity `json:"content"`
}

// SemanticObservation has no Before, EvidenceBytes or serialized Result fields.
// Protocol is in-memory exact evidence; the persisted owner replaces it with a
// role-qualified object reference. Source responses are metadata only.
type SemanticObservation struct {
	ID                    string                `json:"id"`
	TargetID              string                `json:"target_id"`
	NodeID                string                `json:"node_id"`
	Method                string                `json:"method"`
	Params                json.RawMessage       `json:"params"`
	Attempted             bool                  `json:"attempted"`
	Outcome               string                `json:"outcome"`
	Reason                string                `json:"reason"`
	CaptureComplete       bool                  `json:"capture_complete"`
	Diagnostic            PrepareDiagnostic     `json:"diagnostic"`
	ReferencesObservation ReferencesObservation `json:"references_observation"`
	Source                *SourceObservation    `json:"source"`
	ProtocolKind          string                `json:"protocol_kind"`
	ProtocolSourceID      string                `json:"protocol_source_id"`
	Protocol              json.RawMessage       `json:"-"`
}

type SemanticLedger struct {
	Intent       SemanticIntent        `json:"intent"`
	Observations []SemanticObservation `json:"observations"`
	CacheStops   []CacheQueryStop      `json:"cache_stops"`
	PathStop     *PathInterruption     `json:"path_stop"`
}

// SemanticViews is a derived view, not the persisted carrier. It exposes no
// historical serialization charge, including no misleading zero-byte charge.
type SemanticViews struct {
	RequestCompletion                        *RequestCompletion
	Graph                                    graph.Result
	Targets                                  []TargetResult
	References                               []ReferenceOccurrence
	Definitions                              []graph.DefinitionOccurrence
	DefinitionGaps                           []DefinitionGap
	EdgeObservations                         []EdgeObservation
	Omissions                                []Omission
	AcquisitionComplete                      bool
	Nodes, Attempts, PrepareProbes, PathWork int
}

// CaptureSemanticLedger is the legacy-admission bridge only. Native reopen
// calls ReplaySemanticLedger, never this function and never legacy validation.
func CaptureSemanticLedger(in ReplayInput, admit SupplyMetadataAdmission, owner SymbolOriginal) (SemanticLedger, error) {
	originals := map[string]json.RawMessage{}
	predecessors := map[string]string{}
	var checked SymbolOriginal
	if owner != nil {
		checked = func(rec RequestRecord, prior string, s Supply, limit int) ([]byte, error) {
			raw, err := owner(rec, prior, s, limit)
			if err == nil {
				originals[rec.ID] = bytes.Clone(raw)
				predecessors[rec.ID] = prior
			}
			return raw, err
		}
	}
	n, err := AdmitNativeReplayWithSymbolOwner(in, admit, checked)
	if err != nil {
		return SemanticLedger{}, err
	}
	scope, err := in.Request.FrozenQueryMembersPrivateV2()
	if err != nil {
		return SemanticLedger{}, err
	}
	if scope == nil && in.Request.FrozenQueryURIsPrivate != [6]string{} {
		scope = append([]string(nil), in.Request.FrozenQueryURIsPrivate[:]...)
	}
	r := cloneNativeRequest(in.Request)
	width := r.folderGroupWidth
	scoped := (Result{Request: r, Policy: in.Policy}).scopedFolderProbes()
	r.folderGroupWidth = 0
	r.frozenFolderOwner = false
	r.frozenQueryDeclarationPrivateV2 = nil
	r.FrozenQueryURIsPrivate = [6]string{}
	cacheStops, pathStop := n.Interruptions()
	out := SemanticLedger{Intent: SemanticIntent{r, in.Policy, width, scope, scoped}, Observations: []SemanticObservation{}, CacheStops: append([]CacheQueryStop{}, cacheStops...), PathStop: pathStop}
	sourceByURI := map[string]string{}
	for _, rec := range in.Records {
		o := SemanticObservation{ID: rec.ID, TargetID: rec.TargetID, NodeID: rec.NodeID, Method: rec.Method, Params: bytes.Clone(rec.Params), Attempted: rec.Attempted, Outcome: rec.Outcome, Reason: rec.Reason, CaptureComplete: rec.CaptureComplete, Diagnostic: rec.PrepareDiagnostic, ReferencesObservation: rec.ReferencesObservation}
		if d := o.Diagnostic.RetainedRefusal; d != nil {
			copy := *d
			o.Diagnostic.RetainedRefusal = &copy
		}
		if m, ok := n.supplies[rec.ID]; ok {
			s := &SourceObservation{URI: m.URI, LanguageID: m.LanguageID, SessionID: m.SessionID, Generation: m.Generation, ObservationPresent: m.ObservationPresent, Status: m.Status, NotificationMethod: m.NotificationMethod, Content: copySupplyMetadata(m).Content}
			if m.VersionKnown {
				v := m.Version
				s.Version = &v
			}
			o.Source = s
			if s.ObservationPresent {
				sourceByURI[s.URI] = rec.ID
			}
		} else if raw, ok := originals[rec.ID]; ok {
			o.Protocol = raw
			o.ProtocolKind = "LSP_DOCUMENT_SYMBOL_RESULT"
			o.ProtocolSourceID = predecessors[rec.ID]
		} else if rec.Outcome == "SUCCESS" && (rec.Method == "textDocument/definition" || rec.Method == "textDocument/references") {
			var observed DefinitionObservation
			if err := json.Unmarshal(rec.Response, &observed); err != nil {
				return SemanticLedger{}, err
			}
			var params lsp.DocumentSymbolParams
			if err := json.Unmarshal(rec.Params, &params); err != nil {
				return SemanticLedger{}, err
			}
			o.Protocol = bytes.Clone(observed.Pair)
			o.ProtocolKind = "LSP_LOCATION_PAIR"
			o.ProtocolSourceID = sourceByURI[params.TextDocument.URI]
		} else if len(rec.Response) > 0 {
			o.Protocol = bytes.Clone(rec.Response)
			o.ProtocolKind = "NORMALIZED_OPERATION_RESULT"
		}
		out.Observations = append(out.Observations, o)
	}
	if _, err := ReplaySemanticLedger(out); err != nil {
		return SemanticLedger{}, err
	}
	return out, nil
}

func ValidateSourceObservation(s SourceObservation, ctx AcquisitionContext) error {
	if !canonicalURI(s.URI) || s.SessionID != ctx.SessionID || s.Generation != ctx.Generation {
		return errors.New("source context/URI mismatch")
	}
	switch s.Status {
	case "NO_NOTIFICATION_OBSERVATION":
		if s.Content != nil || s.Version != nil || s.NotificationMethod != "" {
			return errors.New("no-notification source has invented content/version")
		}
	case "LSP_SUPPLIED":
		if !s.ObservationPresent || s.Content == nil || s.Version == nil || *s.Version < 0 || (s.NotificationMethod != "textDocument/didOpen" && s.NotificationMethod != "textDocument/didChange") {
			return errors.New("invalid supplied metadata")
		}
	default:
		return errors.New("unsupported source observation policy")
	}
	return nil
}

func ValidateSemanticIntent(intent SemanticIntent) error {
	_, err := semanticRequest(intent)
	return err
}

func semanticRequest(intent SemanticIntent) (Request, error) {
	r := cloneNativeRequest(intent.Request)
	if r.folderGroupWidth != 0 || r.frozenFolderOwner || r.frozenQueryPrivate() {
		return Request{}, errors.New("live private state is not semantic intent")
	}
	if intent.Policy != Policy && intent.Policy != MixedRelationPolicy {
		return Request{}, errors.New("unknown semantic policy")
	}
	if r.SelfResolutionPolicy != "" && intent.Policy != MixedRelationPolicy {
		return Request{}, errors.New("self-resolution requires mixed policy")
	}
	r.folderGroupWidth = intent.ResolutionGroupWidth
	if intent.QueryScope != nil {
		d, err := NewFrozenQueryDeclarationPrivateV2(intent.QueryScope)
		if err != nil {
			return Request{}, err
		}
		r.frozenQueryDeclarationPrivateV2 = &d
	}
	if intent.ScopedPrepare && (intent.Policy != MixedRelationPolicy || r.folderGroupWidth == 0 || intent.QueryScope == nil) {
		return Request{}, errors.New("invalid scoped replay policy")
	}
	if err := validateRequest(r, r.folderGroupWidth != 0); err != nil {
		return Request{}, err
	}
	return r, nil
}

type semanticReplay struct {
	ledger      SemanticLedger
	next        int
	err         error
	ctx         *replayContext
	visits      map[string]int
	stops       map[cacheQueryCoordinate]CacheQueryStop
	byteStopped bool
}

func ReplaySemanticLedger(ledger SemanticLedger) (SemanticViews, error) {
	r, err := semanticRequest(ledger.Intent)
	if err != nil {
		return SemanticViews{}, err
	}
	if ledger.Observations == nil || ledger.CacheStops == nil {
		return SemanticViews{}, errors.New("missing semantic observation arrays")
	}
	p := &semanticReplay{ledger: ledger, ctx: &replayContext{Context: context.Background()}, visits: map[string]int{}, stops: map[cacheQueryCoordinate]CacheQueryStop{}, byteStopped: r.Limits.MaxEvidenceBytes == 0}
	for _, s := range ledger.CacheStops {
		k := cacheQueryCoordinate{s.TargetID, s.Direction, s.Visit}
		if _, ok := p.stops[k]; ok || s.Visit < 0 || !cancellationReason(s.Reason) || (s.Direction != Outgoing && s.Direction != IncomingDirection) {
			return SemanticViews{}, errors.New("invalid cache stop")
		}
		p.stops[k] = s
	}
	c := newRunner(p.ctx, nil, r)
	c.semantic = p
	c.result.Policy = ledger.Intent.Policy
	for _, o := range ledger.Observations {
		if o.Method == "source/prepareDocument" {
			c.client = replaySupplier{}
			break
		}
	}
	if err = c.acquireEvidence(); err != nil {
		return SemanticViews{}, err
	}
	if p.err != nil {
		return SemanticViews{}, p.err
	}
	if p.next != len(ledger.Observations) || len(p.stops) != 0 {
		return SemanticViews{}, errors.New("unconsumed observations or interruptions")
	}
	if err = replayPathAccounting(&c.result, p.ctx.Err() != nil, ledger.PathStop); err != nil {
		return SemanticViews{}, err
	}
	if err = c.result.Graph.ValidateReferences(); err != nil {
		return SemanticViews{}, err
	}
	c.result.finalizeRequestCompletion()
	v := c.result
	return SemanticViews{RequestCompletion: v.RequestCompletion, Graph: v.Graph, Targets: v.Targets, References: v.References, Definitions: v.Definitions, DefinitionGaps: v.DefinitionGaps, EdgeObservations: v.EdgeObservations, Omissions: v.Omissions, AcquisitionComplete: v.AcquisitionComplete, Nodes: v.Usage.Nodes, Attempts: v.Usage.Requests, PrepareProbes: v.Usage.PrepareProbes, PathWork: v.Usage.PathWork}, nil
}
func (p *semanticReplay) beforeQuery(c *runner, target, id string, d Direction) {
	key := string(d) + ":" + target
	n := p.visits[key]
	p.visits[key]++
	k := cacheQueryCoordinate{target, d, n}
	if s, ok := p.stops[k]; ok {
		delete(p.stops, k)
		_, cached := c.queries[string(d)+":"+id]
		if !cached || s.NodeID != id || p.ctx.Err() != nil && p.ctx.Err().Error() != s.Reason {
			p.err = errors.New("cache stop does not match query")
			return
		}
		p.ctx.cancel(s.Reason)
	}
}
func (p *semanticReplay) fail(message string) (OperationValue, *OperationResult) {
	if p.err == nil {
		p.err = errors.New(message)
	}
	return OperationValue{}, &OperationResult{Outcome: "FAILED", Reason: "INVALID_SEMANTIC_LEDGER"}
}
func (p *semanticReplay) invoke(c *runner, target, method, id string, params any) (OperationValue, *OperationResult) {
	if p.err != nil || p.next >= len(p.ledger.Observations) {
		return p.fail("missing semantic observation")
	}
	o := p.ledger.Observations[p.next]
	if o.ID != fmt.Sprintf("request-%06d", p.next+1) || o.TargetID != target || o.Method != method || o.NodeID != id {
		return p.fail("semantic operation/order mismatch")
	}
	expected, err := json.Marshal(params)
	if err != nil {
		return p.fail("invalid scheduled parameters")
	}
	paramsPresent := len(o.Params) > 0 && !bytes.Equal(bytes.TrimSpace(o.Params), []byte("null"))
	if paramsPresent && !bytes.Equal(expected, o.Params) || o.Attempted && !paramsPresent {
		return p.fail("semantic parameters mismatch")
	}
	if o.ReferencesObservation != "" && (method != "textDocument/references" || !o.ReferencesObservation.valid() || o.Outcome == "SUCCESS") {
		return p.fail("invalid references observation")
	}
	if o.Diagnostic.Path != "" || o.Diagnostic.FailureStage != "" || o.Diagnostic.RetainedRefusal != nil {
		if !observedFolderMethod(method) || o.Outcome != "FAILED" || !(FolderExchangePrivate{Method: method, Outcome: o.Outcome, PrepareDiagnostic: o.Diagnostic}).valid() {
			return p.fail("invalid prepare diagnostic")
		}
	}
	if o.Outcome == "BUDGET_BLOCKED" && cancellationReason(o.Reason) {
		p.ctx.cancel(o.Reason)
	}
	blocked := ""
	if p.ctx.Err() != nil {
		blocked = p.ctx.Err().Error()
	} else if s := requestCountStop(c.result.Usage.Requests, c.result.Request.Limits.MaxRequests); s != "" {
		blocked = s
	} else if p.byteStopped {
		blocked = "EVIDENCE_BYTES"
	} else if method == "textDocument/prepareCallHierarchy" && c.globalPrepareLimitReached() {
		blocked = "MAX_PREPARE_PROBES"
	}
	if blocked != "" && (o.Attempted || o.Outcome != "BUDGET_BLOCKED" || o.Reason != blocked) {
		return p.fail("operation after semantic stop")
	}
	if !o.Attempted && o.Outcome != "BUDGET_BLOCKED" {
		return p.fail("unattempted operation outcome mismatch")
	}
	var value OperationValue
	if o.Outcome == "BUDGET_BLOCKED" {
		if o.Attempted || o.CaptureComplete || len(o.Protocol) != 0 || o.Source != nil {
			return p.fail("invalid unattempted stop")
		}
		if blocked == "" && o.Reason != "EVIDENCE_BYTES" {
			return p.fail("unmotivated semantic stop")
		}
		if o.Reason == "EVIDENCE_BYTES" {
			p.byteStopped = true
		}
	} else {
		if o.Source != nil && (method != "source/prepareDocument" || o.Outcome != "SUCCESS") {
			return p.fail("source on non-supply result")
		}
		switch o.Outcome {
		case "SUCCESS":
			if !o.CaptureComplete || o.Reason != "" {
				return p.fail("invalid success disposition")
			}
			value, err = decodeSemanticValue(o, p.ledger.Intent.Policy)
			if err != nil {
				return p.fail(err.Error())
			}
			if o.ProtocolKind == "LSP_DOCUMENT_SYMBOL_RESULT" || o.ProtocolKind == "LSP_LOCATION_PAIR" {
				var a lsp.DocumentSymbolParams
				_ = json.Unmarshal(expected, &a)
				if c.sourceBindings[a.TextDocument.URI].record != o.ProtocolSourceID || o.ProtocolSourceID == "" {
					return p.fail("protocol source predecessor mismatch")
				}
			}
		case "FAILED", "UNSUPPORTED":
			if !o.CaptureComplete || o.Reason == "" || o.ProtocolKind != "NORMALIZED_OPERATION_RESULT" {
				return p.fail("invalid failed observation")
			}
			var failure struct {
				Error string `json:"error"`
			}
			if err = decodeSemanticJSON(o.Protocol, &failure); err != nil || failure.Error != o.Reason {
				return p.fail("failure evidence mismatch")
			}
			canonical, _ := json.Marshal(failure)
			if !bytes.Equal(canonical, o.Protocol) {
				return p.fail("noncanonical normalized failure")
			}
			if (o.Outcome == "UNSUPPORTED") != strings.Contains(o.Reason, "-32601") {
				return p.fail("unsupported outcome mismatch")
			}
		case "CAPTURE_INCOMPLETE":
			if o.CaptureComplete || len(o.Protocol) != 0 || o.Reason != "EVIDENCE_BYTES" {
				return p.fail("invalid incomplete observation")
			}
		case "CAPTURE_FAILED":
			if o.CaptureComplete || len(o.Protocol) != 0 || !strings.HasPrefix(o.Reason, "MALFORMED_EVIDENCE: ") {
				return p.fail("invalid malformed observation")
			}
		default:
			return p.fail("unknown semantic outcome")
		}
	}
	if len(o.Protocol) == 0 && (o.ProtocolKind != "" || o.ProtocolSourceID != "") {
		return p.fail("dangling protocol metadata")
	}
	if o.ProtocolKind != "LSP_DOCUMENT_SYMBOL_RESULT" && o.ProtocolKind != "LSP_LOCATION_PAIR" && o.ProtocolSourceID != "" {
		return p.fail("unexpected protocol predecessor")
	}
	if o.Source != nil {
		locator, ok := params.(Locator)
		if !ok || o.Source.URI != locator.URI || locator.LanguageID != "" && locator.LanguageID != o.Source.LanguageID {
			return p.fail("source locator correspondence mismatch")
		}
		if err = ValidateSourceObservation(*o.Source, c.result.Request.Context); err != nil {
			return p.fail(err.Error())
		}
	}
	if o.Attempted {
		if c.result.Usage.Requests == math.MaxInt || method == "textDocument/prepareCallHierarchy" && c.result.Usage.PrepareProbes == math.MaxInt {
			return p.fail("attempt counter overflow")
		}
		c.result.Usage.Requests++
		if method == "textDocument/prepareCallHierarchy" {
			c.result.Usage.PrepareProbes++
		}
	}
	p.next++
	return value, &OperationResult{Binding: OperationBinding{ExecutionID: o.ID}, Value: value, Outcome: o.Outcome, Reason: o.Reason, CaptureComplete: o.CaptureComplete}
}

func decodeSemanticJSON(raw []byte, dst any) error {
	if err := strictjson.RejectDuplicates(raw); err != nil {
		return err
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if err := d.Decode(dst); err != nil {
		return err
	}
	if d.Decode(new(any)) != io.EOF {
		return errors.New("trailing protocol JSON")
	}
	return nil
}
func decodeSemanticValue(o SemanticObservation, policy string) (OperationValue, error) {
	if len(o.Protocol) > 0 {
		if err := strictjson.RejectDuplicates(o.Protocol); err != nil {
			return OperationValue{}, err
		}
	}
	var value any
	if o.Method == "source/prepareDocument" {
		if o.Source == nil || len(o.Protocol) != 0 || o.ProtocolKind != "" {
			return OperationValue{}, errors.New("invalid semantic supply")
		}
		s := *o.Source
		return OperationValue{Supply: &Supply{URI: s.URI, LanguageID: s.LanguageID, semanticSource: &s}}, nil
	}
	if o.Source != nil || len(o.Protocol) == 0 {
		return OperationValue{}, errors.New("missing protocol evidence")
	}
	if o.ProtocolKind == "LSP_DOCUMENT_SYMBOL_RESULT" {
		if o.Method != "textDocument/documentSymbol" {
			return OperationValue{}, errors.New("protocol kind mismatch")
		}
		if err := validateWireShape(o.Method, o.Protocol); err != nil {
			return OperationValue{}, err
		}
		var params lsp.DocumentSymbolParams
		var rows []json.RawMessage
		if err := decodeSemanticJSON(o.Params, &params); err != nil {
			return OperationValue{}, err
		}
		if err := json.Unmarshal(o.Protocol, &rows); err != nil {
			return OperationValue{}, err
		}
		symbols, err := decodeSymbolRows(params, rows)
		if err != nil {
			return OperationValue{}, err
		}
		return OperationValue{Symbols: &symbols}, nil
	}
	if o.ProtocolKind == "LSP_LOCATION_PAIR" {
		if policy != MixedRelationPolicy || (o.Method != "textDocument/definition" && o.Method != "textDocument/references") {
			return OperationValue{}, errors.New("location protocol method/policy mismatch")
		}
		if err := strictjson.RejectDuplicates(o.Protocol); err != nil {
			return OperationValue{}, err
		}
		var pair struct{ ResultBase64 []byte }
		if err := json.Unmarshal(o.Protocol, &pair); err != nil {
			return OperationValue{}, err
		}
		locations, failure := syntax.ParseRaw(o.Method, pair.ResultBase64, 1000)
		if failure != nil {
			return OperationValue{}, errors.New("invalid location evidence")
		}
		return legacyOperationValue(o.Method, DefinitionObservation{Pair: bytes.Clone(o.Protocol), Locations: locations}), nil
	}
	if o.ProtocolKind != "NORMALIZED_OPERATION_RESULT" {
		return OperationValue{}, errors.New("unknown protocol kind")
	}
	switch o.Method {
	case "textDocument/documentSymbol":
		var v []normalizedDocumentSymbol
		if err := decodeSemanticJSON(o.Protocol, &v); err != nil {
			return OperationValue{}, err
		}
		value = replayDocumentSymbols(v)
	case "textDocument/prepareCallHierarchy":
		var v []lsp.CallHierarchyItem
		if err := decodeSemanticJSON(o.Protocol, &v); err != nil {
			return OperationValue{}, err
		}
		value = v
	case "callHierarchy/incomingCalls":
		var v []lsp.CallHierarchyIncomingCall
		if err := decodeSemanticJSON(o.Protocol, &v); err != nil {
			return OperationValue{}, err
		}
		value = v
	case "callHierarchy/outgoingCalls":
		var v []lsp.CallHierarchyOutgoingCall
		if err := decodeSemanticJSON(o.Protocol, &v); err != nil {
			return OperationValue{}, err
		}
		value = v
	default:
		return OperationValue{}, errors.New("unknown semantic method")
	}
	canonical, err := json.Marshal(value)
	if err != nil || !bytes.Equal(canonical, o.Protocol) {
		return OperationValue{}, errors.New("noncanonical normalized protocol value")
	}
	return legacyOperationValue(o.Method, value), nil
}
