package mcp

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"lsp-trace/internal/graph"
	"lsp-trace/internal/graphprovenance"
	"lsp-trace/internal/mcpcontract"
	"lsp-trace/internal/operation"
	"lsp-trace/internal/publication"
	"lsp-trace/internal/retainedinspection"
	"lsp-trace/internal/retainedmanifest"
	"lsp-trace/internal/retainedoperation"
	"lsp-trace/internal/retainedresolver"
	"lsp-trace/internal/schema"
	"lsp-trace/internal/session"
	"lsp-trace/internal/strictjson"
	"lsp-trace/internal/transientstructural"
	"lsp-trace/internal/vcssymbolsidecar"
)

const (
	protocolVersion                           = "2025-06-18"
	resultEnvelopeSchemaID                    = "https://jaresty.github.io/lsp-trace/mcp/schemas/envelope-result.v1.schema.json"
	artifactEnvelopeSchemaID                  = "https://jaresty.github.io/lsp-trace/mcp/schemas/envelope-artifact.v1.schema.json"
	domainEnvelopeSchemaID                    = "https://jaresty.github.io/lsp-trace/mcp/schemas/envelope-domain-error.v1.schema.json"
	disabledEnvelopeSchemaID                  = "https://jaresty.github.io/lsp-trace/mcp/schemas/envelope-not-implemented.v1.schema.json"
	compactEnvelopeSchemaID                   = "https://jaresty.github.io/lsp-trace/mcp/schemas/envelope-compact-publication.v1.schema.json"
	executionArtifactEnvelopeSchemaID         = "https://jaresty.github.io/lsp-trace/mcp/schemas/envelope-execute-artifact.v1.schema.json"
	executionPublicationEnvelopeSchemaID      = "https://jaresty.github.io/lsp-trace/mcp/schemas/envelope-execute-publication.v1.schema.json"
	executionPublicationErrorEnvelopeSchemaID = "https://jaresty.github.io/lsp-trace/mcp/schemas/envelope-execute-publication-error.v1.schema.json"
	executionDomainErrorEnvelopeSchemaID      = "https://jaresty.github.io/lsp-trace/mcp/schemas/envelope-execute-domain-error.v1.schema.json"
)

type Executor interface {
	Execute(context.Context, operation.Request) (operation.Result, *operation.Failure)
}

type Server struct {
	Registry        *Registry
	Executor        Executor
	Executors       map[ExecutorFamily]Executor
	PublicationRoot *publication.Root
	ArtifactStore   *publication.Root
	// Host-owned, configured before serving; never supplied by a request or artifact.
	AcquisitionSessionResolver interface {
		ResolveSessionSelector(string, uint64) (string, uint64, session.Failure)
	}
	Publisher          *publication.Publisher
	EnvelopeDiagnostic func(string)
	// Optional host observers; configure before serving. They carry no source bytes.
	PublicationTrace func(publication.TraceEvent)
	BeforeResponse   func()
	// Buffer size controls allocation granularity, never maximum line length.
	readBufferSize  int
	requestSequence atomic.Uint64
	lifecycleMu     sync.Mutex
	serveGeneration uint64
	serveCancel     context.CancelFunc
}

type request struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      any             `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type response struct {
	JSONRPC    string    `json:"jsonrpc"`
	ID         any       `json:"id,omitempty"`
	Result     any       `json:"result,omitempty"`
	Error      *rpcError `json:"error,omitempty"`
	diagnostic func(string)
}

func structuralContextDomainErrorEnvelope(tool, phase, state string) envelope {
	id, _ := mcpcontract.NewFutureStructuralCorrelationID()
	schemaID := mcpcontract.StructuralContextDomainErrorID
	if tool == mcpcontract.StructuralContextV2Tool {
		schemaID = mcpcontract.StructuralContextTraversalDomainErrorID
	} else if tool == mcpcontract.StructuralContextSymbolTool {
		schemaID = mcpcontract.StructuralContextSymbolDomainErrorID
	} else if tool == mcpcontract.StructuralContextSymbolV2Tool {
		schemaID = mcpcontract.StructuralContextSymbolV2DomainErrorID
	}
	return envelope{EnvelopeVersion: "1", EnvelopeSchemaID: schemaID, Tool: tool, RequestID: id, Outcome: "DOMAIN_ERROR", OperationStatus: "FAILED", IsError: true, Phase: phase, State: state, Error: map[string]any{"code": state}}
}

func structuralContextTraversalDomainError(tool string, failure *transientstructural.DomainFailure, args map[string]any) envelope {
	env := structuralContextDomainErrorEnvelope(tool, string(failure.Phase), string(failure.State))
	if tool != mcpcontract.StructuralContextV2Tool {
		return env
	}
	if failure.Reason != "" {
		env.Reason = string(failure.Reason)
	}
	if failure.TargetDiagnostic != nil {
		env.EnvelopeSchemaID = mcpcontract.StructuralContextTraversalDomainErrorID
		env.TargetDiagnostic = failure.TargetDiagnostic
		return env
	}
	if tool == mcpcontract.StructuralContextV2Tool {
		limit, _ := boundedArgumentNumber(args["max_nodes"])
		if diagnostic := transientstructural.DiagnoseResourceLimit(transientstructural.Request{MaxNodes: int(limit)}, failure); diagnostic != nil {
			env.EnvelopeSchemaID = mcpcontract.StructuralContextTraversalDomainErrorID
			env.ResourceDiagnostic = diagnostic
			return env
		}
	}
	if failure.TraversalDiagnostic == nil {
		return env
	}
	d := failure.TraversalDiagnostic
	diagnostic := map[string]any{"stage": d.Stage, "method": d.Method}
	if d.Direction != "" {
		diagnostic["direction"] = d.Direction
	}
	if d.Depth != nil {
		diagnostic["depth"] = *d.Depth
	}
	if d.ProviderMethod != "" {
		diagnostic["provider_method"] = d.ProviderMethod
	}
	if d.ItemIndex != nil {
		diagnostic["item_index"] = *d.ItemIndex
	}
	if d.FailedField != "" {
		diagnostic["failed_field"] = d.FailedField
	}
	if d.FailedInvariant != "" {
		diagnostic["failed_invariant"] = d.FailedInvariant
	}
	if d.ProviderVariant != "" {
		diagnostic["provider_variant"] = d.ProviderVariant
	}
	if d.ProjectionEntered != nil {
		diagnostic["projection_entered"] = *d.ProjectionEntered
	}
	if d.Guidance != "" {
		diagnostic["guidance"] = d.Guidance
	}
	env.EnvelopeSchemaID = mcpcontract.StructuralContextTraversalDomainErrorID
	env.Diagnostic = diagnostic
	return env
}

func structuralDeltaDomainErrorEnvelope(requestID, phase, state, message string) envelope {
	return envelope{EnvelopeVersion: "1", EnvelopeSchemaID: mcpcontract.StructuralDeltaDomainErrorID, Tool: mcpcontract.StructuralDeltaTool, RequestID: requestID, Outcome: "DOMAIN_ERROR", OperationStatus: "FAILED", IsError: true, Phase: phase, State: state, Error: map[string]any{"code": state, "message": message}}
}

func contextChurnDomainErrorEnvelope(requestID, phase, state, message string) envelope {
	return envelope{EnvelopeVersion: "1", EnvelopeSchemaID: mcpcontract.ContextChurnDomainErrorID, Tool: mcpcontract.ContextChurnTool, RequestID: requestID, Outcome: "DOMAIN_ERROR", OperationStatus: "FAILED", IsError: true, Phase: phase, State: state, Error: map[string]any{"code": state, "message": message}}
}

func contextSymbolChurnDomainErrorEnvelope(requestID, phase, state, message string) envelope {
	return contextSymbolChurnDomainErrorEnvelopeFor(mcpcontract.ContextSymbolChurnTool, mcpcontract.ContextSymbolChurnDomainErrorID, requestID, phase, state, message)
}

func contextSymbolChurnDomainErrorEnvelopeFor(tool, schemaID, requestID, phase, state, message string) envelope {
	return envelope{EnvelopeVersion: "1", EnvelopeSchemaID: schemaID, Tool: tool, RequestID: requestID, Outcome: "DOMAIN_ERROR", OperationStatus: "FAILED", IsError: true, Phase: phase, State: state, Error: map[string]any{"code": state, "message": message}}
}

func contextSymbolChurnSummary(result vcssymbolsidecar.Result) map[string]any {
	files := map[string]int{"complete": 0, "empty": 0, "failed": 0}
	for _, rows := range [][]vcssymbolsidecar.FileOutcome{result.OldAcquisition, result.NewAcquisition} {
		for _, row := range rows {
			switch row.Status {
			case "COMPLETE":
				files["complete"]++
			case "EMPTY":
				files["empty"]++
			case "FAILED":
				files["failed"]++
			}
		}
	}
	basisPoints := 0
	if result.LineCount > 0 {
		basisPoints = result.AttributedLineCount * 10000 / result.LineCount
	}
	return map[string]any{"line_count": result.LineCount, "attributed_line_count": result.AttributedLineCount, "ambiguous_line_count": result.AmbiguousLineCount, "unmatched_line_count": result.UnmatchedLineCount, "attribution_basis_points": basisPoints, "file_outcomes": files}
}

func contextSymbolChurnV3Summary(result vcssymbolsidecar.ResultV3) map[string]any {
	summary := contextSymbolChurnSummary(result.Result)
	summary["historical_symbol_metrics"] = contextSymbolMetricSummary(result.HistoricalSymbolMetrics)
	summary["current_symbol_metrics"] = contextSymbolMetricSummary(result.CurrentSymbolMetrics)
	return summary
}

func contextSymbolMetricSummary(metrics []vcssymbolsidecar.SymbolMetric) map[string]any {
	const limit = 10
	items := append([]vcssymbolsidecar.SymbolMetric{}, metrics...)
	sort.SliceStable(items, func(i, j int) bool {
		a, b := items[i], items[j]
		if a.ChangedLineCount != b.ChangedLineCount {
			return a.ChangedLineCount > b.ChangedLineCount
		}
		if a.ChurnDensityBasisPoints != b.ChurnDensityBasisPoints {
			return a.ChurnDensityBasisPoints > b.ChurnDensityBasisPoints
		}
		if a.Path != b.Path {
			return a.Path < b.Path
		}
		if a.Range.Start.Line != b.Range.Start.Line {
			return a.Range.Start.Line < b.Range.Start.Line
		}
		if a.Range.Start.Character != b.Range.Start.Character {
			return a.Range.Start.Character < b.Range.Start.Character
		}
		if a.Range.End.Line != b.Range.End.Line {
			return a.Range.End.Line < b.Range.End.Line
		}
		if a.Range.End.Character != b.Range.End.Character {
			return a.Range.End.Character < b.Range.End.Character
		}
		if a.Name != b.Name {
			return a.Name < b.Name
		}
		return a.Kind < b.Kind
	})
	total := len(items)
	if len(items) > limit {
		items = items[:limit]
	}
	return map[string]any{"total": total, "returned": len(items), "truncated": total > len(items), "items": items}
}

func structuralContextTruncationEnvelope(tool string, domain *transientstructural.DomainFailure, args map[string]any) envelope {
	env := structuralContextDomainErrorEnvelope(tool, string(domain.Phase), string(domain.State))
	limit, _ := boundedArgumentNumber(args["max_nodes"])
	if tool == mcpcontract.StructuralContextTool || tool == mcpcontract.StructuralContextSymbolTool {
		env.Diagnostic = transientstructural.DiagnoseTruncation(transientstructural.Request{MaxNodes: int(limit)}, domain)
	} else if tool == mcpcontract.StructuralContextSymbolV2Tool {
		if diagnostic := transientstructural.DiagnoseNodeBudget(transientstructural.Request{MaxNodes: int(limit)}, domain); diagnostic != nil {
			env.EnvelopeVersion = "2"
			env.EnvelopeSchemaID = mcpcontract.StructuralContextSymbolV2DomainErrorV3ID
			env.Diagnostic = diagnostic
		}
	}
	return env
}

type callParams struct {
	Name      string          `json:"name"`
	Arguments map[string]any  `json:"arguments"`
	Meta      json.RawMessage `json:"_meta,omitempty"`
}

type envelope struct {
	EnvelopeVersion         string               `json:"envelope_version"`
	EnvelopeSchemaID        string               `json:"envelope_schema_id"`
	Tool                    string               `json:"tool"`
	RequestID               string               `json:"request_id"`
	Outcome                 string               `json:"outcome"`
	OperationStatus         string               `json:"operation_status"`
	IsError                 bool                 `json:"isError"`
	Code                    string               `json:"code,omitempty"`
	Diagnostics             []string             `json:"diagnostics,omitempty"`
	Result                  any                  `json:"result,omitempty"`
	Error                   any                  `json:"error,omitempty"`
	Diagnostic              any                  `json:"diagnostic,omitempty"`
	ResourceDiagnostic      any                  `json:"resource_diagnostic,omitempty"`
	TargetDiagnostic        any                  `json:"target_diagnostic,omitempty"`
	Target                  any                  `json:"target,omitempty"`
	Reason                  string               `json:"reason,omitempty"`
	Phase                   string               `json:"phase,omitempty"`
	State                   string               `json:"state,omitempty"`
	Content                 *string              `json:"content,omitempty"`
	PublicationReceipt      *publication.Receipt `json:"publication_receipt,omitempty"`
	ArtifactSchemaID        string               `json:"artifact_schema_id,omitempty"`
	ArtifactDigest          string               `json:"artifact_digest,omitempty"`
	LogicalDigest           string               `json:"logical_digest,omitempty"`
	ArtifactByteLength      *uint64              `json:"artifact_byte_length,omitempty"`
	RetainedFailureMetadata *publication.Failure `json:"retained_failure_metadata,omitempty"`
	Summary                 any                  `json:"summary,omitempty"`
	DurationMS              *uint64              `json:"duration_ms,omitempty"`
	RequestAccounting       any                  `json:"request_accounting,omitempty"`
	Progress                string               `json:"progress,omitempty"`
	CustodyReceipt          any                  `json:"custody_receipt,omitempty"`
	RequestedTool           string               `json:"requested_tool,omitempty"`
	DelegatedEnvelope       string               `json:"delegated_envelope,omitempty"`
	DelegatedDigest         string               `json:"delegated_digest,omitempty"`
	DelegatedOutcome        string               `json:"delegated_outcome,omitempty"`
	DelegatedIsError        *bool                `json:"delegated_is_error,omitempty"`
}

type callResult struct {
	Content           []any    `json:"content"`
	StructuredContent envelope `json:"structuredContent"`
	IsError           bool     `json:"isError"`
}

func (s *Server) Serve(stdin io.Reader, stdout io.Writer) error {
	return s.ServeContext(context.Background(), stdin, stdout)
}

func (s *Server) ServeContext(parent context.Context, stdin io.Reader, stdout io.Writer) error {
	ctx, cancel := context.WithCancel(parent)
	s.lifecycleMu.Lock()
	if s.serveCancel != nil {
		s.serveCancel()
	}
	s.serveGeneration++
	generation := s.serveGeneration
	s.serveCancel = cancel
	s.lifecycleMu.Unlock()
	defer func() {
		cancel()
		s.lifecycleMu.Lock()
		if s.serveGeneration == generation {
			s.serveCancel = nil
		}
		s.lifecycleMu.Unlock()
	}()
	if s.Registry == nil {
		s.Registry = NewRegistryWithPublication(false, s.PublicationRoot != nil)
	}
	bufferSize := s.readBufferSize
	if bufferSize <= 0 {
		bufferSize = 64 * 1024
	}
	reader := bufio.NewReaderSize(stdin, bufferSize)
	encoder := json.NewEncoder(stdout)
	encoder.SetEscapeHTML(false)
	encode := func(resp response) error {
		if s.BeforeResponse != nil {
			s.BeforeResponse()
		}
		// Delivery linearizes at this check, not at completion of Write.
		// Neither a blocking Read nor an in-progress Write is preempted.
		return encoder.Encode(cancelSuccessfulResponse(ctx, resp))
	}
	var readErr error
	for readErr == nil {
		var line []byte
		line, readErr = reader.ReadBytes('\n') // grows per line; no implicit quota
		if len(line) == 0 && readErr != nil {
			break
		}
		// Preserve ScanLines' CRLF and unterminated-final-line behavior.
		line = bytes.TrimSuffix(line, []byte{'\n'})
		line = bytes.TrimSuffix(line, []byte{'\r'})
		var req request
		// Check the original wire value before ID or arguments become maps.
		wireErr := preflightBoundedWire(line)
		if wireErr == nil {
			wireErr = strictjson.RejectDuplicates(line)
		}
		if err := wireErr; err != nil {
			if err := encode(response{JSONRPC: "2.0", Error: &rpcError{Code: -32700, Message: "Parse error: " + err.Error()}}); err != nil {
				return err
			}
			continue
		}
		if err := json.Unmarshal(line, &req); err != nil {
			if err := encode(response{JSONRPC: "2.0", Error: &rpcError{Code: -32700, Message: "Parse error"}}); err != nil {
				return err
			}
			continue
		}
		if req.ID == nil { // MCP notifications have no response.
			continue
		}
		resp := s.handleContext(ctx, req)
		if err := encode(resp); err != nil {
			return err
		}
	}
	if errors.Is(readErr, io.EOF) {
		return nil
	}
	return readErr
}

// Shutdown cancels the active serving context. Closing or interrupting the
// transport reader remains the caller's responsibility.
func (s *Server) Shutdown() {
	s.lifecycleMu.Lock()
	cancel := s.serveCancel
	s.lifecycleMu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (s *Server) handleContext(ctx context.Context, req request) (out response) {
	defer func() { out = cancelSuccessfulResponse(ctx, out) }()
	base := response{JSONRPC: "2.0", ID: req.ID, diagnostic: s.EnvelopeDiagnostic}
	if req.JSONRPC != "2.0" {
		base.Error = &rpcError{Code: -32600, Message: "Invalid Request"}
		return base
	}
	switch req.Method {
	case "initialize":
		base.Result = map[string]any{
			"protocolVersion": protocolVersion,
			"capabilities":    map[string]any{"tools": map[string]any{"listChanged": false}},
			"serverInfo":      map[string]any{"name": "lsp-trace-mcp", "version": "1"},
			"instructions":    automaticWorktreeSessionGuidance,
		}
	case "ping":
		base.Result = map[string]any{}
	case "tools/list":
		tools := make([]map[string]any, 0, len(s.Registry.Advertised()))
		for _, tool := range s.Registry.Advertised() {
			inputSchema := tool.InputSchema
			if tool.PresentationInputSchema != nil {
				inputSchema = tool.PresentationInputSchema
			}
			tools = append(tools, map[string]any{"name": tool.Name, "description": tool.Description, "inputSchema": inputSchema})
		}
		base.Result = map[string]any{"tools": tools}
	case "tools/call":
		return s.callContext(ctx, base, req.Params)
	default:
		base.Error = &rpcError{Code: -32601, Message: "Method not found"}
	}
	return base
}

func normalizeStructuralContextV2Arguments(name string, args map[string]any) {
	if name != mcpcontract.StructuralContextV2Tool {
		return
	}
	defaults := map[string]any{
		"analysis":           map[string]any{"kind": "NEIGHBORHOOD"},
		"up_depth":           float64(1),
		"down_depth":         float64(1),
		"max_nodes":          float64(100),
		"timeout_ms":         float64(30000),
		"request_timeout_ms": float64(15000),
		"max_messages":       float64(64),
		"max_bytes":          float64(4194304),
	}
	for field, value := range defaults {
		if _, present := args[field]; !present {
			args[field] = value
		}
	}
	normalizeStructuralContextV2SourceOnlyProjection(args)
	locator, ok := args["regex_locator"].(map[string]any)
	if !ok {
		return
	}
	limits, ok := locator["limits"].(map[string]any)
	if !ok {
		return
	}
	for field, value := range map[string]any{
		"max_document_bytes": float64(60 * 1024),
		"max_matches":        float64(100),
		"max_pattern_bytes":  float64(4 * 1024),
		"max_work":           float64(64 * 1024),
	} {
		if _, present := limits[field]; !present {
			limits[field] = value
		}
	}
}

func normalizeStructuralContextV2SourceOnlyProjection(args map[string]any) {
	projection, ok := args["projection"].(map[string]any)
	if !ok || projection["mode"] != "TARGET" || projection["include_relation_occurrences"] != false || !zeroArgumentNumber(args["up_depth"]) || !zeroArgumentNumber(args["down_depth"]) {
		return
	}
	_, position := boundedArgumentNumber(args["line"])
	_, character := boundedArgumentNumber(args["character"])
	_, symbol := args["symbol"].(string)
	_, regex := args["regex_locator"].(map[string]any)
	if !(position && character || symbol || regex) {
		return
	}
	if _, present := projection["include_ancillary"]; !present {
		projection["include_ancillary"] = false
	}
	if _, present := projection["display_range_policy"]; !present {
		projection["display_range_policy"] = "FULL_DEFINITION"
	}
	if _, present := projection["limits"]; !present {
		projection["limits"] = map[string]any{
			"max_objects": float64(80), "max_ranges": float64(80), "max_source_bytes": float64(2097152), "max_work": float64(10000), "max_response_bytes": float64(8388608),
			"max_additional_documents": float64(20), "max_document_requests": float64(21), "max_document_bytes": float64(1048576), "max_total_document_bytes": float64(8388608),
			"max_document_messages": float64(32), "max_document_acquisition_work": float64(21), "max_display_resolution_work": float64(21),
		}
	}
}

// cancelSuccessfulResponse is the common call-return and wire-delivery decision.
// It examines produced typed results, never raw arguments or schema aliases.
// Errors remain meaningful after cancellation. EXECUTE's outer success denotes
// dispatch, not operation success: a typed delegated error remains deliverable.
// No lifecycle success is exempt, including one racing with Server.Shutdown.
func cancelSuccessfulResponse(ctx context.Context, resp response) response {
	if resp.Error != nil || resp.Result == nil {
		return resp
	}
	if result, ok := resp.Result.(callResult); ok {
		env := result.StructuredContent
		if result.IsError || env.IsError || env.DelegatedIsError != nil && *env.DelegatedIsError {
			return resp
		}
	}
	if ctx.Err() != nil {
		return cancelledResponse(resp)
	}
	return resp
}

func cancelledResponse(base response) response {
	return response{JSONRPC: base.JSONRPC, ID: base.ID, Error: &rpcError{Code: -32800, Message: "Request cancelled"}}
}

func (s *Server) callContext(ctx context.Context, base response, raw json.RawMessage) (out response) {
	defer func() { out = cancelSuccessfulResponse(ctx, out) }()
	// Also cover internal callers entering with raw params rather than Serve.
	var params callParams
	selected, decodeErr := decodeBoundedParams(raw, &params)
	if !selected {
		if err := strictjson.RejectDuplicates(raw); err != nil {
			base.Error = &rpcError{Code: -32602, Message: "Invalid params: " + err.Error()}
			return base
		}
		decodeErr = decodeClosed(raw, &params, "name", "arguments", "_meta")
	}
	if decodeErr != nil || params.Name == "" {
		base.Error = &rpcError{Code: -32602, Message: "Invalid params"}
		return base
	}
	if params.Arguments == nil {
		var members map[string]json.RawMessage
		if err := json.Unmarshal(raw, &members); err != nil {
			base.Error = &rpcError{Code: -32602, Message: "Invalid params"}
			return base
		}
		if _, present := members["arguments"]; present {
			base.Error = &rpcError{Code: -32602, Message: "Invalid params"}
			return base
		}
		params.Arguments = map[string]any{}
	}
	tool, ok := s.Registry.Resolve(params.Name)
	if !ok {
		base.Error = &rpcError{Code: -32602, Message: "Unknown tool: " + params.Name}
		return base
	}
	normalizeStructuralContextV2Arguments(tool.Name, params.Arguments)
	if err := validateArguments(tool, params.Arguments); err != nil {
		base.Error = &rpcError{Code: -32602, Message: "Invalid tool arguments: " + err.Error()}
		return base
	}
	if tool.Name == "lsp_trace_v1_execute" {
		if nested, selected, err := decodeGatewayRequest(params.Arguments); selected {
			if err != nil {
				base.Error = &rpcError{Code: -32602, Message: "Invalid tool arguments: " + err.Error()}
				return base
			}
			return s.callGatewayContext(ctx, base, nested)
		}
	}
	if tool.semanticValidator != nil {
		if err := tool.semanticValidator(ctx, tool, cloneMap(params.Arguments)); err != nil {
			base.Error = &rpcError{Code: -32602, Message: "Invalid tool arguments: " + err.Error()}
			return base
		}
	}
	requestID := s.nextRequestID()
	if tool.Availability != Enabled {
		env := envelope{
			EnvelopeVersion: "1", EnvelopeSchemaID: disabledEnvelopeSchemaID, Tool: tool.Name, RequestID: requestID,
			Outcome: "DOMAIN_ERROR", OperationStatus: "FAILED", IsError: true, Code: "TOOL_NOT_IMPLEMENTED",
		}
		return bindEnvelope(base, tool, env)
	}
	selector, publicationRequested := params.Arguments["output_selector"].(string)
	groupBy, _ := params.Arguments["group_by"].(string)
	groupedSlice := tool.Name == "lsp_trace_v3_slice" && groupBy == "leiden"
	detail, _ := params.Arguments["detail"].(string)
	transportDetail := detail
	if tool.ExecutorFamily == LifecycleExecutorFamily || tool.Name == "lsp_trace_v1_schema_get" {
		transportDetail = ""
	}
	compact := transportDetail == "compact"
	if compact && !publicationRequested {
		env := domainErrorEnvelope(tool.Name, requestID, "OUTPUT_REQUIRES_SELECTOR", []string{"compact detail requires output_selector so the full artifact remains available; a selector is a caller-supplied publication destination, not the artifact or its schema identity; configure --publication-root and set output_selector on the artifact-producing operation; through lsp_trace_v1_execute use request.arguments.output_selector"})
		return bindEnvelope(base, tool, env)
	}
	if publicationRequested && s.PublicationRoot == nil {
		env := domainErrorEnvelope(tool.Name, requestID, "OUTPUT_SELECTOR_UNSAFE", []string{"selector publication is disabled"})
		return bindEnvelope(base, tool, env)
	}
	executor := s.Executor
	if routed, ok := s.Executors[tool.ExecutorFamily]; ok {
		executor = routed
	}
	if executor == nil {
		env := domainErrorEnvelope(tool.Name, requestID, "OUTPUT_VALIDATION_FAILED", []string{"operation executor unavailable for family " + string(tool.ExecutorFamily)})
		return bindEnvelope(base, tool, env)
	}
	operationArguments := params.Arguments
	if publicationRequested || transportDetail != "" {
		operationArguments = make(map[string]any, len(params.Arguments))
		for key, value := range params.Arguments {
			if (key != "output_selector" || groupedSlice) && (key != "detail" || transportDetail == "") {
				operationArguments[key] = value
			}
		}
	}
	opInput, err := json.Marshal(operationArguments)
	if err != nil {
		env := domainErrorEnvelope(tool.Name, requestID, "OUTPUT_VALIDATION_FAILED", []string{err.Error()})
		return bindEnvelope(base, tool, env)
	}
	var opResult operation.Result
	var hostSession *operation.HostSession
	var failure *operation.Failure
	if groupedSlice {
		opInput, hostSession, failure = s.bindGroupedSession(opInput)
	}
	started := time.Now()
	if failure == nil {
		opResult, failure = executor.Execute(ctx, operation.Request{
			Name: operationName(tool.Name), RequestID: requestID, Input: opInput, PublicationRoot: s.PublicationRoot, ArtifactStore: s.ArtifactStore, HostSession: hostSession,
		})
	}
	// A successful execution must not proceed to publication after cancellation.
	// Preserve actual operation failures and their established typed envelopes.
	if failure == nil && ctx.Err() != nil {
		return cancelledResponse(base)
	}
	if groupedSlice {
		publicationRequested = false
		compact = false
	}
	if failure != nil {
		var retainedFailure *retainedoperation.Failure
		if tool.Name == mcpcontract.HydratedTool && errors.As(failure, &retainedFailure) {
			errorSchema := retainedinspection.DomainErrorEnvelopeSchemaID
			if retainedFailure.Mixed {
				errorSchema = retainedinspection.MixedDomainErrorEnvelopeSchemaID
			}
			return bindEnvelope(base, tool, envelope{
				EnvelopeVersion: "1", EnvelopeSchemaID: errorSchema,
				Tool: tool.Name, RequestID: requestID, Outcome: "DOMAIN_ERROR", OperationStatus: "FAILED", IsError: true,
				Phase: retainedFailure.Phase, State: retainedFailure.State, Diagnostics: append([]string(nil), retainedFailure.Diagnostics...),
			})
		}
		if tool.ExecutorFamily == ContextSymbolChurnExecutorFamily || tool.ExecutorFamily == ContextSymbolChurnCaptureExecutorFamily {
			state, phase := failure.Code, "ACQUISITION"
			switch state {
			case operation.FailureInvalidInput:
				state, phase = "INVALID_INPUT", "DECODE"
			case "PROFILE_UNAVAILABLE":
				phase = "PROFILE"
			case "TIMEOUT", "RESOURCE_LIMIT", "ACQUISITION_FAILED":
			case "STRUCTURAL_ACQUISITION_FAILED":
				phase = "STRUCTURAL_ACQUISITION"
			case "WORKSPACE_UNAVAILABLE":
				phase = "WORKSPACE"
			case "SYMBOL_CHURN_ACQUISITION_FAILED":
				phase = "SYMBOL_CHURN_ACQUISITION"
			default:
				state = "ACQUISITION_FAILED"
			}
			message := state
			if failure.Err != nil {
				message = failure.Err.Error()
			}
			if tool.ExecutorFamily == ContextSymbolChurnCaptureExecutorFamily {
				return bindEnvelope(base, tool, contextSymbolChurnDomainErrorEnvelopeFor(tool.Name, mcpcontract.ContextSymbolChurnCaptureDomainErrorID, requestID, phase, state, message))
			}
			return bindEnvelope(base, tool, contextSymbolChurnDomainErrorEnvelope(requestID, phase, state, message))
		}
		if tool.ExecutorFamily == ContextChurnExecutorFamily {
			phase, state := "HISTORY", "GIT_FAILED"
			if failure.Code == operation.FailureInvalidInput {
				phase, state = "DECODE", "INVALID_INPUT"
			} else if failure.Code == "TIMEOUT" {
				state = "TIMEOUT"
			} else if failure.Code == "RESOURCE_LIMIT" {
				state = "RESOURCE_LIMIT"
			}
			message := state
			if failure.Err != nil {
				message = failure.Err.Error()
			}
			return bindEnvelope(base, tool, contextChurnDomainErrorEnvelope(requestID, phase, state, message))
		}
		if tool.ExecutorFamily == StructuralDeltaExecutorFamily {
			phase := "COMPARE"
			if failure.Code == "INVALID_INPUT" {
				phase = "DECODE"
			}
			return bindEnvelope(base, tool, structuralDeltaDomainErrorEnvelope(requestID, phase, failure.Code, failure.Err.Error()))
		}
		if tool.ExecutorFamily == StructuralContextExecutorFamily || tool.ExecutorFamily == StructuralContextSymbolExecutorFamily || tool.ExecutorFamily == StructuralContextSymbolV2ExecutorFamily || tool.ExecutorFamily == StructuralContextV2ExecutorFamily {
			var domain *transientstructural.DomainFailure
			if errors.As(failure.Err, &domain) {
				if (domain.State == transientstructural.StateTruncated && tool.Name != mcpcontract.StructuralContextV2Tool) || (tool.Name == mcpcontract.StructuralContextSymbolV2Tool && domain.State == transientstructural.StateResourceLimit) {
					return bindEnvelope(base, tool, structuralContextTruncationEnvelope(tool.Name, domain, operationArguments))
				}
				if tool.Name == mcpcontract.StructuralContextTool && domain.Phase == transientstructural.PhasePreflight && domain.State == transientstructural.StateSourceUnavailable && domain.Reason == transientstructural.FailureReasonDocumentOutsideWorkspace {
					// V1's frozen domain-error vocabulary has no source-unavailable state.
					// Preserve the fail-closed preflight classification without exposing
					// the V2-only reason or any source identity details.
					legacy := *domain
					legacy.State = transientstructural.StateInvalidServerResponse
					legacy.Reason = ""
					domain = &legacy
				}
				return bindEnvelope(base, tool, structuralContextTraversalDomainError(tool.Name, domain, operationArguments))
			}
			state := failure.Code
			phase := "TRAVERSAL"
			switch state {
			case "SESSION_NOT_FOUND", "SESSION_NOT_READY", "STALE_GENERATION", operation.FailureInvalidInput:
				phase, state = "PREFLIGHT", "TARGET_NOT_FOUND"
			case "REQUEST_TIMEOUT":
				phase, state = "TRAVERSAL", "TIMEOUT"
			case "REQUEST_CANCELLED", "CANCELLED":
				phase, state = "TRAVERSAL", "CANCELLED"
			case "RESOURCE_EXHAUSTED":
				phase, state = "TRAVERSAL", "RESOURCE_LIMIT"
			case "INVALID_SERVER_RESPONSE":
				phase = "TRAVERSAL"
			case "WORKSPACE_SYMBOL_ABSENT", "WORKSPACE_SYMBOL_OUTSIDE_WORKSPACE":
				phase, state = "PREFLIGHT", "TARGET_NOT_FOUND"
			case "WORKSPACE_SYMBOL_AMBIGUOUS":
				phase, state = "PREFLIGHT", "AMBIGUOUS_TARGET"
			case "WORKSPACE_SYMBOL_MALFORMED":
				phase, state = "PREFLIGHT", "INVALID_SERVER_RESPONSE"
			default:
				state = "INVALID_SERVER_RESPONSE"
			}
			fallbackDomain := &transientstructural.DomainFailure{Phase: transientstructural.Phase(phase), State: transientstructural.TerminalState(state)}
			if phase == "TRAVERSAL" && state == "INVALID_SERVER_RESPONSE" {
				fallbackDomain.Reason = transientstructural.FailureReasonTraversalFailed
			}
			return bindEnvelope(base, tool, structuralContextTraversalDomainError(tool.Name, fallbackDomain, operationArguments))
		}
		if tool.ExecutorFamily == CensusExecutorFamily {
			return bindEnvelope(base, tool, censusDomainErrorEnvelope(tool.Name, requestID, "config", "INVALID_CONFIG"))
		}
		code, diagnostics := normalizeDomainFailure(failure)
		if tool.ExecutorFamily == LifecycleExecutorFamily {
			code = failure.Code
			env := domainErrorEnvelope(tool.Name, requestID, code, diagnostics)
			if tool.Name == mcpcontract.DeriveWorkspaceTool {
				env.EnvelopeSchemaID = mcpcontract.DeriveWorkspaceDomainErrorID
			}
			return bindLifecycleEnvelope(base, tool, env)
		}
		if tool.ExecutorFamily == IncomingExecutorFamily || tool.ExecutorFamily == SliceExecutorFamily || tool.ExecutorFamily == AcquisitionV2ExecutorFamily || tool.ExecutorFamily == TraceExecutorFamily {
			code = failure.Code
			switch code {
			case operation.FailureInvalidInput, "DOCUMENT_SYMBOL_ABSENT", "DOCUMENT_SYMBOL_AMBIGUOUS", "LANGUAGE_ID_UNAVAILABLE":
				code = "INPUT_INVALID"
			case "DOCUMENT_SYMBOL_UNSUPPORTED", "UNSUPPORTED_DOCUMENT_SYMBOL", "DOCUMENT_SYMBOL_UNPREPARABLE":
				code = "UNSUPPORTED_CALL_HIERARCHY"
			case "DOCUMENT_SYMBOL_FAILED", "DOCUMENT_SYMBOL_MALFORMED_RANGE", "DOCUMENT_SYMBOL_PREPARE_FAILED", "RELATION_PROVIDER_MALFORMED", "RELATION_PROVIDER_KIND_MISMATCH":
				code = "OUTPUT_VALIDATION_FAILED"
			case "ADAPTER_NOT_AVAILABLE", "RELATION_PROVIDER_FAILED":
				code = "RESOURCE_EXHAUSTED"
			case "CANCELLED":
				code = "REQUEST_CANCELLED"
			case "REQUEST_TIMEOUT", "SESSION_NOT_FOUND", "SESSION_NOT_READY", "STALE_GENERATION", "LIFECYCLE_CONFLICT", "SESSION_POISONED", "RESOURCE_EXHAUSTED", "SESSION_CRASHED", "REQUEST_CANCELLED", "UNSUPPORTED_CALL_HIERARCHY", "UNSUPPORTED_POSITION_ENCODING", "INPUT_FAMILY_MISMATCH", "RELATION_CUSTODY_FAILED", "OUTPUT_VERSION_INCOMPATIBLE", "GRAPH_PUBLICATION_FAILED", "GROUPING_VALIDATION_FAILED", "GROUPING_COMPUTATION_FAILED", "PRESENTATION_PUBLICATION_FAILED":
				// Already in the closed public vocabulary.
			default:
				code = "OUTPUT_VALIDATION_FAILED"
			}
		}
		return bindEnvelope(base, tool, domainErrorEnvelope(tool.Name, requestID, code, diagnostics))
	}
	if tool.ExecutorFamily == CallHierarchyCompositionExecutorFamily {
		var result map[string]any
		if len(opResult.Artifact) == 0 || json.Unmarshal(opResult.Artifact, &result) != nil || mcpcontract.ValidateJSON(mcpcontract.CallHierarchyCompositionResultID, opResult.Artifact) != nil {
			return bindEnvelope(base, tool, domainErrorEnvelope(tool.Name, requestID, "OUTPUT_VALIDATION_FAILED", []string{"experimental composition result validation failed"}))
		}
		return bindEnvelope(base, tool, envelope{EnvelopeVersion: "1", EnvelopeSchemaID: mcpcontract.CallHierarchyCompositionEnvelopeID, Tool: tool.Name, RequestID: requestID, Outcome: "COMPLETE", OperationStatus: "SUCCEEDED", IsError: false, Result: result})
	}
	if tool.ExecutorFamily == ContextSymbolChurnExecutorFamily || tool.ExecutorFamily == ContextSymbolChurnCaptureExecutorFamily {
		var result map[string]any
		var header struct {
			SchemaVersion string `json:"schema_version"`
		}
		valid := len(opResult.Artifact) > 0 && json.Unmarshal(opResult.Artifact, &result) == nil && json.Unmarshal(opResult.Artifact, &header) == nil
		var typed vcssymbolsidecar.Result
		var typedV3 *vcssymbolsidecar.ResultV3
		envelopeVersion := "2"
		schemaID := mcpcontract.ContextSymbolChurnSuccessV2ID
		if valid {
			switch header.SchemaVersion {
			case vcssymbolsidecar.SchemaVersion:
				valid = json.Unmarshal(opResult.Artifact, &typed) == nil && mcpcontract.ValidateJSON(mcpcontract.ContextSymbolChurnResultID, opResult.Artifact) == nil
				if tool.ExecutorFamily == ContextSymbolChurnCaptureExecutorFamily {
					schemaID = mcpcontract.ContextSymbolChurnCaptureSuccessID
				}
			case vcssymbolsidecar.SchemaVersionV3:
				var resultV3 vcssymbolsidecar.ResultV3
				valid = json.Unmarshal(opResult.Artifact, &resultV3) == nil && mcpcontract.ValidateJSON(mcpcontract.ContextSymbolChurnResultV3ID, opResult.Artifact) == nil && vcssymbolsidecar.ValidateV3(resultV3) == nil
				typed = resultV3.Result
				typedV3 = &resultV3
				envelopeVersion = "4"
				schemaID = mcpcontract.ContextSymbolChurnSuccessV4ID
				if tool.ExecutorFamily == ContextSymbolChurnCaptureExecutorFamily {
					schemaID = mcpcontract.ContextSymbolChurnCaptureSuccessV3ID
				}
			default:
				valid = false
			}
		}
		if !valid {
			if tool.ExecutorFamily == ContextSymbolChurnCaptureExecutorFamily {
				return bindEnvelope(base, tool, contextSymbolChurnDomainErrorEnvelopeFor(tool.Name, mcpcontract.ContextSymbolChurnCaptureDomainErrorID, requestID, "DELIVERY_CHECK", "CANCELLED", "result validation failed"))
			}
			return bindEnvelope(base, tool, contextSymbolChurnDomainErrorEnvelope(requestID, "DELIVERY_CHECK", "CANCELLED", "result validation failed"))
		}
		summary := contextSymbolChurnSummary(typed)
		if typedV3 != nil {
			summary = contextSymbolChurnV3Summary(*typedV3)
		}
		return bindEnvelope(base, tool, envelope{EnvelopeVersion: envelopeVersion, EnvelopeSchemaID: schemaID, Tool: tool.Name, RequestID: requestID, Outcome: "COMPLETE", OperationStatus: "SUCCEEDED", IsError: false, Result: result, Summary: summary})
	}
	if tool.ExecutorFamily == ContextChurnExecutorFamily {
		var result map[string]any
		if len(opResult.Artifact) == 0 || json.Unmarshal(opResult.Artifact, &result) != nil || mcpcontract.ValidateJSON(mcpcontract.ContextChurnResultID, opResult.Artifact) != nil {
			return bindEnvelope(base, tool, contextChurnDomainErrorEnvelope(requestID, "DELIVERY_CHECK", "CANCELLED", "result validation failed"))
		}
		return bindEnvelope(base, tool, envelope{EnvelopeVersion: "1", EnvelopeSchemaID: mcpcontract.ContextChurnSuccessID, Tool: tool.Name, RequestID: requestID, Outcome: "COMPLETE", OperationStatus: "SUCCEEDED", IsError: false, Result: result})
	}
	if tool.ExecutorFamily == StructuralDeltaExecutorFamily {
		var result map[string]any
		if len(opResult.Artifact) == 0 || json.Unmarshal(opResult.Artifact, &result) != nil || mcpcontract.ValidateJSON(mcpcontract.StructuralDeltaResultID, opResult.Artifact) != nil {
			return bindEnvelope(base, tool, structuralDeltaDomainErrorEnvelope(requestID, "DELIVERY_CHECK", "CANCELLED", "result validation failed"))
		}
		return bindEnvelope(base, tool, envelope{EnvelopeVersion: "1", EnvelopeSchemaID: mcpcontract.StructuralDeltaSuccessID, Tool: tool.Name, RequestID: requestID, Outcome: "COMPLETE", OperationStatus: "SUCCEEDED", IsError: false, Result: result})
	}
	if tool.ExecutorFamily == StructuralContextExecutorFamily || tool.ExecutorFamily == StructuralContextSymbolExecutorFamily || tool.ExecutorFamily == StructuralContextSymbolV2ExecutorFamily || tool.ExecutorFamily == StructuralContextV2ExecutorFamily {
		var result map[string]any
		resultID := mcpcontract.StructuralContextResultID
		successID := mcpcontract.StructuralContextSuccessID
		if tool.ExecutorFamily == StructuralContextSymbolExecutorFamily {
			successID = mcpcontract.StructuralContextSymbolSuccessID
		}
		if tool.ExecutorFamily == StructuralContextV2ExecutorFamily {
			resultID, successID = mcpcontract.UnifiedStructuralContextResultV2ID, mcpcontract.StructuralContextProjectionSuccessID
			var version struct {
				SchemaVersion string `json:"schema_version"`
			}
			if json.Unmarshal(opResult.Artifact, &version) == nil && version.SchemaVersion == "lsp-trace.unified-structural-context-result.v3" {
				resultID, successID = mcpcontract.UnifiedStructuralContextResultV3ID, mcpcontract.StructuralContextPagingSuccessID
			}
		}
		if tool.ExecutorFamily == StructuralContextSymbolV2ExecutorFamily {
			resultID, successID = mcpcontract.StructuralContextV2ResultID, mcpcontract.StructuralContextSymbolV2SuccessID
		}
		if len(opResult.Artifact) == 0 || json.Unmarshal(opResult.Artifact, &result) != nil || mcpcontract.ValidateJSON(resultID, opResult.Artifact) != nil {
			return bindEnvelope(base, tool, structuralContextDomainErrorEnvelope(tool.Name, "DELIVERY_CHECK", "CANCELLED"))
		}
		correlationID, err := mcpcontract.NewFutureStructuralCorrelationID()
		if err != nil {
			return bindEnvelope(base, tool, structuralContextDomainErrorEnvelope(tool.Name, "DELIVERY_CHECK", "CANCELLED"))
		}
		state, _ := result["state"].(string)
		if tool.ExecutorFamily == StructuralContextV2ExecutorFamily || tool.ExecutorFamily == StructuralContextSymbolV2ExecutorFamily {
			state = "COMPLETE"
		}
		return bindEnvelope(base, tool, envelope{EnvelopeVersion: "1", EnvelopeSchemaID: successID, Tool: tool.Name, RequestID: correlationID, Outcome: state, OperationStatus: "SUCCEEDED", IsError: false, Result: result})
	}
	if tool.ExecutorFamily == CensusExecutorFamily {
		var projected envelope
		if len(opResult.Artifact) == 0 || json.Unmarshal(opResult.Artifact, &projected) != nil || projected.Tool != mcpcontract.CensusTool || projected.RequestID != requestID || mcpcontract.ValidateFutureCensusEnvelopeExclusive(opResult.Artifact) != nil {
			return bindEnvelope(base, tool, censusDomainErrorEnvelope(tool.Name, requestID, "assembly", "ASSEMBLY_FAILED"))
		}
		return bindEnvelope(base, tool, projected)
	}
	if tool.ExecutorFamily == LifecycleExecutorFamily {
		schemaID := resultEnvelopeSchemaID
		if tool.Name == mcpcontract.DeriveWorkspaceTool {
			schemaID = mcpcontract.DeriveWorkspaceSuccessID
		}
		return bindLifecycleEnvelope(base, tool, envelope{
			EnvelopeVersion: "1", EnvelopeSchemaID: schemaID, Tool: tool.Name, RequestID: requestID,
			Outcome: "COMPLETE", OperationStatus: "SUCCEEDED", Result: opResult.Value,
		})
	}
	if tool.Name == "lsp_trace_v1_capabilities" || (tool.Name == "lsp_trace_v1_schema_get" && detail == "compact") {
		env := envelope{
			EnvelopeVersion: "1", EnvelopeSchemaID: resultEnvelopeSchemaID, Tool: tool.Name, RequestID: requestID,
			Outcome: "COMPLETE", OperationStatus: "SUCCEEDED", Result: opResult.Value,
		}
		return bindEnvelope(base, tool, env)
	}
	artifactID := artifactSchemaID(opResult.Artifact)
	var admittedNative *graphprovenance.NativeOpened
	if artifactID == graphprovenance.NativeRecordSchemaID && tool.Name != "lsp_trace_v1_schema_get" {
		opened, err := graphprovenance.OpenNativeRecordBytes(ctx, s.ArtifactStore, opResult.Artifact, graphprovenance.NativeRetentionLimits{}, nil)
		if err != nil {
			return bindEnvelope(base, tool, domainErrorEnvelope(tool.Name, requestID, "OUTPUT_VALIDATION_FAILED", []string{"native parent/dependency admission failed"}))
		}
		admittedNative = &opened
	}
	if artifactID == retainedinspection.MixedProjectionSchemaID && tool.Name != "lsp_trace_v1_schema_get" {
		if _, err := schema.ValidateFor(opResult.Artifact, schema.FamilyMixedSourceProjection, "v1"); err != nil {
			return bindEnvelope(base, tool, domainErrorEnvelope(tool.Name, requestID, "OUTPUT_VALIDATION_FAILED", []string{err.Error()}))
		}
	}
	if artifactID == retainedmanifest.SchemaIDV2 && tool.Name != "lsp_trace_v1_schema_get" {
		_, err := retainedmanifest.CheckMetadataV2(opResult.Artifact)
		if err == nil && tool.ExecutorFamily == AcquisitionV2ExecutorFamily {
			_, err = retainedresolver.NewNativeResolution(ctx, s.ArtifactStore, opResult.Artifact, nil, retainedresolver.Dependencies{}, nil)
		}
		if err != nil {
			return bindEnvelope(base, tool, domainErrorEnvelope(tool.Name, requestID, "OUTPUT_VALIDATION_FAILED", []string{err.Error()}))
		}
	}
	if artifactID == "" || !containsSchemaID(tool.ArtifactSchemaIDs, artifactID) {
		env := domainErrorEnvelope(tool.Name, requestID, "OUTPUT_VALIDATION_FAILED", []string{"artifact schema identity is not permitted"})
		return bindEnvelope(base, tool, env)
	}
	if tool.Name == "lsp_trace_v1_validate" && artifactID == retainedmanifest.SchemaIDV2 {
		if publicationRequested {
			return bindEnvelope(base, tool, domainErrorEnvelope(tool.Name, requestID, "INPUT_INVALID", []string{"metadata validation does not publish evidence"}))
		}
		return bindEnvelope(base, tool, envelope{EnvelopeVersion: "1", EnvelopeSchemaID: mcpcontract.MixedReferenceValidationEnvelopeID, Tool: tool.Name, RequestID: requestID, Outcome: "COMPLETE", OperationStatus: "SUCCEEDED", Result: map[string]any{"schema_version": retainedmanifest.VersionV2, "qualification": retainedmanifest.MetadataOnlyV2}})
	}
	if tool.Name == mcpcontract.ProgramCLeidenTool || groupedSlice || artifactID == mcpcontract.ProgramCLeidenArtifactID || artifactID == mcpcontract.ProgramCMixedArtifactID {
		if err := validatePresentationDelivery(ctx, tool.Name, opInput, opResult, s.ArtifactStore); err != nil {
			return bindEnvelope(base, tool, domainErrorEnvelope(tool.Name, requestID, "OUTPUT_VALIDATION_FAILED", []string{"presentation failed validation or request binding"}))
		}
	}
	if tool.Name == mcpcontract.ProgramCComposeTool {
		if err := mcpcontract.ValidateJSON(artifactID, opResult.Artifact); err != nil {
			env := domainErrorEnvelope(tool.Name, requestID, "OUTPUT_VALIDATION_FAILED", []string{"composite artifact does not satisfy the registered requested schema"})
			return bindEnvelope(base, tool, env)
		}
	}
	outcome, operationStatus := "COMPLETE", "SUCCEEDED"
	partial := false
	if tool.ExecutorFamily == TraceExecutorFamily {
		if admittedNative == nil {
			return bindEnvelope(base, tool, domainErrorEnvelope(tool.Name, requestID, "OUTPUT_VALIDATION_FAILED", []string{"trace requires an admitted native acquisition record"}))
		}
		partial = !admittedNative.Views.AcquisitionComplete || !admittedNative.Views.Graph.Summary.Complete || admittedNative.Views.Graph.Summary.Truncated
	} else if tool.Name == "lsp_trace_v3_slice" && admittedNative != nil {
		partial = !admittedNative.Views.AcquisitionComplete || !admittedNative.Views.Graph.Summary.Complete || admittedNative.Views.Graph.Summary.Truncated
	} else if tool.ExecutorFamily == IncomingExecutorFamily || tool.ExecutorFamily == SliceExecutorFamily {
		partial = incompleteTraversalArtifact(opResult.Artifact)
	}
	if partial {
		outcome, operationStatus = "PARTIAL", "PARTIAL"
	}
	if !publicationRequested && len(opResult.Artifact) > inlineByteLimit {
		diagnostic := fmt.Sprintf("artifact is %d bytes; inline limit is %d bytes; a selector is a caller-supplied publication destination, not the artifact or its schema identity; configure --publication-root and retry with output_selector on the artifact-producing operation; through lsp_trace_v1_execute use request.arguments.output_selector; retry reacquires the operation", len(opResult.Artifact), inlineByteLimit)
		env := domainErrorEnvelope(tool.Name, requestID, "OUTPUT_REQUIRES_SELECTOR", []string{diagnostic})
		return bindEnvelope(base, tool, env)
	}
	if publicationRequested {
		sum := sha256.Sum256(opResult.Artifact)
		digest := "sha256:" + hex.EncodeToString(sum[:])
		byteLength := uint64(len(opResult.Artifact))
		successEnvelope := envelope{
			EnvelopeVersion: "1", EnvelopeSchemaID: publicationSuccessSchemaID(tool.Name), Tool: tool.Name, RequestID: requestID,
			Outcome: outcome, OperationStatus: operationStatus, ArtifactSchemaID: artifactID,
			LogicalDigest: opResult.LogicalDigest,
		}
		successEnvelope.CustodyReceipt = opResult.CustodyReceipt
		if compact {
			duration := uint64(time.Since(started) / time.Millisecond)
			successEnvelope.EnvelopeSchemaID = compactEnvelopeSchemaID
			summary := compactSummary(opResult.Artifact)
			summary["full_output"] = map[string]any{"delivery": "publication_receipt", "output_selector": selector}
			successEnvelope.Summary = summary
			successEnvelope.DurationMS = &duration
			successEnvelope.RequestAccounting = map[string]any{"request_bytes": uint64(len(opInput)), "response_bytes": byteLength}
			successEnvelope.Progress = "completed"
		}
		failureEnvelope := envelope{
			EnvelopeVersion: "1", EnvelopeSchemaID: publicationFailureSchemaID(tool.Name), Tool: tool.Name, RequestID: requestID,
			Outcome: "PUBLICATION_ERROR", OperationStatus: "FAILED", IsError: true, Code: publication.CodePublicationFailed,
			ArtifactSchemaID: artifactID, ArtifactDigest: digest, ArtifactByteLength: &byteLength,
		}
		if artifactID == retainedinspection.MixedProjectionSchemaID {
			successEnvelope.EnvelopeSchemaID = mcpcontract.MixedHydratedEnvelopeID(successEnvelope.EnvelopeSchemaID)
			failureEnvelope.EnvelopeSchemaID = mcpcontract.MixedHydratedEnvelopeID(failureEnvelope.EnvelopeSchemaID)
		}
		publisher := s.Publisher
		if publisher == nil {
			publisher = publication.NewPublisher()
		}
		publicationResult := publication.NewOperation(publisher, publication.Request{
			Root: s.PublicationRoot, Selector: selector, Bytes: opResult.Artifact, ArtifactSchemaID: artifactID, Trace: s.PublicationTrace,
		}).PublishContext(ctx)
		if publicationResult.Failure == nil && supportsV1Verification(artifactID) {
			publicationResult = publisher.PublishVerifiedGenerationContext(ctx, s.PublicationRoot, opResult.Artifact, artifactID)
		}
		if publicationResult.Failure != nil {
			// Context failures are transport cancellation, not a new stage in
			// the frozen publication-error schemas. Preserve other failures.
			if errors.Is(publicationResult.Err(), context.Canceled) || errors.Is(publicationResult.Err(), context.DeadlineExceeded) {
				return cancelledResponse(base)
			}
			if publicationResult.Failure.Code == publication.CodeOutputSelectorUnsafe {
				env := domainErrorEnvelope(tool.Name, requestID, publication.CodeOutputSelectorUnsafe, []string{"output selector is unsafe"})
				return bindEnvelope(base, tool, env)
			}
			failureEnvelope.RetainedFailureMetadata = publicationResult.Failure
			return bindEnvelope(base, tool, failureEnvelope)
		}
		successEnvelope.PublicationReceipt = publicationResult.Receipt
		return bindEnvelope(base, tool, successEnvelope)
	}
	content := string(opResult.Artifact)
	envelopeID := artifactSuccessSchemaID(tool.Name)
	if tool.Name == mcpcontract.ProgramCLeidenTool && artifactID == mcpcontract.ProgramCMixedArtifactID {
		envelopeID = mcpcontract.ProgramCMixedArtifactEnvelopeID
	}
	if tool.Name == mcpcontract.HydratedTool {
		switch artifactID {
		case retainedinspection.SourceProjectionSchemaID:
			envelopeID = retainedinspection.ArtifactEnvelopeSchemaID
		case retainedinspection.MixedProjectionSchemaID:
			envelopeID = retainedinspection.MixedArtifactEnvelopeSchemaID
		case retainedinspection.SourceProjectionSchemaV3ID:
			envelopeID = retainedinspection.ArtifactEnvelopeSchemaV3ID
		}
	}
	env := envelope{
		EnvelopeVersion: "1", EnvelopeSchemaID: envelopeID, Tool: tool.Name, RequestID: requestID,
		Outcome: outcome, OperationStatus: operationStatus, Content: &content, ArtifactSchemaID: artifactID,
		LogicalDigest: opResult.LogicalDigest,
	}
	env.CustodyReceipt = opResult.CustodyReceipt
	return bindEnvelope(base, tool, env)
}

type gatewayRequest struct {
	Operation string         `json:"operation"`
	Arguments map[string]any `json:"arguments"`
}

func decodeGatewayRequest(arguments map[string]any) (gatewayRequest, bool, error) {
	requestValue, ok := arguments["request"].(map[string]any)
	if !ok {
		return gatewayRequest{}, true, errors.New("gateway request requires request object")
	}
	raw, err := json.Marshal(requestValue)
	if err != nil {
		return gatewayRequest{}, true, err
	}
	var nested gatewayRequest
	if err := decodeClosed(raw, &nested, "operation", "arguments"); err != nil {
		return gatewayRequest{}, true, err
	}
	if nested.Operation == "" || nested.Arguments == nil {
		return gatewayRequest{}, true, errors.New("gateway request requires canonical operation and arguments object")
	}
	return nested, true, nil
}

func (s *Server) callGatewayContext(ctx context.Context, base response, nested gatewayRequest) response {
	target, ok := s.Registry.ResolveCanonical(nested.Operation)
	if !ok {
		base.Error = &rpcError{Code: -32602, Message: "Invalid tool arguments: gateway target must be a known canonical tool"}
		return base
	}
	if target.Name == "lsp_trace_v1_execute" {
		base.Error = &rpcError{Code: -32602, Message: "Invalid tool arguments: recursive execute gateway is forbidden"}
		return base
	}
	rawParams, err := json.Marshal(callParams{Name: target.Name, Arguments: nested.Arguments})
	if err != nil {
		base.Error = &rpcError{Code: -32602, Message: "Invalid tool arguments"}
		return base
	}
	delegated := s.callContext(ctx, response{JSONRPC: base.JSONRPC, ID: base.ID, diagnostic: base.diagnostic}, rawParams)
	if delegated.Error != nil {
		return delegated
	}
	result, ok := delegated.Result.(callResult)
	if !ok {
		base.Error = &rpcError{Code: -32603, Message: "Internal error: invalid delegated result"}
		return base
	}
	delegatedBytes, err := json.Marshal(result.StructuredContent)
	if err != nil {
		base.Error = &rpcError{Code: -32603, Message: "Internal error: invalid delegated envelope"}
		return base
	}
	sum := sha256.Sum256(delegatedBytes)
	isError := result.StructuredContent.IsError
	env := envelope{
		EnvelopeVersion: "1", EnvelopeSchemaID: mcpcontract.ExecuteGatewayEnvelopeID, Tool: "lsp_trace_v1_execute", RequestID: s.nextRequestID(),
		Outcome: "COMPLETE", OperationStatus: "SUCCEEDED", RequestedTool: target.Name,
		DelegatedEnvelope: string(delegatedBytes), DelegatedDigest: "sha256:" + hex.EncodeToString(sum[:]),
		DelegatedOutcome: result.StructuredContent.Outcome, DelegatedIsError: &isError,
	}
	executeTool, _ := s.Registry.ResolveCanonical("lsp_trace_v1_execute")
	return bindEnvelope(base, executeTool, env)
}

func incompleteTraceV5Artifact(artifact []byte) (bool, error) {
	if _, err := graphprovenance.ValidateFor(artifact, graphprovenance.Family, "v5"); err != nil {
		return false, err
	}
	var envelope graphprovenance.EvidenceV5
	if err := json.Unmarshal(artifact, &envelope); err != nil {
		return false, err
	}
	native, err := base64.StdEncoding.DecodeString(envelope.GraphV5)
	if err != nil {
		return false, err
	}
	decoded, err := graph.DecodeNativeV3(native)
	if err != nil {
		return false, err
	}
	return !decoded.Summary.Complete || decoded.Summary.Truncated, nil
}

func incompleteTraversalArtifact(artifact []byte) bool {
	var value struct {
		Complete *bool `json:"complete"`
		Summary  struct {
			Complete          *bool `json:"complete"`
			TraversalComplete *bool `json:"traversal_complete"`
		} `json:"summary"`
	}
	if json.Unmarshal(artifact, &value) != nil {
		return false
	}
	if value.Complete != nil {
		return !*value.Complete
	}
	if value.Summary.Complete != nil {
		return !*value.Summary.Complete
	}
	return value.Summary.TraversalComplete != nil && !*value.Summary.TraversalComplete
}

func compactSummary(artifact []byte) map[string]any {
	var value map[string]any
	_ = json.Unmarshal(artifact, &value)
	out := map[string]any{"artifact_byte_length": uint64(len(artifact))}
	if value["schema_version"] == "lsp-trace.bounded-retained-ranking.v1" {
		for _, key := range []string{"status", "reason", "iterations", "work", "residual", "score_mass", "residual_iteration", "group_count"} {
			out[key] = value[key]
		}
	}
	for _, key := range []string{"schema_version", "inspection_schema_version", "filter_schema_version"} {
		if v, ok := value[key]; ok {
			out[key] = v
		}
	}
	for _, key := range []string{"nodes", "edges", "terminals", "frontier", "diagnostics"} {
		if v, ok := value[key].([]any); ok {
			out[key+"_count"] = len(v)
		}
	}
	if diagnostics, ok := value["diagnostics"].([]any); ok && len(diagnostics) > 0 {
		out["diagnostic_summary"] = compactDiagnosticSummary(diagnostics)
	}
	return out
}

func compactDiagnosticSummary(diagnostics []any) map[string]any {
	const maxExamples = 3
	type example struct {
		Phase    string `json:"phase"`
		Method   string `json:"method,omitempty"`
		Category string `json:"category,omitempty"`
		Count    int    `json:"count"`
	}
	grouped := map[string]example{}
	for _, raw := range diagnostics {
		value, _ := raw.(map[string]any)
		phase, _ := value["phase"].(string)
		method, _ := value["method"].(string)
		category, _ := value["category"].(string)
		key := phase + "\x00" + method + "\x00" + category
		item := grouped[key]
		item.Phase, item.Method, item.Category, item.Count = phase, method, category, item.Count+1
		grouped[key] = item
	}
	keys := make([]string, 0, len(grouped))
	for key := range grouped {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	retained := len(keys)
	if retained > maxExamples {
		retained = maxExamples
	}
	examples := make([]example, 0, retained)
	for _, key := range keys[:retained] {
		examples = append(examples, grouped[key])
	}
	return map[string]any{
		"total_count": len(diagnostics), "distinct_count": len(keys), "retained_count": retained,
		"repeated_count": len(diagnostics) - len(keys), "omitted_count": len(keys) - retained, "examples": examples,
	}
}

func (s *Server) nextRequestID() string {
	return fmt.Sprintf("offline-%d", s.requestSequence.Add(1))
}

func bindLifecycleEnvelope(base response, _ Tool, env envelope) response {
	raw, err := json.Marshal(env)
	if err != nil {
		base.Error = &rpcError{Code: -32603, Message: "Internal error: invalid operation envelope"}
		return base
	}
	base.Result = callResult{Content: []any{map[string]any{"type": "text", "text": string(raw)}}, StructuredContent: env, IsError: env.IsError}
	return base
}

func bindEnvelope(base response, tool Tool, env envelope) response {
	env.EnvelopeSchemaID = canonicalEnvelopeSchemaID(tool, env.EnvelopeSchemaID)
	raw, err := json.Marshal(env)
	if err == nil {
		err = validateEmittedEnvelope(tool, env, raw)
	}
	if err != nil {
		if base.diagnostic != nil {
			base.diagnostic(envelopeValidationClass(err))
		}
		base.Error = &rpcError{Code: -32603, Message: "Internal error: invalid operation envelope"}
		return base
	}
	base.Result = callResult{Content: []any{map[string]any{"type": "text", "text": string(raw)}}, StructuredContent: env, IsError: env.IsError}
	return base
}

func supportsV1Verification(artifactID string) bool {
	return artifactID == mcpcontract.GraphProvenanceV5ArtifactID || artifactID == mcpcontract.GraphV5SourceSnapshotArtifactID
}

func canonicalEnvelopeSchemaID(tool Tool, id string) string {
	switch tool.EnvelopePolicy {
	case EnvelopePolicyHydrated:
		if strings.HasPrefix(id, "https://jaresty.github.io/lsp-trace/mcp/schemas/envelope-inspect-hydrated-mixed-") || id == retainedinspection.MixedArtifactEnvelopeSchemaID || id == retainedinspection.ArtifactEnvelopeSchemaID || id == retainedinspection.ArtifactEnvelopeSchemaV3ID || id == retainedinspection.DomainErrorEnvelopeSchemaID {
			return id
		}
		return mcpcontract.HydratedEnvelopeID(id)
	case EnvelopePolicyProgramCLeiden:
		return mcpcontract.ProgramCLeidenEnvelopeID(id)
	case EnvelopePolicyProgramCCompose:
		return mcpcontract.ProgramCComposeEnvelopeID(id)
	case EnvelopePolicyProgramCInstability:
		return mcpcontract.ProgramCInstabilityEnvelopeID(id)
	case EnvelopePolicyAcquisitionV2:
		return mcpcontract.AcquisitionV2EnvelopeID(id)
	case EnvelopePolicyTrace:
		return mcpcontract.TraceEnvelopeID(id)
	case EnvelopePolicyVerifyRetainedCallsV2:
		return mcpcontract.VerifyRetainedCallsV2EnvelopeID(id)
	case EnvelopePolicyRetainedCalls:
		return mcpcontract.RetainedCallsEnvelopeID(id)
	case EnvelopePolicyRetainedCallsV2:
		return mcpcontract.RetainedCallsV2EnvelopeID(id)
	case EnvelopePolicyBoundedAnalysis:
		return mcpcontract.BoundedAnalysisEnvelopeID(id)
	case EnvelopePolicyBoundedMetrics:
		return mcpcontract.BoundedMetricsEnvelopeID(id)
	case EnvelopePolicyBoundedRanking:
		return mcpcontract.BoundedRankingEnvelopeID(id)
	case EnvelopePolicyPublicAnalyticsV2:
		return mcpcontract.PublicAnalyticsV2EnvelopeID(id)
	default:
		return id
	}
}

const (
	envelopeDiagnosticSchemaIDUnregistered = "SCHEMA_ID_UNREGISTERED"
	envelopeDiagnosticSchemaValidation     = "SCHEMA_VALIDATION"
	envelopeDiagnosticExclusivityZero      = "EXCLUSIVITY_ZERO_MATCH"
	envelopeDiagnosticExclusivityMulti     = "EXCLUSIVITY_MULTI_MATCH"
	envelopeDiagnosticResultValidation     = "RESULT_VALIDATION"
	envelopeDiagnosticContentParity        = "CONTENT_PARITY"
	envelopeDiagnosticUnknown              = "UNKNOWN"
)

func envelopeValidationClass(err error) string {
	if err == nil {
		return ""
	}
	message := err.Error()
	switch {
	case strings.Contains(message, "schema") && (strings.Contains(message, "not permitted") || strings.Contains(message, "required")):
		return envelopeDiagnosticSchemaIDUnregistered
	case strings.Contains(message, "mutually exclusive"):
		return envelopeDiagnosticContentParity
	case strings.Contains(message, "zero matches"):
		return envelopeDiagnosticExclusivityZero
	case strings.Contains(message, "multiple matches"):
		return envelopeDiagnosticExclusivityMulti
	case strings.Contains(message, "validation"):
		return envelopeDiagnosticSchemaValidation
	default:
		return envelopeDiagnosticUnknown
	}
}

func validateEmittedEnvelope(tool Tool, env envelope, raw []byte) error {
	if !containsSchemaID(tool.EnvelopeSchemaIDs, env.EnvelopeSchemaID) {
		return fmt.Errorf("envelope schema %q is not permitted for %s", env.EnvelopeSchemaID, tool.Name)
	}
	hasArtifactMetadata := env.Content != nil || env.PublicationReceipt != nil || env.ArtifactDigest != "" || env.ArtifactByteLength != nil
	if hasArtifactMetadata {
		if env.ArtifactSchemaID == "" {
			return fmt.Errorf("artifact schema identity is required for %s", tool.Name)
		}
		if !containsSchemaID(tool.ArtifactSchemaIDs, env.ArtifactSchemaID) {
			return fmt.Errorf("artifact schema %q is not permitted for %s", env.ArtifactSchemaID, tool.Name)
		}
	} else if env.ArtifactSchemaID != "" {
		return fmt.Errorf("artifact schema identity without artifact delivery metadata for %s", tool.Name)
	}
	if env.Content != nil && env.PublicationReceipt != nil {
		return fmt.Errorf("inline content and publication receipt are mutually exclusive for %s", tool.Name)
	}
	switch tool.EnvelopePolicy {
	case EnvelopePolicyCensus:
		return mcpcontract.ValidateFutureCensusEnvelopeExclusive(raw)
	case EnvelopePolicyStructuralDelta:
		return mcpcontract.ValidateStructuralDeltaEnvelopeExclusive(raw)
	case EnvelopePolicyStructuralContext:
		return mcpcontract.ValidateStructuralContextEnvelopeExclusive(raw)
	case EnvelopePolicyStructuralContextSymbol:
		return mcpcontract.ValidateStructuralContextSymbolEnvelopeExclusive(raw)
	case EnvelopePolicyStructuralContextSymbolV2:
		return mcpcontract.ValidateStructuralContextSymbolV2EnvelopeExclusive(raw)
	case EnvelopePolicyStructuralContextV2:
		return mcpcontract.ValidateStructuralContextV2EnvelopeExclusive(raw)
	case EnvelopePolicyContextChurn:
		return mcpcontract.ValidateContextChurnEnvelopeExclusive(raw)
	case EnvelopePolicyContextSymbolChurn:
		return mcpcontract.ValidateContextSymbolChurnEnvelopeExclusive(raw)
	case EnvelopePolicyContextSymbolChurnCapture:
		return mcpcontract.ValidateContextSymbolChurnCaptureEnvelopeExclusive(raw)
	case EnvelopePolicyCallHierarchyComposition:
		return mcpcontract.ValidateJSON(mcpcontract.CallHierarchyCompositionEnvelopeID, raw)
	default:
		return mcpcontract.ValidateEnvelopeExclusive(raw)
	}
}

func containsSchemaID(ids []string, wanted string) bool {
	for _, id := range ids {
		if id == wanted {
			return true
		}
	}
	return false
}

func censusDomainErrorEnvelope(tool, requestID, stage, code string) envelope {
	return envelope{
		EnvelopeVersion: "1", EnvelopeSchemaID: mcpcontract.CensusDomainErrorID, Tool: tool, RequestID: requestID,
		Outcome: "DOMAIN_ERROR", OperationStatus: "FAILED", IsError: true,
		Error: map[string]any{"schema_version": "lsp-trace.census-diagnostic.v1", "status": "FAILED", "stage": stage, "code": code, "retry": true, "detail": "request violates the census input schema or configuration invariant; correct the request fields and resubmit"},
	}
}

func domainErrorEnvelope(tool, requestID, code string, diagnostics []string) envelope {
	return envelope{
		EnvelopeVersion: "1", EnvelopeSchemaID: domainFailureSchemaID(tool), Tool: tool, RequestID: requestID,
		Outcome: "DOMAIN_ERROR", OperationStatus: "FAILED", IsError: true, Code: code,
		Diagnostics: diagnostics,
	}
}

func artifactSuccessSchemaID(tool string) string {
	if tool == mcpcontract.CustodyExecuteTool {
		return executionArtifactEnvelopeSchemaID
	}
	return artifactEnvelopeSchemaID
}

func publicationSuccessSchemaID(tool string) string {
	if tool == mcpcontract.CustodyExecuteTool {
		return executionPublicationEnvelopeSchemaID
	}
	return publicationEnvelopeSchemaID
}

func publicationFailureSchemaID(tool string) string {
	if tool == mcpcontract.CustodyExecuteTool {
		return executionPublicationErrorEnvelopeSchemaID
	}
	return publicationErrorEnvelopeSchemaID
}

func domainFailureSchemaID(tool string) string {
	if tool == mcpcontract.CustodyExecuteTool {
		return executionDomainErrorEnvelopeSchemaID
	}
	if tool == mcpcontract.CensusTool {
		return mcpcontract.CensusDomainErrorID
	}
	return domainEnvelopeSchemaID
}

func normalizeDomainFailure(failure *operation.Failure) (string, []string) {
	code := failure.Code
	switch code {
	case "INPUT_INVALID", "INPUT_FAMILY_MISMATCH":
	case operation.FailureInternal, operation.FailureNotImplemented:
		code = "OUTPUT_VALIDATION_FAILED"
	default:
		code = "INPUT_INVALID"
	}
	diagnostics := append([]string(nil), failure.Diagnostics...)
	if len(diagnostics) == 0 && failure.Err != nil {
		diagnostics = []string{failure.Err.Error()}
	}
	return code, diagnostics
}

func artifactSchemaID(artifact []byte) string {
	var identity struct {
		ID                      string `json:"$id"`
		SchemaVersion           string `json:"schema_version"`
		InspectionSchemaVersion string `json:"inspection_schema_version"`
		FilterSchemaVersion     string `json:"filter_schema_version"`
		Family                  string `json:"Family"`
		Operation               string `json:"Operation"`
		CompositeVersion        string `json:"Version"`
		Format                  string `json:"format"`
	}
	if json.Unmarshal(artifact, &identity) != nil {
		return ""
	}
	if identity.ID != "" {
		return identity.ID
	}
	if identity.Family == "normative-analytics" {
		switch identity.Operation {
		case "ANALYSIS":
			return mcpcontract.PublicAnalyticsV2AnalysisArtifactID
		case "METRICS":
			return mcpcontract.PublicAnalyticsV2MetricsArtifactID
		case "RANKING":
			return mcpcontract.PublicAnalyticsV2RankingArtifactID
		}
	}
	if identity.Format == graphprovenance.NativeRecordFormat {
		return graphprovenance.NativeRecordSchemaID
	}
	version := identity.SchemaVersion
	if version == "" {
		version = identity.InspectionSchemaVersion
	}
	if version == "" {
		version = identity.FilterSchemaVersion
	}
	if version == "" {
		version = identity.CompositeVersion
	}
	if version == "" {
		return ""
	}
	return "https://jaresty.github.io/lsp-trace/schemas/" + version + ".schema.json"
}

func decodeClosed(raw json.RawMessage, dst any, allowed ...string) error {
	var members map[string]json.RawMessage
	if len(raw) == 0 {
		raw = []byte("{}")
	}
	if err := json.Unmarshal(raw, &members); err != nil {
		return err
	}
	set := make(map[string]struct{}, len(allowed))
	for _, key := range allowed {
		set[key] = struct{}{}
	}
	for key := range members {
		if _, ok := set[key]; !ok {
			return fmt.Errorf("unknown member %q", key)
		}
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	return dec.Decode(dst)
}

func validateArguments(tool Tool, arguments map[string]any) error {
	if err := validatePresentationArguments(tool.Name, arguments); err != nil {
		return err
	}
	if tool.Name == "lsp_trace_v1_slice" && tool.Availability == Enabled {
		if err := validateSliceTargetSelector(arguments); err != nil {
			return err
		}
	}
	if (tool.ExecutorFamily == LifecycleExecutorFamily || tool.ExecutorFamily == IncomingExecutorFamily || tool.ExecutorFamily == SliceExecutorFamily) && tool.Availability == Enabled {
		return nil // family executor independently owns closed semantic decoding
	}
	raw, err := json.Marshal(arguments)
	if err != nil {
		return err
	}
	if tool.Availability == Enabled {
		return mcpcontract.ValidateJSON(tool.InputSchemaID, raw)
	}
	// Stage 1 reserves later-stage names but compiles no later-stage input
	// variants. The reserved Stage 1 call shape is therefore exactly {}.
	if len(arguments) != 0 {
		return errors.New("reserved Stage 1 input must be exactly an empty object")
	}
	return nil
}

func validateSliceTargetSelector(arguments map[string]any) error {
	_, hasLine := arguments["line"]
	_, hasCharacter := arguments["character"]
	symbol, hasSymbol := arguments["symbol"]
	if hasSymbol {
		text, ok := symbol.(string)
		if !ok || text == "" {
			return errors.New("symbol must be a non-empty string")
		}
		if hasLine || hasCharacter {
			return errors.New("symbol is mutually exclusive with line and character")
		}
		return nil
	}
	if hasLine && !hasCharacter {
		return errors.New("character is required when line is provided")
	}
	if hasCharacter && !hasLine {
		return errors.New("line is required when character is provided")
	}
	if !hasLine {
		return errors.New("one target selector is required: symbol or line and character")
	}
	return nil
}

func operationName(canonical string) operation.Name {
	switch canonical {
	case "lsp_trace_v1_schema_get":
		return operation.SchemaGet
	case "lsp_trace_v1_validate":
		return operation.Validate
	case "lsp_trace_v2_verify":
		return operation.VerifyV2
	case "lsp_trace_v2_verify_retained_calls":
		return operation.VerifyRetainedCallsV2
	case "lsp_trace_v1_verify":
		return operation.Verify
	case mcpcontract.HydratedTool:
		return operation.InspectHydrated
	case mcpcontract.ProgramCLeidenTool:
		return operation.ProgramCLeiden
	case mcpcontract.ProgramCComposeTool:
		return operation.ProgramCCompose
	case mcpcontract.ProgramCInstabilityTool:
		return operation.ProgramCInstability
	case "lsp_trace_v1_inspect":
		return operation.Inspect
	case "lsp_trace_v1_filter":
		return operation.Filter
	case "lsp_trace_v1_export_retained_calls":
		return operation.ExportRetainedCalls
	case "lsp_trace_v2_export_retained_calls":
		return operation.ExportRetainedCallsV2
	case "lsp_trace_v1_bounded_retained_analysis":
		return operation.BoundedRetainedAnalysis
	case "lsp_trace_v2_bounded_retained_analysis":
		return operation.BoundedRetainedAnalysisV2
	case "lsp_trace_v2_bounded_retained_metrics":
		return operation.BoundedRetainedMetricsV2
	case "lsp_trace_v2_bounded_retained_ranking":
		return operation.BoundedRetainedRankingV2
	case "lsp_trace_v1_bounded_retained_metrics":
		return operation.BoundedRetainedMetrics
	case "lsp_trace_v1_bounded_retained_ranking":
		return operation.BoundedRetainedRanking
	case "lsp_trace_v2_slice":
		return operation.Name("slice_v2")
	case "lsp_trace_v2_incoming":
		return operation.Name("incoming_v2")
	case "lsp_trace_v3_slice":
		return operation.Name("slice_v3")
	case "lsp_trace_v3_incoming":
		return operation.Name("incoming_v3")
	case "lsp_trace_v1_incoming":
		return operation.Name("incoming")
	case "lsp_trace_v1_slice":
		return operation.Name("slice")
	case mcpcontract.TraceTool:
		return operation.Name("trace")
	case mcpcontract.CensusTool:
		return operation.Census
	case mcpcontract.StructuralContextTool:
		return operation.Name("structural_context")
	case mcpcontract.StructuralContextSymbolTool:
		return operation.Name("structural_context_symbol")
	case mcpcontract.StructuralContextSymbolV2Tool:
		return operation.Name("structural_context_symbol_v2")
	case mcpcontract.StructuralContextV2Tool:
		return operation.Name("structural_context_v2")
	case mcpcontract.StructuralDeltaTool:
		return operation.Name("structural_delta")
	case mcpcontract.ContextChurnTool:
		return operation.Name("context_churn")
	case mcpcontract.ContextSymbolChurnTool:
		return operation.Name("context_symbol_churn")
	case mcpcontract.ContextSymbolChurnCaptureTool:
		return operation.Name("context_symbol_churn_capture")
	case mcpcontract.CustodyExecuteTool:
		return operation.CustodyExecute
	case mcpcontract.DeriveWorkspaceTool:
		return operation.Name("session_derive_workspace")
	case "lsp_session_v1_list":
		return operation.Name("session_list")
	case "lsp_session_v1_status":
		return operation.Name("session_status")
	case "lsp_session_v1_stop":
		return operation.Name("session_stop")
	case "lsp_session_v1_restart":
		return operation.Name("session_restart")
	default:
		return operation.Capabilities
	}
}
