package acquisition

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"

	"lsp-trace/internal/graph"
	"lsp-trace/internal/lsp"
)

// OperationDisposition describes this scheduling use, not a second native
// request. These internal types are not a public carrier or a restoration API.
type OperationDisposition string

const (
	OperationIssued  OperationDisposition = "ISSUED"
	OperationReused  OperationDisposition = "REUSED"
	OperationSpent   OperationDisposition = "SPENT"
	OperationRefused OperationDisposition = "REFUSED"
)

type OperationBinding struct {
	ExecutionID string
	UseID       string
	Disposition OperationDisposition
}

// OperationDependency points into an original successful operation, before
// graph sorting/merging. Ordinal is -1 for supply, otherwise a raw item/entry
// ordinal. It is an evidence link, NOT a live opaque-item handle.
type OperationDependency struct {
	ExecutionID string
	Method      string
	Ordinal     int
}

// ScheduledOperation separates use-local coordinates from native identity.
// Context.ID, Sequence, TargetID, NodeID, Direction and Depth are use metadata;
// an owner must NOT put root/batch identity into its native query key. The owner
// must bind its epoch, session/generation/encoding, exact params and dependencies
// and verify live source/opaque-item custody before reuse or dispatch.
type ScheduledOperation struct {
	Context                  AcquisitionContext
	Sequence                 int
	TargetID, NodeID, Method string
	Direction                Direction
	Depth                    int
	Params                   json.RawMessage
	Source                   *Supply
	Dependencies             []OperationDependency
	ItemCapability           any // live backend-owned capability; dependencies alone confer no authority
	Limits                   Limits
	Before                   Usage
}

// OperationValue is a closed method-specific result view. A pointer to an empty
// slice is a successful empty result; a nil pointer is an absent typed result.
// Locations retains the parsed ordinal-bearing result as well as native proof.
type OperationValue struct {
	ItemCapabilities []any // raw preparation/endpoint ordinal, never serialized authority
	Supply           *Supply
	Symbols          *[]lsp.DocumentSymbol
	Prepared         *[]lsp.CallHierarchyItem
	Incoming         *[]lsp.CallHierarchyIncomingCall
	Outgoing         *[]lsp.CallHierarchyOutgoingCall
	Locations        *DefinitionObservation
}

// OperationResult contains the fields the scheduler actually consumes. Only the
// legacy adapter supplies LegacyRecord, and it points to an actual appended
// native record. Reuse never fabricates one. EvidenceID is the execution link
// for the typed path, and the actual request ID for the legacy path.
// ContextStopCause distinguishes context termination from resource refusal.
// It records an observed context error, not a provider response or quota policy.
type ContextStopCause string

const (
	ContextCanceled ContextStopCause = "CONTEXT_CANCELED"
	ContextDeadline ContextStopCause = "CONTEXT_DEADLINE"
)

func ContextStop(err error) (string, ContextStopCause) {
	if errors.Is(err, context.Canceled) {
		return "CANCELED", ContextCanceled
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return "TIMED_OUT", ContextDeadline
	}
	return "", ""
}

type OperationResult struct {
	ContextStop                  ContextStopCause `json:",omitempty"`
	BoundaryFailure              bool             `json:",omitempty"` // local executor inability, never an observed provider response
	Binding                      OperationBinding
	Value                        OperationValue
	Outcome, Reason              string
	CaptureComplete              bool
	EvidenceBytes, ResponseBytes int
	LegacyRecord                 *RequestRecord
	NativeProof                  json.RawMessage
	TransportBytes               int64
	ResponseMessages             int
	Attempted                    *bool // nil preserves the controlled-boundary contract
}

func (r *OperationResult) EvidenceID() string {
	if r.LegacyRecord != nil {
		return r.LegacyRecord.ID
	}
	return r.Binding.ExecutionID
}

// NativeOperation is already reserved by the owner. Execute performs at most
// one native operation, supplies its evidence, and settles the reservation even
// on failure. Cancellation/identity/bounds preflight belongs to Reserve, before
// returning ISSUED. No acquisition Client callback is supplied to this API.
type NativeOperation interface {
	Execute(context.Context) OperationResult
}

type OperationAdmission struct {
	Binding   OperationBinding
	Completed *OperationResult
	Native    NativeOperation
}

// ExecutionBoundary is above legacy invocation/accounting. Reserve must join
// in-flight work, refuse spent/incompatible work without redispatch, or reserve
// a unique new execution before returning Native. It must return detached
// completed values. Production source validation and handle custody belong to
// the concrete workspace owner, not this scheduling interface.
type ExecutionBoundary interface {
	Reserve(context.Context, ScheduledOperation) (OperationAdmission, error)
}

// LocalOperationUse attributes a scheduler cache projection to existing native
// evidence. It is not admission authority and must never cause native dispatch.
// Owners authenticate ExecutionID against their own live epoch before recording.
type LocalOperationUse struct {
	Context                             AcquisitionContext
	TargetID, NodeID, Kind, ExecutionID string
	Direction                           Direction
	Depth                               int
}

type LocalUseBoundary interface {
	RecordLocalUse(context.Context, LocalOperationUse) (OperationBinding, error)
}

type LocalUseEvent struct {
	Use     LocalOperationUse
	Binding OperationBinding
}

type OperationEvent struct {
	Scheduled ScheduledOperation
	Result    OperationResult
}

// MixedExecutionResult deliberately has no Requests field and is not Result.
// Existing RequestID/BindingRequests fields in local scheduling projections
// refer to execution evidence IDs here, NOT V3 request records. Operations are
// boundary uses; LocalUses separately attributes intra-run cache projections
// when the boundary implements LocalUseBoundary. Neither is a native record.
// This is an intermediate in-memory result, not a validated retained carrier.
type MixedExecutionResult struct {
	Request                Request
	Policy, PathProjection string
	Targets                []TargetResult
	Graph                  graph.Result
	References             []ReferenceOccurrence
	Definitions            []graph.DefinitionOccurrence
	DefinitionGaps         []DefinitionGap
	Supplies               []Supply
	EdgeObservations       []EdgeObservation
	Omissions              []Omission
	Usage                  Usage
	AcquisitionComplete    bool
	Operations             []OperationEvent
	LocalUses              []LocalUseEvent
	SourceBoundaries       []SourceBoundaryEvent
}

// AcquireMixedScopeWithBoundary owns internal resolution grouping for one logical
// source scope. It preserves the same runner, caches, graph and target identities
// across groups; callers neither split targets nor manage batch cursors. Existing
// operation sizes are accounting only; malformed results and overflow still fail.
func AcquireMixedScopeWithBoundary(ctx context.Context, request Request, boundary ExecutionBoundary) (MixedExecutionResult, error) {
	if len(request.RequiredTargets) > 63 {
		request.folderGroupWidth = 64
	}
	return acquireMixedBoundary(ctx, request, boundary, true)
}

// AcquireMixedWithBoundary runs the SAME coordinator as AcquireMixed, with an
// explicit internal execution owner. It neither calls a legacy Client nor runs
// legacy V3 validation on invented request records. The future retained carrier
// must independently validate its execution ledger and replay these uses.
func AcquireMixedWithBoundary(parent context.Context, request Request, boundary ExecutionBoundary) (MixedExecutionResult, error) {
	return acquireMixedBoundary(parent, request, boundary, false)
}

func acquireMixedBoundary(parent context.Context, request Request, boundary ExecutionBoundary, logicalScope bool) (MixedExecutionResult, error) {
	if parent == nil || boundary == nil {
		return MixedExecutionResult{}, errors.New("context and execution boundary required")
	}
	if request.Mode != Slice {
		return MixedExecutionResult{}, errors.New("mixed execution boundary requires Slice")
	}
	request.frozenFolderOwner = false
	if err := validateRequestKind(request, request.folderGroupWidth != 0, logicalScope); err != nil {
		return MixedExecutionResult{}, err
	}
	ctx, cancel := acquisitionOperationContext(parent, request.Limits.Timeout)
	defer cancel()
	c := newRunner(ctx, nil, request)
	c.boundary = boundary
	c.accountingOnly = logicalScope
	c.result.Policy = MixedRelationPolicy
	err := c.runSchedule()
	if ctx.Err() != nil {
		c.result.AcquisitionComplete = false
		err = errors.Join(err, ctx.Err())
	}
	if c.boundaryErr != nil {
		err = errors.Join(err, c.boundaryErr)
	}
	r := c.result
	return MixedExecutionResult{Request: r.Request, Policy: r.Policy, PathProjection: r.PathProjection,
		Targets: r.Targets, Graph: r.Graph, References: r.References, Definitions: r.Definitions,
		DefinitionGaps: r.DefinitionGaps, Supplies: r.Supplies, EdgeObservations: r.EdgeObservations,
		Omissions: r.Omissions, Usage: r.Usage, AcquisitionComplete: r.AcquisitionComplete, Operations: c.operations, LocalUses: c.localUses, SourceBoundaries: c.sourceBoundaries}, err
}

func newRunner(ctx context.Context, client Client, request Request) *runner {
	if request.Limits.MaxRequests != nil {
		request.Limits.MaxRequests = new(*request.Limits.MaxRequests)
	}
	return &runner{ctx: ctx, client: client, result: Result{Request: request, Policy: Policy,
		PathProjection: "NATIVE_CALLS_CALLER_TO_CALLEE_UNIT_GROUP_HOPS_V1", AcquisitionComplete: true},
		items: map[string]lsp.CallHierarchyItem{}, nodes: map[string]graph.Node{},
		resolutions: map[string]Resolution{}, queries: map[string]queryResult{}}
}
func (c *runner) runSchedule() error {
	if err := c.acquireEvidence(); err != nil {
		return err
	}
	if err := c.connect(); err != nil {
		return err
	}
	c.result.finalizeRequestCompletion()
	return nil
}

func legacyOperationValue(method string, value any) OperationValue {
	var v OperationValue
	if value == nil {
		return v
	}
	switch method {
	case "source/prepareDocument":
		x := value.(Supply)
		v.Supply = &x
	case "textDocument/documentSymbol":
		x := value.([]lsp.DocumentSymbol)
		v.Symbols = &x
	case "textDocument/prepareCallHierarchy":
		x := value.([]lsp.CallHierarchyItem)
		v.Prepared = &x
	case "callHierarchy/incomingCalls":
		x := value.([]lsp.CallHierarchyIncomingCall)
		v.Incoming = &x
	case "callHierarchy/outgoingCalls":
		x := value.([]lsp.CallHierarchyOutgoingCall)
		v.Outgoing = &x
	case "textDocument/definition", "textDocument/references":
		x := value.(DefinitionObservation)
		v.Locations = &x
	}
	return v
}
func legacyOperationResult(method string, value any, record *RequestRecord) (OperationValue, *OperationResult) {
	v := legacyOperationValue(method, value)
	return v, &OperationResult{Value: v, Outcome: record.Outcome, Reason: record.Reason,
		CaptureComplete: record.CaptureComplete, EvidenceBytes: record.EvidenceBytes,
		ResponseBytes: len(record.Response), LegacyRecord: record}
}
func (v OperationValue) validFor(method string) bool {
	count := 0
	for _, present := range []bool{v.Supply != nil, v.Symbols != nil, v.Prepared != nil, v.Incoming != nil, v.Outgoing != nil, v.Locations != nil} {
		if present {
			count++
		}
	}
	if count != 1 {
		return false
	}
	switch method {
	case "source/prepareDocument":
		return v.Supply != nil
	case "textDocument/documentSymbol":
		return v.Symbols != nil
	case "textDocument/prepareCallHierarchy":
		return v.Prepared != nil
	case "callHierarchy/incomingCalls":
		return v.Incoming != nil
	case "callHierarchy/outgoingCalls":
		return v.Outgoing != nil
	case "textDocument/definition", "textDocument/references":
		return v.Locations != nil
	}
	return false
}

func (c *runner) invokeOperation(target, method, id string, params any, legacyCall func(context.Context) (any, error)) (OperationValue, *OperationResult) {
	if c.semantic != nil {
		return c.semantic.invoke(c, target, method, id, params)
	}
	if c.boundary == nil {
		if c.replay != nil {
			return c.replay.invokeOperation(c, target, method, id, params)
		}
		value, record := c.invoke(target, method, id, params, legacyCall)
		return legacyOperationResult(method, value, record)
	}
	op := ScheduledOperation{Context: c.result.Request.Context, Sequence: len(c.operations), TargetID: target, NodeID: id,
		Method: method, Direction: c.operationDirection, Depth: c.operationDepth, Limits: c.result.Request.Limits, Before: c.result.Usage}
	raw, err := json.Marshal(params)
	if err != nil {
		return c.boundaryFailure(op, err)
	}
	op.Params = raw
	var address struct {
		URI          string                     `json:"uri"`
		TextDocument lsp.TextDocumentIdentifier `json:"textDocument"`
		Item         *lsp.CallHierarchyItem     `json:"item"`
	}
	if err = json.Unmarshal(raw, &address); err != nil {
		return c.boundaryFailure(op, err)
	}
	uri := address.URI
	if address.TextDocument.URI != "" {
		uri = address.TextDocument.URI
	}
	if address.Item != nil {
		uri = address.Item.URI
	}
	// Supply establishes a source dependency; it does not consume its own prior
	// observation. Otherwise a refusal in one root changes later supply identity.
	if prior, ok := c.sourceBindings[uri]; ok && method != "source/prepareDocument" {
		source := prior.supply
		source.Observation = append(json.RawMessage(nil), source.Observation...)
		op.Source = &source
		op.Dependencies = append(op.Dependencies, OperationDependency{prior.record, "source/prepareDocument", -1})
	}
	if address.Item != nil {
		key, _ := json.Marshal(address.Item)
		if dep, ok := c.operationItems[string(key)]; ok {
			op.Dependencies = append(op.Dependencies, dep)
			op.ItemCapability = c.operationCapabilities[string(key)]
		}
	}
	if c.boundaryErr != nil {
		return c.boundaryFailure(op, c.boundaryErr)
	}
	ctx, cancel := acquisitionOperationContext(c.ctx, op.Limits.RequestTimeout)
	defer cancel()
	if err = ctx.Err(); err != nil {
		outcome, cause := ContextStop(err)
		r := OperationResult{Outcome: outcome, ContextStop: cause, Reason: err.Error(), Binding: OperationBinding{Disposition: OperationRefused}}
		c.operations = append(c.operations, OperationEvent{op, r})
		return r.Value, &r
	}
	if owner, ok := c.boundary.(SourceBoundaryOwner); ok {
		event, failure := owner.CheckSourceBoundary(ctx, op)
		if failure != nil {
			return c.boundaryFailure(op, failure)
		}
		if event != nil {
			c.sourceBoundaries = append(c.sourceBoundaries, *event)
			c.result.AcquisitionComplete = false
			result := boundaryResult(*event)
			return result.Value, result
		}
	}
	admission, err := c.boundary.Reserve(ctx, op)
	if err != nil {
		if outcome, cause := ContextStop(err); cause != "" {
			r := OperationResult{Outcome: outcome, ContextStop: cause, Reason: err.Error(), Binding: OperationBinding{Disposition: OperationRefused}}
			c.operations = append(c.operations, OperationEvent{op, r})
			return r.Value, &r
		}
		return c.boundaryFailure(op, err)
	}
	binding := admission.Binding
	if binding.UseID == "" || (binding.ExecutionID == "" && binding.Disposition != OperationRefused) {
		return c.boundaryFailure(op, errors.New("operation admission identity missing"))
	}
	var result OperationResult
	switch binding.Disposition {
	case OperationIssued:
		if admission.Native == nil || admission.Completed != nil {
			return c.boundaryFailure(op, errors.New("issued admission requires only native execution"))
		}
		// This is the sole typed-path native-attempt branch. Reservation already
		// exists. Completed reuse/spent uses cannot reach this branch.
		result = admission.Native.Execute(ctx)
		// Settle an issued operation even when observational counters cannot be
		// represented. Arithmetic integrity is not native admission policy.
		if (result.Attempted == nil || *result.Attempted) && (c.result.Usage.Requests == math.MaxInt || (method == "textDocument/prepareCallHierarchy" && c.result.Usage.PrepareProbes == math.MaxInt)) {
			return c.boundaryFailure(op, errors.New("operation counter overflow"))
		}
		if result.Attempted == nil || *result.Attempted {
			c.result.Usage.Requests++
			if method == "textDocument/prepareCallHierarchy" {
				c.result.Usage.PrepareProbes++
			}
		}
	case OperationReused, OperationSpent, OperationRefused:
		if admission.Native != nil || admission.Completed == nil {
			return c.boundaryFailure(op, errors.New("completed admission cannot contain native execution"))
		}
		result = *admission.Completed
	default:
		return c.boundaryFailure(op, errors.New("unknown operation disposition"))
	}
	result.Binding = binding
	if result.LegacyRecord != nil {
		return c.boundaryFailure(op, errors.New("typed operation cannot carry a legacy request record"))
	}
	if result.BoundaryFailure {
		return c.boundaryFailure(op, errors.New("provider result cannot claim local boundary failure"))
	}
	if result.TransportBytes < 0 || result.ResponseMessages < 0 || result.EvidenceBytes < 0 || result.ResponseBytes < 0 || result.EvidenceBytes < result.ResponseBytes || !c.accountingOnly && (result.TransportBytes > int64(op.Limits.MaxResponseBytes) || result.ResponseMessages > op.Limits.MaxMessages || result.EvidenceBytes > op.Limits.MaxEvidenceBytes || result.ResponseBytes > op.Limits.MaxResponseBytes) {
		return c.boundaryFailure(op, errors.New("operation capture outside declared bounds"))
	}
	if result.ContextStop != "" && !(result.Outcome == "CANCELED" && result.ContextStop == ContextCanceled || result.Outcome == "TIMED_OUT" && result.ContextStop == ContextDeadline) {
		return c.boundaryFailure(op, errors.New("context stop outcome mismatch"))
	}
	switch result.Outcome {
	case "CANCELED", "TIMED_OUT":
		if result.ContextStop == "" || result.Reason == "" || result.CaptureComplete || binding.Disposition == OperationReused {
			return c.boundaryFailure(op, errors.New("invalid context-stopped operation"))
		}
	case "SUCCESS":
		if (binding.Disposition != OperationIssued && binding.Disposition != OperationReused) || !result.CaptureComplete || result.Reason != "" || !result.Value.validFor(method) {
			return c.boundaryFailure(op, errors.New("invalid successful typed operation"))
		}
	case "FAILED", "UNSUPPORTED", "BUDGET_BLOCKED", "CAPTURE_FAILED", "CAPTURE_INCOMPLETE":
		if result.Reason == "" || binding.Disposition == OperationReused {
			return c.boundaryFailure(op, errors.New("invalid failed typed operation"))
		}
	default:
		return c.boundaryFailure(op, errors.New("unknown typed operation outcome"))
	}
	if binding.Disposition == OperationIssued {
		if c.result.Usage.EvidenceBytes > math.MaxInt-result.EvidenceBytes {
			return c.boundaryFailure(op, errors.New("evidence counter overflow"))
		}
		c.result.Usage.EvidenceBytes += result.EvidenceBytes
	}
	c.operations = append(c.operations, OperationEvent{op, result})
	if result.Outcome == "SUCCESS" {
		c.retainOperationItems(method, result)
	}
	return result.Value, &result
}

// recordLocalUses is deliberately separate from invokeOperation: a local hit
// has no native executor, response bytes, or attempt accounting. Absence of this
// optional hook preserves pre-integration boundaries; managed owners implement it.
func (c *runner) recordLocalUses(target, node, kind string, ids []string) error {
	owner, ok := c.boundary.(LocalUseBoundary)
	if !ok {
		return nil
	}
	for _, id := range ids {
		if id == "" {
			continue
		}
		u := LocalOperationUse{Context: c.result.Request.Context, TargetID: target, NodeID: node, Kind: kind, ExecutionID: id, Direction: c.operationDirection, Depth: c.operationDepth}
		binding, err := owner.RecordLocalUse(c.ctx, u)
		if err == nil && (binding.ExecutionID != id || binding.UseID == "" || (binding.Disposition != OperationReused && binding.Disposition != OperationSpent && binding.Disposition != OperationRefused)) {
			err = errors.New("invalid local-use binding")
		}
		if err != nil {
			if c.boundaryErr == nil {
				c.boundaryErr = err
			}
			return err
		}
		c.localUses = append(c.localUses, LocalUseEvent{u, binding})
		if binding.Disposition != OperationReused {
			err = errors.New("local-use projection refused by execution owner")
			if c.boundaryErr == nil {
				c.boundaryErr = err
			}
			return err
		}
	}
	return nil
}

func (c *runner) boundaryFailure(op ScheduledOperation, err error) (OperationValue, *OperationResult) {
	if c.boundaryErr == nil {
		c.boundaryErr = err
	}
	r := OperationResult{BoundaryFailure: true, Outcome: "FAILED", Reason: "EXECUTION_BOUNDARY: " + err.Error(), Binding: OperationBinding{Disposition: OperationRefused}}
	c.operations = append(c.operations, OperationEvent{op, r})
	return r.Value, &r
}
func (c *runner) retainOperationItems(method string, r OperationResult) {
	if c.operationItems == nil {
		c.operationItems = map[string]OperationDependency{}
		c.operationCapabilities = map[string]any{}
	}
	retain := func(item lsp.CallHierarchyItem, ordinal int) {
		key, err := json.Marshal(item)
		if err != nil {
			c.boundaryErr = fmt.Errorf("operation item: %w", err)
			return
		}
		// Preserve the first successful origin for an identical opaque item; do not
		// replace its dependency because another traversal happened to observe it.
		if _, ok := c.operationItems[string(key)]; !ok {
			c.operationItems[string(key)] = OperationDependency{r.EvidenceID(), method, ordinal}
			if ordinal < len(r.Value.ItemCapabilities) {
				c.operationCapabilities[string(key)] = r.Value.ItemCapabilities[ordinal]
			}
		}
	}
	switch method {
	case "textDocument/prepareCallHierarchy":
		for i, item := range *r.Value.Prepared {
			retain(item, i)
		}
	case "callHierarchy/incomingCalls":
		for i, call := range *r.Value.Incoming {
			retain(call.From, i)
		}
	case "callHierarchy/outgoingCalls":
		for i, call := range *r.Value.Outgoing {
			retain(call.To, i)
		}
	}
}
