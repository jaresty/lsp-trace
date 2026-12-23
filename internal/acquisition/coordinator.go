package acquisition

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"iter"
	"net/url"
	"path"
	"slices"
	"sort"
	"strings"
	"time"

	syntax "lsp-trace/internal/adr0011methodsyntax"
	"lsp-trace/internal/graph"
	"lsp-trace/internal/lsp"
	"lsp-trace/internal/retainedpath"
)

const Policy = "ROOTS_FIRST_ORDERED_RESOLUTION_SORTED_ADMISSION_ROUND_ROBIN_BFS_V1"
const MaxPrepareProbes = 65

var errCapture = errors.New("EVIDENCE_BYTES")

// ValidateRequest rejects malformed selectors before making any client calls.
// An absent request budget is observational only; an explicit zero blocks attempts.
func ValidateRequest(r Request) error {
	return validateRequest(r, false)
}

// WithFolderGroupsPrivate binds the width of one native partition, not a new grant.
func (r Request) WithFolderGroupsPrivate(width int) (Request, error) {
	if width < 1 || width > 64 {
		return Request{}, errors.New("invalid folder group width")
	}
	r.folderGroupWidth = width
	return r, r.ValidateFolderPrivate()
}

func (r Request) ValidateFolderPrivate() error { return validateRequest(r, r.folderGroupWidth != 0) }

// CheckFolderDeliveryPrivate prevents a partial multi-group acquisition from being
// transferred as the completed native partition. Single-group gap handling stays unchanged.
func (r Result) CheckFolderDeliveryPrivate() error {
	_, err := r.FolderDeliveryCheckPrivate()
	return err
}

// FolderExchangePrivate contains only a recognized method and rejection outcome.
type FolderExchangePrivate struct {
	PrepareDiagnostic
	ReferencesObservation ReferencesObservation `json:"references_observation,omitempty"`
	Method                string                `json:"method"`
	Outcome               string                `json:"outcome"`
}

func (x FolderExchangePrivate) Valid() bool {
	if x.ReferencesObservation != "" && (x.Method != "textDocument/references" || !x.ReferencesObservation.valid()) {
		return false
	}
	if d := x.RetainedRefusal; d != nil && (x.Method != "textDocument/documentSymbol" || x.Outcome != "FAILED" || x.Path != PrepareRetained || x.FailureStage != "exchange" || (d.Reason != RetainedSize && d.Reason != RetainedWorkReserve)) {
		return false
	}
	if x.PrepareDiagnostic != (PrepareDiagnostic{}) && (!observedFolderMethod(x.Method) || !x.PrepareDiagnostic.valid()) {
		return false
	}
	switch x.Method {
	case "source/prepareDocument", "textDocument/documentSymbol", "textDocument/prepareCallHierarchy", "callHierarchy/incomingCalls", "callHierarchy/outgoingCalls", "textDocument/definition", "textDocument/references":
	default:
		return false
	}
	switch x.Outcome {
	case "FAILED", "CAPTURE_FAILED", "CAPTURE_INCOMPLETE", "BUDGET_BLOCKED":
		return true
	}
	return false
}

type folderExchangeError struct {
	error
	exchange FolderExchangePrivate
}

func RejectedFolderExchangePrivate(err error) (FolderExchangePrivate, bool) {
	var e *folderExchangeError
	if errors.As(err, &e) && e.exchange.Valid() {
		return e.exchange, true
	}
	return FolderExchangePrivate{}, false
}

func (r Result) FolderDeliveryCheckPrivate() (string, error) {
	width := r.Request.folderGroupWidth
	if width == 0 || len(r.Request.RequiredTargets) < width {
		return "", nil
	}
	for i, t := range r.Targets {
		if t.Admission != Admitted {
			check := "target_not_admitted"
			if t.Resolution.Reason == "EVIDENCE_BYTES" {
				check = "target_evidence_bytes"
			} else if t.Resolution.Status == Missing || t.Resolution.Status == Ambiguous {
				check = "target_selection"
			}
			return check, fmt.Errorf("folder target %d (%s): %s/%s", i, t.Requested.ID, t.Resolution.Status, t.Admission)
		}
	}
	// Depth frontiers and unbound relations are legitimate retained evidence;
	// AcquisitionComplete is not a delivery-success predicate. Reject failed
	// exchanges without discarding an otherwise verified bounded graph.
	for _, call := range r.Requests {
		switch call.Outcome {
		case "FAILED", "CAPTURE_FAILED", "CAPTURE_INCOMPLETE", "BUDGET_BLOCKED":
			check := "exchange_outcome"
			if call.Reason == "EVIDENCE_BYTES" {
				check = "exchange_evidence_bytes"
			}
			return check, &folderExchangeError{fmt.Errorf("folder exchange %s (%s): %s", call.ID, call.Method, call.Outcome), FolderExchangePrivate{Method: call.Method, Outcome: call.Outcome, ReferencesObservation: call.ReferencesObservation, PrepareDiagnostic: call.PrepareDiagnostic}}
		}
	}
	return "", nil
}

func validateRequest(r Request, grouped bool) error {
	return validateRequestKind(r, grouped, false)
}

// logicalScope removes only the legacy grouped target/node quota. The typed
// executor owns the full target set and accounts nodes without budget admission.
func validateRequestKind(r Request, grouped, logicalScope bool) error {
	if r.CompletionPolicy != "" && (r.CompletionPolicy != RequestScopeV1 || r.Mode != Slice || r.RootTraversalPolicy != IndependentRootsV1 || grouped || logicalScope || r.frozenQueryPrivate()) {
		return errors.New("unsupported completion policy")
	}
	if r.RootTraversalPolicy != "" && (r.RootTraversalPolicy != IndependentRootsV1 || r.Mode != Slice) {
		return errors.New("unsupported root traversal policy")
	}
	if r.SelfResolutionPolicy != "" && (r.SelfResolutionPolicy != IdentityOnlySelfResolutionV2 || r.Mode != Slice) {
		return errors.New("unsupported self-resolution policy")
	}
	if r.Mode != Slice && r.Mode != Incoming {
		return errors.New("mode must be SLICE or INCOMING")
	}
	if r.Context.ID == "" || r.Context.SessionID == "" || r.Context.Generation == 0 {
		return errors.New("exact declared acquisition context required")
	}
	switch r.Context.PositionEncoding {
	case "utf-8", "utf-16", "utf-32":
	default:
		return errors.New("unsupported position encoding")
	}
	l := r.Limits
	if l.MaxNodes < 0 || l.MaxEvidenceBytes < 0 || l.MaxPathWork < 0 || l.MaxResponseBytes < 0 || l.MaxMessages < 0 || l.Timeout < 0 || l.RequestTimeout < 0 || l.MaxRequests != nil && *l.MaxRequests < 0 {
		return errors.New("negative acquisition accounting or timeout")
	}
	if !logicalScope && (l.MaxNodes < 0 || l.MaxNodes > 10000 || (l.MaxRequests != nil && *l.MaxRequests < 0) || l.MaxEvidenceBytes < 0 || l.MaxEvidenceBytes > 64<<20 || l.MaxPathWork < 0 || l.MaxPathWork > 100000000 || l.Timeout < 0 || l.RequestTimeout < 0 || l.MaxResponseBytes < 1 || l.MaxResponseBytes > 16<<20 || l.MaxMessages < 1 || l.MaxMessages > 4096) {
		return errors.New("invalid acquisition limits")
	}
	if r.Root.ID != "root" {
		return errors.New("primary ID must be root")
	}
	if grouped && (r.Mode != Slice || r.folderGroupWidth < 1 || r.folderGroupWidth > 64 || !logicalScope && len(r.RequiredTargets) >= r.Limits.MaxNodes) {
		return errors.New("invalid grouped folder partition")
	}
	if !grouped && len(r.RequiredTargets) > 63 {
		return errors.New("at most 64 total targets")
	}
	seen := map[string]bool{}
	for _, t := range append([]Target{r.Root}, r.RequiredTargets...) {
		if strings.TrimSpace(t.ID) == "" || seen[t.ID] {
			return errors.New("target IDs must be unique and nonempty")
		}
		seen[t.ID] = true
		p := t.Locator
		if !canonicalURI(p.URI) {
			return fmt.Errorf("noncanonical absolute URI %q", p.URI)
		}
		if (p.Line == nil) != (p.Character == nil) || (p.Line != nil) == (p.Symbol != "") {
			return errors.New("exclusive symbol or complete zero-based position required")
		}
		if t.DownDepth < 0 || t.UpDepth < 0 || !logicalScope && (t.DownDepth > 64 || t.UpDepth > 64) {
			return errors.New("depth must be between zero and 64")
		}
	}
	return r.validateFrozenQueryPrivate()
}
func canonicalURI(raw string) bool {
	u, e := url.Parse(raw)
	if e != nil || !u.IsAbs() || u.Fragment != "" || u.RawQuery != "" || u.Opaque != "" {
		return false
	}
	u.Scheme = strings.ToLower(u.Scheme)
	u.Host = strings.ToLower(u.Host)
	if !strings.HasPrefix(u.Path, "/") {
		return false
	}
	u.Path = path.Clean(u.Path)
	u.RawPath = ""
	return u.String() == raw
}

type retainedSupply struct {
	supply Supply
	record string
}
type runner struct {
	semantic              *semanticReplay
	recording             *interruptionRecording
	accountingOnly        bool
	sourceBoundaries      []SourceBoundaryEvent
	boundary              ExecutionBoundary
	boundaryErr           error
	operations            []OperationEvent
	localUses             []LocalUseEvent
	operationItems        map[string]OperationDependency
	operationCapabilities map[string]any
	operationDirection    Direction
	operationDepth        int
	sourceBindings        map[string]retainedSupply
	definitionProbe       DefinitionProbePrivate
	ctx                   context.Context
	client                Client
	result                Result
	items                 map[string]lsp.CallHierarchyItem
	nodes                 map[string]graph.Node
	resolutions           map[string]Resolution
	queries               map[string]queryResult
	members               []map[string]bool
	relations             []map[string]bool
	replay                *recordReplay // offline validation only; never invokes a client
}
type neighbor struct {
	item lsp.CallHierarchyItem
	edge graph.Edge
}
type queryResult struct {
	completionCandidates *CallCandidates
	completionCauses     []string
	identityOnlyTerminal bool
	executionIDs         []string // typed local projection provenance, never legacy records
	methods              []MethodOutcome
	status               ExpansionStatus
	reason, requestID    string
	neighbors            []neighbor
}

// Acquire performs all resolution and seed admission before any neighborhood
// traversal, then evaluates paths only on the final admitted graph. Provider
// failures are result data; malformed requests and internal invariant failures
// are errors. It neither calls legacy traversals nor registers public operations.
func Acquire(parent context.Context, client Client, request Request) (Result, error) {
	return acquire(parent, client, request, nil)
}

// DefinitionProbePrivate returns the canonical source-bound exchange, not an admitted target.
type definitionSupplyKey struct{}
type definitionPrepareKey struct{}
type scheduledSupplyKey struct{}
type scheduledSymbolSourceKey struct{}

// ScheduledSymbolSource returns the source selected for this symbol resolution.
// Its contents alone do not authenticate a retained symbol or confer ownership.
func ScheduledSymbolSource(ctx context.Context) (Supply, bool) {
	s, ok := ctx.Value(scheduledSymbolSourceKey{}).(Supply)
	return s, ok
}

// ScheduledSupplyID identifies the original supplier invocation, not the later wire invocation.
func ScheduledSupplyID(ctx context.Context) string {
	id, _ := ctx.Value(scheduledSupplyKey{}).(string)
	return id
}

func DefinitionPrepareSource(ctx context.Context) (Supply, bool) {
	s, ok := ctx.Value(definitionPrepareKey{}).(Supply)
	return s, ok
}

func DefinitionSupplyBudget(ctx context.Context) (int, bool) {
	if ctx.Value(definitionSupplyKey{}) != true {
		return 0, false
	}
	s, ok := ctx.Value(callScopeKey{}).(callScope)
	if !ok {
		return 0, true
	}
	return s.limits.MaxResponseBytes, true
}

type DefinitionObservation struct {
	Pair      []byte
	Locations syntax.Result `json:"-"`
}

// MixedLocationProbe observes a scheduled D/R query against retained source supply.
// A returned location is evidence, not source-supply or query authority.
type MixedLocationProbe func(context.Context, AcquisitionContext, Supply, string, lsp.Position, int, int) (DefinitionObservation, error)

// DefinitionProbePrivate preserves the private qualification API.
type DefinitionProbePrivate = MixedLocationProbe

// AcquireMixed is the public mixed Slice acquisition entry. It uses the same
// deterministic scheduler and policies as private qualification; publication
// requires a complete mixed carrier and remains the engine's responsibility.
func AcquireMixed(parent context.Context, client Client, request Request, probe MixedLocationProbe) (Result, error) {
	request.frozenFolderOwner = false
	return acquireMixedPrivate(parent, client, request, probe)
}

// AcquireDefinitionProbePrivate is the raw private qualification entry; it does
// not itself qualify an output carrier or authorize public publication.
func AcquireDefinitionProbePrivate(parent context.Context, client Client, request Request, probe DefinitionProbePrivate) (Result, error) {
	request.frozenFolderOwner = false
	return acquireMixedPrivate(parent, client, request, probe)
}

func acquireMixedPrivate(parent context.Context, client Client, request Request, probe DefinitionProbePrivate) (Result, error) {
	if probe == nil || request.Mode != Slice {
		return Result{}, errors.New("definition probe requires Slice")
	}
	return acquire(parent, client, request, probe)
}

// AcquireFrozenFolderPrivate is for the authenticated frozen census owner only.
// The declaration and grouping are restrictions, not authority on their own.
func AcquireFrozenFolderPrivate(ctx context.Context, client Client, request Request, probe DefinitionProbePrivate) (Result, error) {
	request.frozenFolderOwner = request.folderGroupWidth != 0 && request.frozenQueryDeclarationPrivateV2 != nil
	return acquireMixedPrivate(ctx, client, request, probe)
}

func (r Result) scopedFolderProbes() bool {
	return r.Policy == definitionProbePolicy && r.Request.frozenFolderOwner && r.Request.folderGroupWidth != 0 && r.Request.frozenQueryDeclarationPrivateV2 != nil
}

func (r Result) globalPrepareLimitReached() bool {
	return !r.scopedFolderProbes() && r.Usage.PrepareProbes >= MaxPrepareProbes
}

// Semantic replay has restrict-only scheduling policy, not live folder-owner
// authority. Use the same policy for operation admission and final resolution.
func (c *runner) globalPrepareLimitReached() bool {
	if c.semantic != nil {
		return !c.semantic.ledger.Intent.ScopedPrepare && c.result.Usage.PrepareProbes >= MaxPrepareProbes
	}
	return c.result.globalPrepareLimitReached()
}

const MixedRelationPolicy = "SLICE_MIXED_RELATION_LAYERS_V1"
const definitionProbePolicy = MixedRelationPolicy

// Zero is absent timing metadata for caller-owned operations. Existing explicit
// query timeouts are not converted into inventory ownership permission.
func acquisitionOperationContext(parent context.Context, timeout time.Duration) (context.Context, context.CancelFunc) {
	if timeout == 0 {
		return context.WithCancel(parent)
	}
	return context.WithTimeout(parent, timeout)
}

func acquire(parent context.Context, client Client, request Request, probe DefinitionProbePrivate) (Result, error) {
	return acquireRecorded(parent, client, request, probe, nil)
}
func acquireRecorded(parent context.Context, client Client, request Request, probe DefinitionProbePrivate, recording *interruptionRecording) (Result, error) {
	if request.SelfResolutionPolicy != "" && probe == nil {
		return Result{}, errors.New("self-resolution policy requires mixed acquisition")
	}
	if parent == nil || client == nil {
		return Result{}, errors.New("context and client required")
	}
	if err := validateRequest(request, probe != nil && request.folderGroupWidth != 0); err != nil {
		return Result{}, err
	}
	ctx, cancel := acquisitionOperationContext(parent, request.Limits.Timeout)
	defer cancel()
	c := newRunner(ctx, client, request)
	c.recording = recording
	if probe != nil {
		c.definitionProbe = probe
		c.result.Policy = definitionProbePolicy
	}
	if err := c.runSchedule(); err != nil {
		return Result{}, err
	}
	if probe != nil {
		owner, _ := c.ctx.Value(symbolOwnerKey{}).(SymbolOriginal)
		if err := validateResultForPolicyWithOwner(c.result, definitionProbePolicy, owner); err != nil {
			return Result{}, err
		}
		return c.result, nil
	}
	if err := ValidateResult(c.result); err != nil {
		return Result{}, fmt.Errorf("coordinator invariant: %w", err)
	}
	return c.result, nil
}

// Shared event interpreter: live acquisition invokes a client; validation
// consumes retained normalized request records at the same operation boundary.
// Neither this method nor the record interpreter calls Acquire/ValidateResult.
func (r Request) resolutionGroups(targets []TargetResult) iter.Seq[[]TargetResult] {
	width := r.folderGroupWidth
	if width == 0 {
		width = len(targets)
	}
	return slices.Chunk(targets, width)
}

func (c *runner) acquireEvidence() error {
	request := c.result.Request
	targets := append([]Target{request.Root}, request.RequiredTargets...)
	for _, t := range targets {
		c.result.Targets = append(c.result.Targets, TargetResult{Requested: t, Admission: NotApplicable, Outgoing: DirectionResult{Status: ExpansionNotApplicable}, Incoming: DirectionResult{Status: ExpansionNotApplicable}, Connection: Connection{Status: "NOT_EVALUABLE", Direction: "CALLER_TO_CALLEE", Reason: "endpoint unresolved or not admitted", Path: emptyPath()}})
		c.members = append(c.members, map[string]bool{})
		c.relations = append(c.relations, map[string]bool{})
	}
	for group := range request.resolutionGroups(c.result.Targets) {
		for i := range group {
			group[i].Resolution = c.resolve(group[i].Requested)
		}
	}
	// Root first; subsequent unique identities in stable lexical order. Aliases
	// consume no extra node slots but retain distinct requested rows.
	order := make([]int, 0, len(targets))
	order = append(order, 0)
	rest := make([]int, 0, len(targets)-1)
	for i := 1; i < len(targets); i++ {
		rest = append(rest, i)
	}
	sort.SliceStable(rest, func(i, j int) bool {
		a, b := c.result.Targets[rest[i]], c.result.Targets[rest[j]]
		return resolutionID(a.Resolution) < resolutionID(b.Resolution)
	})
	order = append(order, rest...)
	for _, i := range order {
		t := &c.result.Targets[i]
		if t.Resolution.Status != Resolved {
			c.result.AcquisitionComplete = false
			continue
		}
		if c.admit(*t.Resolution.Prepared) {
			t.Admission = Admitted
			c.members[i][t.Resolution.Identity.ID] = true
		} else {
			t.Admission = AdmissionBlocked
			c.result.AcquisitionComplete = false
		}
	}
	if request.TopmostSiblings {
		c.expandTopmostSiblings()
	}
	if request.Mode == Slice {
		c.traverse(Outgoing)
	}
	c.traverse(IncomingDirection)
	return c.finishGraph()
}
func resolutionID(r Resolution) string {
	if r.Identity == nil {
		return ""
	}
	return r.Identity.ID
}
func emptyPath() retainedpath.Path {
	return retainedpath.Path{Nodes: []string{}, GroupIDs: []string{}, OccurrenceIDs: [][]string{}}
}
func cloneItem(i lsp.CallHierarchyItem) lsp.CallHierarchyItem {
	i.Data = append(json.RawMessage(nil), i.Data...)
	i.Tags = append([]int(nil), i.Tags...)
	return i
}

func node(i lsp.CallHierarchyItem) graph.Node {
	return graph.NewNode(graph.Item{Name: i.Name, Kind: i.Kind, Detail: i.Detail, URI: i.URI, Range: toRange(i.Range), SelectionRange: toRange(i.SelectionRange), Data: append(json.RawMessage(nil), i.Data...)})
}
func toRange(r lsp.Range) graph.Range {
	return graph.Range{Start: graph.Position{Line: r.Start.Line, Character: r.Start.Character}, End: graph.Position{Line: r.End.Line, Character: r.End.Character}}
}
func less(a, b lsp.Position) bool {
	return a.Line < b.Line || (a.Line == b.Line && a.Character < b.Character)
}
func contains(r lsp.Range, p lsp.Position) bool {
	return !less(p, r.Start) && (less(p, r.End) || r.Start == r.End && p == r.Start)
}
func (c *runner) admit(i lsp.CallHierarchyItem) bool {
	n := node(i)
	if _, ok := c.nodes[n.ID]; ok {
		return true
	}
	if c.boundary == nil && len(c.nodes) >= c.result.Request.Limits.MaxNodes {
		return false
	}
	c.nodes[n.ID] = n
	c.items[n.ID] = cloneItem(i)
	c.result.Usage.Nodes = len(c.nodes)
	return true
}

// boundedJSON retains at most limit bytes even when a client returns too much.
// It does not claim raw transport byte accounting: the budget covers canonical
// request parameters and normalized response/error evidence (see package doc).
type cappedBuffer struct {
	bytes.Buffer
	left int
}

func (w *cappedBuffer) Write(p []byte) (int, error) {
	if len(p) > w.left {
		n := w.left
		w.Buffer.Write(p[:n])
		w.left = 0
		return n, errCapture
	}
	n, _ := w.Buffer.Write(p)
	w.left -= n
	return n, nil
}
func boundedJSON(v any, limit int) (json.RawMessage, int, error) {
	w := &cappedBuffer{left: limit}
	e := json.NewEncoder(w).Encode(v)
	if e != nil {
		return nil, w.Len(), e
	}
	return append(json.RawMessage(nil), bytes.TrimSuffix(w.Bytes(), []byte("\n"))...), w.Len(), nil
}

// invoke is the unchanged legacy accounting/exchange backend. Scheduler callers
// use invokeOperation; only that adapter and legacy-specific tests call invoke.
func (c *runner) invoke(target, method, id string, params any, call func(context.Context) (any, error)) (any, *RequestRecord) {
	if c.replay != nil {
		return c.replay.invoke(c, target, method, id, params)
	}
	rec := RequestRecord{ID: fmt.Sprintf("request-%06d", len(c.result.Requests)+1), TargetID: target, Method: method, NodeID: id, Context: c.result.Request.Context, Before: c.result.Usage, Outcome: "BUDGET_BLOCKED"}
	l := c.result.Request.Limits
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
	if blocked == "" {
		raw, n, e := boundedJSON(params, l.MaxEvidenceBytes-c.result.Usage.EvidenceBytes)
		c.result.Usage.EvidenceBytes += n
		if e != nil {
			blocked = "EVIDENCE_BYTES"
		} else {
			rec.Params = raw
			if c.result.Usage.EvidenceBytes >= l.MaxEvidenceBytes {
				blocked = "EVIDENCE_BYTES"
			}
		}
	}
	var value any
	refs := ReferencesUnknown
	if blocked != "" {
		refs = ReferencesLocal
		rec.Reason = blocked
	} else {
		rec.Attempted = true
		c.result.Usage.Requests++
		if method == "textDocument/prepareCallHierarchy" {
			c.result.Usage.PrepareProbes++
		}
		ctx, cancel := acquisitionOperationContext(c.ctx, l.RequestTimeout)
		wireLimits := l
		var offer *SymbolOffer
		if method == "textDocument/documentSymbol" && c.result.Request.frozenFolderOwner && ctx.Value(symbolOwnerKey{}) != nil {
			offer = &SymbolOffer{RequestID: rec.ID, TargetID: target, OriginalLimit: l.MaxResponseBytes}
			ctx = context.WithValue(ctx, symbolOfferKey{}, offer)
		}
		if left := l.MaxEvidenceBytes - c.result.Usage.EvidenceBytes; left < wireLimits.MaxResponseBytes {
			wireLimits.MaxResponseBytes = left
		}
		ctx = context.WithValue(ctx, callScopeKey{}, callScope{context: c.result.Request.Context, limits: wireLimits})
		var err error
		if method == "source/prepareDocument" {
			ctx = context.WithValue(ctx, scheduledSupplyKey{}, rec.ID)
		}
		if method == "textDocument/references" {
			ctx = context.WithValue(ctx, referencesObservationKey{}, &refs)
		}
		value, err = call(ctx)
		if err == nil {
			err = ctx.Err()
		}
		cancel()
		rec.Outcome = "SUCCESS"
		capture := value
		if err != nil {
			rec.Outcome = "FAILED"
			rec.Reason = err.Error()
			var failure prepareFailure
			if errors.As(err, &failure) && failure.method == rec.Method {
				rec.PrepareDiagnostic = failure.PrepareDiagnostic
			}
			if strings.Contains(rec.Reason, "-32601") {
				rec.Outcome = "UNSUPPORTED"
			}
			capture = struct {
				Error string `json:"error"`
			}{rec.Reason}
		}
		left := l.MaxEvidenceBytes - c.result.Usage.EvidenceBytes
		if left > l.MaxResponseBytes {
			left = l.MaxResponseBytes
		}
		if err == nil && offer != nil && offer.Token != "" {
			capture = offer.Token
		}
		raw, n, e := boundedJSON(capture, left)
		c.result.Usage.EvidenceBytes += n
		if e != nil {
			rec.Outcome = "CAPTURE_INCOMPLETE"
			rec.Reason = "EVIDENCE_BYTES"
			if !errors.Is(e, errCapture) {
				rec.Outcome = "CAPTURE_FAILED"
				rec.Reason = "MALFORMED_EVIDENCE: " + e.Error()
			}
			value = nil
		} else {
			rec.Response = raw
			rec.CaptureComplete = true
		}
		if err != nil {
			value = nil
		}
	}
	if method == "textDocument/references" && rec.Outcome != "SUCCESS" {
		rec.ReferencesObservation = refs
	}
	rec.EvidenceBytes = c.result.Usage.EvidenceBytes - rec.Before.EvidenceBytes
	c.result.Requests = append(c.result.Requests, rec)
	if c.recording != nil && rec.Outcome == "BUDGET_BLOCKED" && cancellationReason(rec.Reason) {
		c.recording.acquisitionStopped = true
	}
	return value, &c.result.Requests[len(c.result.Requests)-1]
}
func recordResolution(rec *OperationResult) Resolution {
	status := ResolutionFailed
	if rec.Outcome == "BUDGET_BLOCKED" || rec.Outcome == "CAPTURE_INCOMPLETE" {
		status = ResolutionBlocked
	}
	if rec.Outcome == "UNSUPPORTED" {
		status = ResolutionUnsupported
	}
	return Resolution{Status: status, Reason: rec.Reason}
}
func (c *runner) retainSupply(s Supply, id string) {
	c.result.Supplies = append(c.result.Supplies, s)
	if s.observationPresent() {
		if c.sourceBindings == nil {
			c.sourceBindings = make(map[string]retainedSupply)
		}
		c.sourceBindings[s.URI] = retainedSupply{s, id}
	}
}
func (c *runner) resolve(t Target) Resolution {
	raw, _ := json.Marshal(t.Locator)
	key := string(raw)
	if t.definitionLocation {
		key = "definition:" + key
	}
	if t.referenceSelection != nil {
		encoded, _ := json.Marshal(t.referenceSelection)
		key = "reference:" + string(encoded) + key
	}
	var binding Supply
	var supplyID string
	if r, ok := c.resolutions[key]; ok {
		if err := c.recordLocalUses(t.ID, resolutionID(r), "resolution", r.RequestIDs); err != nil {
			return Resolution{Status: ResolutionFailed, Reason: err.Error(), RequestIDs: r.RequestIDs}
		}
		return r
	}
	r := Resolution{Status: Missing, RequestIDs: []string{}}
	defer func() { c.resolutions[key] = r }()
	add := func(rec *OperationResult) { r.RequestIDs = append(r.RequestIDs, rec.EvidenceID()) }
	failure := func(rec *OperationResult) { ids := r.RequestIDs; r = recordResolution(rec); r.RequestIDs = ids }
	if prior, ok := c.sourceBindings[t.Locator.URI]; t.definitionLocation && ok {
		binding, supplyID = prior.supply, prior.record
		r.RequestIDs = append(r.RequestIDs, prior.record)
		if err := c.recordLocalUses(t.ID, "", "supply", []string{prior.record}); err != nil {
			r.Status, r.Reason = ResolutionFailed, err.Error()
			return r
		}
	} else if supplier, ok := c.client.(DocumentSupplier); ok || c.boundary != nil {
		v, rec := c.invokeOperation(t.ID, "source/prepareDocument", "", t.Locator, func(ctx context.Context) (any, error) {
			if t.definitionLocation {
				ctx = context.WithValue(ctx, definitionSupplyKey{}, true)
			}
			return supplier.PrepareDocument(ctx, c.result.Request.Context, t.Locator)
		})
		add(rec)
		if rec.Outcome != "SUCCESS" {
			failure(rec)
			return r
		}
		supply := *v.Supply
		binding, supplyID = supply, rec.EvidenceID()
		if supply.URI != t.Locator.URI {
			r.Status = ResolutionFailed
			r.Reason = "SUPPLY_URI_MISMATCH"
			return r
		}
		c.retainSupply(supply, rec.EvidenceID())
	}
	var symbol *lsp.DocumentSymbol
	position := lsp.Position{}
	if t.Locator.Symbol != "" || t.referenceSelection != nil {
		params := lsp.DocumentSymbolParams{TextDocument: lsp.TextDocumentIdentifier{URI: t.Locator.URI}}
		v, rec := c.invokeOperation(t.ID, "textDocument/documentSymbol", "", params, func(ctx context.Context) (any, error) {
			if supplyID != "" {
				ctx = context.WithValue(ctx, scheduledSymbolSourceKey{}, binding)
			}
			return c.client.DocumentSymbols(context.WithValue(ctx, scheduledSupplyKey{}, supplyID), params)
		})
		add(rec)
		if rec.Outcome != "SUCCESS" {
			failure(rec)
			return r
		}
		// Iterative forest scan, bounded by the captured response; no recursive DFS.
		stack := append([]lsp.DocumentSymbol(nil), (*v.Symbols)...)
		matches := []lsp.DocumentSymbol{}
		for len(stack) > 0 {
			s := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			if (t.referenceSelection == nil && s.Name == t.Locator.Symbol) || (t.referenceSelection != nil && !s.Flat && s.SelectionRange == *t.referenceSelection) {
				matches = append(matches, s)
			}
			stack = append(stack, s.Children...)
		}
		if len(matches) == 0 {
			r.Reason = "DOCUMENT_SYMBOL_ABSENT"
			return r
		}
		if len(matches) > 1 {
			r.Status = Ambiguous
			r.Reason = "DOCUMENT_SYMBOL_AMBIGUOUS"
			return r
		}
		symbol = &matches[0]
		if graph.ValidateItem(node(lsp.CallHierarchyItem{Name: symbol.Name, URI: t.Locator.URI, Range: symbol.Range, SelectionRange: symbol.SelectionRange}).Item) != nil {
			r.Status = ResolutionFailed
			r.Reason = "DOCUMENT_SYMBOL_MALFORMED_RANGE"
			return r
		}
		position = symbol.SelectionRange.Start
	} else {
		position = lsp.Position{Line: *t.Locator.Line, Character: *t.Locator.Character}
	}
	localAttempts := 0
	for delta := uint32(0); delta < MaxPrepareProbes; delta++ {
		if delta > 0 {
			if symbol == nil || t.referenceSelection != nil || position.Character == ^uint32(0) {
				break
			}
			position.Character++
		}
		if symbol != nil && !contains(symbol.Range, position) {
			break
		}
		localAttempts++
		params := lsp.PrepareCallHierarchyParams{TextDocument: lsp.TextDocumentIdentifier{URI: t.Locator.URI}, Position: position}
		v, rec := c.invokeOperation(t.ID, "textDocument/prepareCallHierarchy", "", params, func(ctx context.Context) (any, error) {
			if t.definitionLocation {
				ctx = context.WithValue(ctx, scheduledSupplyKey{}, c.sourceBindings[t.Locator.URI].record)
				ctx = context.WithValue(ctx, definitionPrepareKey{}, binding)
			}
			return c.client.PrepareCallHierarchy(ctx, params)
		})
		add(rec)
		if rec.Outcome != "SUCCESS" {
			// A known identifier-miss is still an attempted failed request, not empty.
			if rec.CaptureComplete && strings.Contains(rec.Reason, "json-rpc error 0: identifier not found") && symbol != nil {
				continue
			}
			failure(rec)
			return r
		}
		items := *v.Prepared
		valid := map[string]lsp.CallHierarchyItem{}
		for _, i := range items {
			n := node(i)
			if graph.ValidateItem(n.Item) != nil || i.Kind < 1 || i.Kind > 26 || !canonicalURI(i.URI) || i.URI != t.Locator.URI || !contains(i.Range, position) {
				r.Status = ResolutionFailed
				r.Reason = "PREPARED_IDENTITY_MISMATCH"
				return r
			}
			if symbol != nil && (i.Name != symbol.Name || i.Kind != symbol.Kind || (!symbol.Flat && i.SelectionRange != symbol.SelectionRange) || !graph.RangeContains(toRange(symbol.Range), toRange(i.Range))) {
				r.Status = ResolutionFailed
				r.Reason = "PREPARED_SYMBOL_MISMATCH"
				return r
			}
			if _, ok := valid[n.ID]; !ok {
				valid[n.ID] = i
			}
		}
		if len(valid) > 1 {
			r.Status = Ambiguous
			r.Reason = "MULTIPLE_PREPARED_IDENTITIES"
			return r
		}
		for _, i := range valid {
			n := node(i)
			r.Status = Resolved
			r.Identity = &n
			prepared := cloneItem(i)
			r.Prepared = &prepared
			p := position
			r.Position = &p
			return r
		}
		if symbol == nil {
			break
		}
	}
	r.Reason = "PREPARE_RETURNED_NO_ITEM"
	if symbol != nil && (c.globalPrepareLimitReached() || (t.referenceSelection == nil && localAttempts == MaxPrepareProbes)) && position.Character < ^uint32(0) && contains(symbol.Range, lsp.Position{Line: position.Line, Character: position.Character + 1}) {
		r.Status = ResolutionBlocked
		r.Reason = "MAX_PREPARE_PROBES"
	}
	return r
}

func flattenSymbols(symbols []lsp.DocumentSymbol) []lsp.DocumentSymbol {
	out := []lsp.DocumentSymbol{}
	stack := append([]lsp.DocumentSymbol(nil), symbols...)
	for len(stack) > 0 {
		s := stack[0]
		stack = stack[1:]
		out = append(out, s)
		stack = append(stack, s.Children...)
	}
	return out
}

func callableSymbolKind(kind int) bool { return kind == 6 || kind == 9 || kind == 12 }

func compatibleCallableKinds(a, b int) bool { return callableSymbolKind(a) && callableSymbolKind(b) }

func sameDocumentSymbol(a, b lsp.DocumentSymbol) bool {
	return a.Name == b.Name && a.Kind == b.Kind && a.Range == b.Range && a.SelectionRange == b.SelectionRange
}

func nearestStrictContainer(symbols []lsp.DocumentSymbol, child lsp.DocumentSymbol) (*lsp.DocumentSymbol, bool) {
	containers := []lsp.DocumentSymbol{}
	for _, symbol := range symbols {
		if symbol.Range != child.Range && graph.RangeContains(toRange(symbol.Range), toRange(child.Range)) {
			containers = append(containers, symbol)
		}
	}
	nearest := []lsp.DocumentSymbol{}
	for i, candidate := range containers {
		containsNarrower := false
		for j, other := range containers {
			if i != j && candidate.Range != other.Range && graph.RangeContains(toRange(candidate.Range), toRange(other.Range)) {
				containsNarrower = true
				break
			}
		}
		if !containsNarrower {
			nearest = append(nearest, candidate)
		}
	}
	if len(nearest) != 1 {
		return nil, false
	}
	return &nearest[0], true
}

func childlessTopmostSiblings(seed lsp.CallHierarchyItem, symbols []lsp.DocumentSymbol) ([]lsp.DocumentSymbol, bool) {
	seedDeclarations := []lsp.DocumentSymbol{}
	for _, symbol := range symbols {
		if !callableSymbolKind(symbol.Kind) {
			continue
		}
		if symbol.Flat {
			if compatibleCallableKinds(symbol.Kind, seed.Kind) && graph.RangeContains(toRange(symbol.Range), toRange(seed.SelectionRange)) {
				seedDeclarations = append(seedDeclarations, symbol)
			}
		} else if symbol.Kind == seed.Kind && symbol.SelectionRange == seed.SelectionRange && graph.RangeContains(toRange(symbol.Range), toRange(seed.Range)) {
			seedDeclarations = append(seedDeclarations, symbol)
		}
	}
	if len(seedDeclarations) != 1 {
		return nil, false
	}
	seedDeclaration := seedDeclarations[0]
	peers := []lsp.DocumentSymbol{}
	if seedDeclaration.Flat {
		for _, symbol := range symbols {
			if symbol.Flat && callableSymbolKind(symbol.Kind) && !sameDocumentSymbol(symbol, seedDeclaration) && symbol.ContainerName == seedDeclaration.ContainerName {
				peers = append(peers, symbol)
			}
		}
		return peers, true
	}
	seedContainer, ok := nearestStrictContainer(symbols, seedDeclaration)
	if !ok {
		return nil, false
	}
	for _, symbol := range symbols {
		if !callableSymbolKind(symbol.Kind) || sameDocumentSymbol(symbol, seedDeclaration) {
			continue
		}
		container, exact := nearestStrictContainer(symbols, symbol)
		if exact && sameDocumentSymbol(*container, *seedContainer) {
			peers = append(peers, symbol)
		}
	}
	return peers, true
}

// expandTopmostSiblings runs inside the coordinator so every document-symbol and
// prepare request consumes the same global time/request/evidence/node budgets as
// resolution and traversal. It emits discovery evidence only, never CALLS edges.
func (c *runner) expandTopmostSiblings() {
	seenSeed := map[string]bool{}
	for targetIndex := range c.result.Targets {
		t := &c.result.Targets[targetIndex]
		if t.Admission != Admitted || t.Resolution.Prepared == nil || seenSeed[t.Resolution.Identity.ID] {
			continue
		}
		seenSeed[t.Resolution.Identity.ID] = true
		uri := t.Resolution.Prepared.URI
		params := lsp.DocumentSymbolParams{TextDocument: lsp.TextDocumentIdentifier{URI: uri}}
		value, record := c.invokeOperation(t.Requested.ID, "textDocument/documentSymbol", t.Resolution.Identity.ID, params, func(ctx context.Context) (any, error) {
			return c.client.DocumentSymbols(ctx, params)
		})
		if record.Outcome != "SUCCESS" {
			reason := OmissionRequestFailed
			if record.Outcome == "BUDGET_BLOCKED" {
				reason = OmissionRequestBudgetBlocked
			}
			c.result.Omissions = append(c.result.Omissions, Omission{Reason: reason, NodeID: t.Resolution.Identity.ID, RequestID: record.EvidenceID()})
			c.result.AcquisitionComplete = false
			continue
		}
		all := flattenSymbols(*value.Symbols)
		children := []lsp.DocumentSymbol{}
		var container *lsp.DocumentSymbol
		for i := range all {
			if graph.RangeContains(toRange(all[i].Range), toRange(t.Resolution.Prepared.Range)) && len(all[i].Children) > 0 {
				if container == nil || graph.RangeContains(toRange(container.Range), toRange(all[i].Range)) {
					copy := all[i]
					container = &copy
				}
			}
		}
		if container != nil {
			children = append(children, container.Children...)
		} else {
			var exact bool
			children, exact = childlessTopmostSiblings(*t.Resolution.Prepared, all)
			if !exact {
				continue
			}
		}
		sort.SliceStable(children, func(i, j int) bool {
			if children[i].SelectionRange.Start != children[j].SelectionRange.Start {
				return less(children[i].SelectionRange.Start, children[j].SelectionRange.Start)
			}
			return children[i].Name < children[j].Name
		})
		for _, sibling := range children {
			if uri == t.Resolution.Prepared.URI && sibling.SelectionRange == t.Resolution.Prepared.SelectionRange {
				continue
			}
			declared := node(lsp.CallHierarchyItem{Name: sibling.Name, Kind: sibling.Kind, URI: uri, Range: sibling.Range, SelectionRange: sibling.SelectionRange})
			if graph.ValidateItem(declared.Item) != nil {
				c.result.Omissions = append(c.result.Omissions, Omission{Reason: OmissionInvalidDeclaration, Declaration: sibling.Name, RequestID: record.EvidenceID()})
				c.result.AcquisitionComplete = false
				continue
			}
			position := sibling.SelectionRange.Start
			matches := []lsp.CallHierarchyItem{}
			lastRequestID := ""
			lastPrepareFailed := false
			requestFailed := false
			for probe := uint32(0); probe < MaxPrepareProbes; probe++ {
				if probe > 0 {
					if position.Character == ^uint32(0) {
						break
					}
					position.Character++
				}
				if !contains(sibling.Range, position) {
					break
				}
				prepare := lsp.PrepareCallHierarchyParams{TextDocument: lsp.TextDocumentIdentifier{URI: uri}, Position: position}
				prepared, prepRecord := c.invokeOperation(t.Requested.ID, "textDocument/prepareCallHierarchy", t.Resolution.Identity.ID, prepare, func(ctx context.Context) (any, error) {
					return c.client.PrepareCallHierarchy(ctx, prepare)
				})
				lastRequestID = prepRecord.EvidenceID()
				if prepRecord.Outcome != "SUCCESS" {
					c.result.AcquisitionComplete = false
					if sibling.Flat && prepRecord.CaptureComplete && strings.Contains(prepRecord.Reason, "json-rpc error 0: identifier not found") {
						lastPrepareFailed = true
						continue
					}
					reason := OmissionPreparationFailed
					if prepRecord.Outcome == "BUDGET_BLOCKED" {
						reason = OmissionRequestBudgetBlocked
					}
					declaration := node(lsp.CallHierarchyItem{Name: sibling.Name, Kind: sibling.Kind, URI: uri, Range: sibling.Range, SelectionRange: sibling.SelectionRange})
					c.result.Omissions = append(c.result.Omissions, Omission{Reason: reason, NodeID: declaration.ID, RequestID: prepRecord.EvidenceID()})
					requestFailed = true
					break
				}
				lastPrepareFailed = false
				for _, item := range *prepared.Prepared {
					candidate := node(item)
					exact := canonicalURI(item.URI) && item.URI == uri && graph.ValidateItem(candidate.Item) == nil
					if sibling.Flat {
						exact = exact && compatibleCallableKinds(item.Kind, sibling.Kind) && graph.RangeContains(toRange(sibling.Range), toRange(item.SelectionRange))
					} else {
						exact = exact && item.Kind == sibling.Kind && item.SelectionRange == sibling.SelectionRange
					}
					if exact {
						matches = append(matches, item)
					}
				}
				if len(matches) > 0 || !sibling.Flat {
					break
				}
			}
			if requestFailed {
				continue
			}
			if len(matches) != 1 {
				reason := OmissionNoMatch
				if lastPrepareFailed {
					reason = OmissionPreparationFailed
				} else if len(matches) > 1 {
					reason = OmissionAmbiguousMatch
				}
				declaration := node(lsp.CallHierarchyItem{Name: sibling.Name, Kind: sibling.Kind, URI: uri, Range: sibling.Range, SelectionRange: sibling.SelectionRange})
				c.result.Omissions = append(c.result.Omissions, Omission{Reason: reason, NodeID: declaration.ID, RequestID: lastRequestID})
				c.result.AcquisitionComplete = false
				continue
			}
			selectionRange := sibling.SelectionRange
			if sibling.Flat {
				selectionRange = matches[0].SelectionRange
			}
			declaration := node(lsp.CallHierarchyItem{Name: sibling.Name, Kind: sibling.Kind, URI: uri, Range: sibling.Range, SelectionRange: selectionRange})
			if graph.ValidateItem(declaration.Item) != nil {
				c.result.Omissions = append(c.result.Omissions, Omission{Reason: OmissionInvalidDeclaration, Declaration: sibling.Name, RequestID: lastRequestID})
				c.result.AcquisitionComplete = false
				continue
			}
			candidate := node(matches[0])
			if !c.admit(matches[0]) {
				c.result.Omissions = append(c.result.Omissions, Omission{Reason: OmissionNodeAdmissionBlocked, NodeID: candidate.ID, RequestID: lastRequestID})
				c.result.AcquisitionComplete = false
				continue
			}
			c.result.Graph.SiblingCandidates = append(c.result.Graph.SiblingCandidates, graph.SiblingCandidate{SeedURI: uri, SeedLabel: t.Requested.ID, Origin: *t.Resolution.Identity, Declaration: &declaration, Candidate: candidate, Direction: "SIBLING", Kind: "TOPMOST_SIBLING", LSPEvidence: []string{"textDocument/documentSymbol", "textDocument/prepareCallHierarchy"}})
		}
	}
}

func observedParams(method string, p lsp.PrepareCallHierarchyParams) any {
	if method == "textDocument/references" {
		return struct {
			lsp.PrepareCallHierarchyParams
			Context struct {
				IncludeDeclaration bool `json:"includeDeclaration"`
			} `json:"context"`
		}{PrepareCallHierarchyParams: p}
	}
	return p
}

// locationNeighbors records source-bound observations. Only independently
// resolved targets enter the queue; reference occurrences survive refusal.
func (c *runner) locationNeighbors(target, id string, d Direction, item lsp.CallHierarchyItem) ([]neighbor, MethodOutcome, bool) {
	identityOnly := 0
	var neighbors []neighbor

	relation := "textDocument/definition"
	if d == IncomingDirection {
		relation = "textDocument/references"
	}
	p := lsp.PrepareCallHierarchyParams{TextDocument: lsp.TextDocumentIdentifier{URI: item.URI}, Position: item.SelectionRange.Start}
	// A CALLS endpoint may have a live server identity but no document supply yet.
	source := c.sourceBindings[item.URI].supply
	if source.URI == "" && canonicalURI(item.URI) && c.result.Request.queryAllowedPrivate(item.URI) {
		if supplier, ok := c.client.(DocumentSupplier); ok || c.boundary != nil {
			l := Locator{URI: item.URI, Line: &p.Position.Line, Character: &p.Position.Character}
			v, r := c.invokeOperation(target, "source/prepareDocument", id, l, func(ctx context.Context) (any, error) {
				return supplier.PrepareDocument(context.WithValue(ctx, definitionSupplyKey{}, true), c.result.Request.Context, l)
			})
			if r.Outcome == "SCOPE_BOUNDARY" {
				return nil, MethodOutcome{relation, "", Unavailable, r.Reason}, false
			}
			if r.Outcome == "SUCCESS" {
				s := *v.Supply
				if s.URI == item.URI && s.observationPresent() {
					source = s
					c.retainSupply(s, r.EvidenceID())
				}
			}
		}
	}
	value, record := c.invokeOperation(target, relation, id, observedParams(relation, p), func(ctx context.Context) (any, error) {
		scope := ctx.Value(callScopeKey{}).(callScope)
		if source.URI == item.URI {
			ctx = context.WithValue(ctx, scheduledSupplyKey{}, c.sourceBindings[item.URI].record)
			return c.definitionProbe(ctx, scope.context, source, relation, p.Position, scope.limits.MaxResponseBytes, scope.limits.MaxMessages)
		}
		ObserveReferencesPrivate(ctx, ReferencesLocal)
		return nil, errors.New("definition query source unavailable")
	})
	if record.Outcome == "SUCCESS" {
		for _, loc := range value.Locations.Locations.Items {
			var ref *ReferenceOccurrence
			if d == IncomingDirection {
				c.result.References = append(c.result.References, ReferenceOccurrence{RequestID: record.EvidenceID(), Ordinal: loc.Ordinal, SourceURI: loc.URI, SourceRange: graph.Range{Start: graph.Position(loc.Range.Start), End: graph.Position(loc.Range.End)}, TargetNodeID: id})
				ref = &c.result.References[len(c.result.References)-1]
			}
			gap := func(reason string, ids []string) {
				if ref != nil {
					ref.Gap = reason
					ref.BindingRequests = ids
					c.result.AcquisitionComplete = false
					return
				}
				c.result.DefinitionGaps = append(c.result.DefinitionGaps, DefinitionGap{RequestID: record.EvidenceID(), Ordinal: loc.Ordinal, Reason: reason, BindingRequests: ids})
				c.result.AcquisitionComplete = false
			}
			if !canonicalURI(loc.URI) || !c.result.Request.queryAllowedPrivate(loc.URI) {
				gap("TARGET_URI_NOT_ADMITTED", nil)
				continue
			}
			pos := loc.Range.Start
			bindingTarget := Target{ID: target, definitionLocation: true, Locator: Locator{URI: loc.URI, Line: &pos.Line, Character: &pos.Character}}
			if ref != nil {
				bindingTarget.referenceSelection = &lsp.Range{Start: lsp.Position(loc.Range.Start), End: lsp.Position(loc.Range.End)}
			}
			resolution := c.resolve(bindingTarget)
			if ref != nil {
				ref.BindingResolution = resolution.Status
			}
			match := resolution.Prepared
			if resolution.Status != Resolved || match == nil {
				gap(resolution.Reason, resolution.RequestIDs)
				continue
			}
			if match.URI != loc.URI || match.SelectionRange.Start != (lsp.Position{Line: pos.Line, Character: pos.Character}) || match.SelectionRange.End != (lsp.Position{Line: loc.Range.End.Line, Character: loc.Range.End.Character}) {
				gap("TARGET_SELECTION_MISMATCH", resolution.RequestIDs)
				continue
			}
			if !c.admit(*match) {
				gap("MAX_NODES", resolution.RequestIDs)
				continue
			}
			if ref != nil {
				ref.BoundSourceNodeID = resolution.Identity.ID
				ref.BindingRequests = resolution.RequestIDs
			} else {
				c.result.Definitions = append(c.result.Definitions, graph.DefinitionOccurrence{SourceNodeID: id, TargetNodeID: resolution.Identity.ID, RequestID: record.EvidenceID(), Ordinal: loc.Ordinal, SelectionRange: toRange(match.SelectionRange), BindingRequests: resolution.RequestIDs})
			}
			// Binding and raw ordinal retention precede identity classification.
			// The exact selection check above excludes interior reference sites.
			if c.result.Request.SelfResolutionPolicy == IdentityOnlySelfResolutionV2 && graph.SameNodeIdentity(node(item), *resolution.Identity) {
				identityOnly++
				continue
			}
			neighbors = append(neighbors, neighbor{item: *match})
		}
	}
	facet := MethodOutcome{relation, record.EvidenceID(), requestStatus(record), record.Reason}
	if record.Outcome == "SUCCESS" && len(value.Locations.Locations.Items) > 0 {
		facet.Status = SuccessNonempty
	}
	if record.Outcome == "FAILED" && (source.URI == "" || strings.Contains(record.Reason, "DOCUMENT_SUPPLY_UNAVAILABLE")) {
		facet.Status = Unavailable
	}
	if record.Outcome == "FAILED" {
		switch record.Reason {
		case "LOCATION_CAPABILITY_UNAVAILABLE":
			facet.Status = Unsupported
		case "LOCATION_EVIDENCE_BUDGET":
			facet.Status = BudgetBlocked
		case "LOCATION_SOURCE_UNAVAILABLE":
			facet.Status = Unavailable
		}
	}
	return neighbors, facet, facet.Status == SuccessNonempty && identityOnly > 0 && identityOnly == len(value.Locations.Locations.Items)
}
func requestStatus(rec *OperationResult) ExpansionStatus {
	switch rec.Outcome {
	case "CANCELED":
		return Canceled
	case "TIMED_OUT":
		return TimedOut
	case "BUDGET_BLOCKED", "CAPTURE_INCOMPLETE":
		return BudgetBlocked
	case "SCOPE_BOUNDARY":
		return Unavailable
	case "UNSUPPORTED":
		return Unsupported
	case "FAILED", "CAPTURE_FAILED":
		return Failed
	case "SUCCESS":
		return SuccessEmpty
	default:
		return Failed
	}
}
func (c *runner) query(target, id string, d Direction) (queryResult, bool) {
	if c.semantic != nil {
		c.semantic.beforeQuery(c, target, id, d)
	}
	if c.replay != nil {
		c.replay.beforeQuery(c, target, id, d)
	}
	visit := 0
	if c.recording != nil {
		visit = c.recording.query(target, d)
	}
	key := string(d) + ":" + id
	if q, ok := c.queries[key]; ok {
		if err := c.ctx.Err(); err != nil {
			if c.recording != nil {
				c.recording.cache = append(c.recording.cache, CacheQueryStop{TargetID: target, Direction: d, Visit: visit, NodeID: id, Reason: err.Error()})
				c.recording.acquisitionStopped = true
			}
			status := BudgetBlocked
			if c.boundary != nil {
				status = Canceled
				if errors.Is(err, context.DeadlineExceeded) {
					status = TimedOut
				}
			}
			return queryResult{status: status, reason: err.Error(), requestID: q.requestID}, true
		}
		if err := c.recordLocalUses(target, id, "query", q.executionIDs); err != nil {
			return queryResult{status: Failed, reason: err.Error(), requestID: q.requestID}, true
		}
		return q, true
	}
	operationStart, localStart := len(c.operations), len(c.localUses)
	boundaryStart := len(c.sourceBoundaries)
	item := c.items[id]
	var locationNeighbors []neighbor
	var facet MethodOutcome
	var identityOnly bool
	if c.result.Policy == definitionProbePolicy {
		locationNeighbors, facet, identityOnly = c.locationNeighbors(target, id, d, item)
	}
	method := "callHierarchy/incomingCalls"
	if d == Outgoing {
		method = "callHierarchy/outgoingCalls"
	}
	v, rec := c.invokeOperation(target, method, id, struct {
		Item lsp.CallHierarchyItem `json:"item"`
	}{item}, func(ctx context.Context) (any, error) {
		if d == Outgoing {
			calls, null, e := c.client.OutgoingCalls(ctx, item)
			if null && e == nil {
				calls = nil
			}
			return calls, e
		}
		calls, null, e := c.client.IncomingCalls(ctx, item)
		if null && e == nil {
			calls = nil
		}
		return calls, e
	})
	q := queryResult{requestID: rec.EvidenceID(), reason: rec.Reason}
	q.status = requestStatus(rec)
	if rec.Outcome == "SUCCESS" {
		candidates := []neighbor{}
		if d == Outgoing {
			for _, call := range *v.Outgoing {
				candidates = append(candidates, neighbor{item: call.To, edge: graph.Edge{CallerNodeID: id, CalleeNodeID: node(call.To).ID, CallSites: ranges(call.FromRanges)}})
			}
		} else {
			for _, call := range *v.Incoming {
				candidates = append(candidates, neighbor{item: call.From, edge: graph.Edge{CallerNodeID: node(call.From).ID, CalleeNodeID: id, CallSites: ranges(call.FromRanges)}})
			}
		}
		if len(candidates) > 0 {
			q.status = SuccessNonempty
		}
		sort.SliceStable(candidates, func(i, j int) bool { return node(candidates[i].item).ID < node(candidates[j].item).ID })
		if c.result.Request.CompletionPolicy == RequestScopeV1 {
			q.completionCandidates = &CallCandidates{}
		}
		counted := map[string]bool{}
		for _, n := range candidates {
			bad := n.edge.CallSites == nil || graph.ValidateItem(node(n.item).Item) != nil || !canonicalURI(n.item.URI) || n.item.Kind < 1 || n.item.Kind > 26
			for _, r := range n.edge.CallSites {
				if graph.ValidateRange(r) != nil {
					bad = true
				}
			}
			if bad {
				q.status = Partial
				q.reason = "INVALID_SERVER_RESPONSE"
				q.completionCauses = append(q.completionCauses, q.reason)
				continue
			}
			if c.result.Policy == definitionProbePolicy && !c.result.Request.queryAllowedPrivate(n.item.URI) {
				q.status = Partial
				q.reason = FrozenQueryStopPrivate
				continue
			}
			endpoint := node(n.item).ID
			count := q.completionCandidates != nil && endpoint != id && !counted[endpoint]
			if count {
				counted[endpoint] = true
				q.completionCandidates.Observed++
			}
			if !c.admit(n.item) {
				q.status = Partial
				q.reason = "MAX_NODES"
				q.completionCauses = append(q.completionCauses, q.reason)
				if count {
					q.completionCandidates.OmittedMaxNodes++
				}
				continue
			}
			if count {
				q.completionCandidates.Admitted++
			}
			// Endpoint admission precedes edge retention, including cache admission.
			c.result.Graph.Edges = graph.MergeEdge(c.result.Graph.Edges, n.edge)
			one := graph.MergeEdge(nil, n.edge)[0]
			n.edge = one
			q.neighbors = append(q.neighbors, n)
			c.observe(rec.EvidenceID(), one)
		}
	}
	// This is narrower than no unvisited neighbors: recursive CALLs, cycles,
	// failed/unbound locations and distinct neighbors are never terminals here.
	q.identityOnlyTerminal = d == Outgoing && identityOnly && q.status == SuccessEmpty
	q.neighbors = append(q.neighbors, locationNeighbors...)
	if facet.Method != "" {
		q.methods = []MethodOutcome{facet, {method, rec.EvidenceID(), q.status, q.reason}}
		q.status = aggregate([]Expansion{{Status: facet.Status}, {Status: q.status}})
	}
	if c.boundary != nil {
		for _, event := range c.operations[operationStart:] {
			if execution := event.Result.EvidenceID(); execution != "" {
				q.executionIDs = append(q.executionIDs, execution)
			}
		}
		for _, event := range c.localUses[localStart:] {
			q.executionIDs = append(q.executionIDs, event.Binding.ExecutionID)
		}
	}
	// A stopped branch is re-attributed through the owner's local boundary ledger
	// on each use, never projected as a completed native execution cache hit.
	if len(c.sourceBoundaries) == boundaryStart {
		c.queries[key] = q
	}
	return q, false
}
func ranges(rs []lsp.Range) []graph.Range {
	if rs == nil {
		return nil
	}
	out := make([]graph.Range, len(rs))
	for i, r := range rs {
		out[i] = toRange(r)
	}
	return out
}

type queued struct {
	id    string
	depth int
}

func (c *runner) traverse(d Direction) {
	count := len(c.result.Targets)
	queues := make([][]queued, count)
	depths := make([]map[string]int, count)
	for i := range c.result.Targets {
		t := &c.result.Targets[i]
		out := &t.Incoming
		if d == Outgoing {
			out = &t.Outgoing
		}
		depths[i] = map[string]int{}
		if t.Admission != Admitted {
			if t.Admission == AdmissionBlocked || t.Resolution.Status == ResolutionBlocked {
				out.Status = BudgetBlocked
			}
			continue
		}
		starts := []string{t.Resolution.Identity.ID}
		// Absent policy is the historical slice derivation, retained for replay.
		if d == IncomingDirection && c.result.Request.Mode == Slice && c.result.Request.RootTraversalPolicy == "" {
			starts = append(append([]string{}, t.Outgoing.FrontierIDs...), t.Outgoing.SuccessfulEmptyIDs...)
			starts = append(starts, t.Outgoing.IdentityOnlyTerminalIDs...)
		}
		sort.Strings(starts)
		starts = unique(starts)
		out.StartIDs = starts
		limit := t.Requested.UpDepth
		if d == Outgoing {
			limit = t.Requested.DownDepth
		}
		if c.result.Request.CompletionPolicy == RequestScopeV1 && limit == 0 {
			out.Status = ExpansionNotApplicable
			continue
		}
		for _, id := range starts {
			depths[i][id] = 0
			queues[i] = append(queues[i], queued{id, 0})
		}
	}
	// A visit is one target's next BFS node; targets rotate even after cache hits.
	for {
		progress := false
		for i := 0; i < count; i++ {
			if len(queues[i]) == 0 {
				continue
			}
			progress = true
			sort.Slice(queues[i], func(a, b int) bool {
				u, v := queues[i][a], queues[i][b]
				if u.depth != v.depth {
					return u.depth < v.depth
				}
				return u.id < v.id
			})
			q := queues[i][0]
			queues[i] = queues[i][1:]
			t := &c.result.Targets[i]
			out := &t.Incoming
			limit := t.Requested.UpDepth
			if d == Outgoing {
				out = &t.Outgoing
				limit = t.Requested.DownDepth
			}
			e := Expansion{NodeID: q.id, Depth: q.depth}
			if !c.result.Request.queryAllowedPrivate(c.items[q.id].URI) {
				e.Status = Frontier
				e.Reason = FrozenQueryStopPrivate
				out.FrontierIDs = append(out.FrontierIDs, q.id)
				c.result.Graph.Frontier = append(c.result.Graph.Frontier, c.frozenBoundaryPrivate(t.Requested.ID, q.id, d))
			} else if q.depth >= limit {
				e.Status = Frontier
				out.FrontierIDs = append(out.FrontierIDs, q.id)
			} else {
				c.operationDirection, c.operationDepth = d, q.depth
				observed, cached := c.query(t.Requested.ID, q.id, d)
				c.operationDirection, c.operationDepth = "", 0
				e.Methods = observed.methods
				e.completionCandidates = observed.completionCandidates
				e.completionCauses = observed.completionCauses
				e.Status = observed.status
				e.RequestID = observed.requestID
				e.Cached = cached
				e.Reason = observed.reason
				if observed.identityOnlyTerminal {
					out.IdentityOnlyTerminalIDs = append(out.IdentityOnlyTerminalIDs, q.id)
				}
				if e.Status == SuccessEmpty {
					out.SuccessfulEmptyIDs = append(out.SuccessfulEmptyIDs, q.id)
				}
				for _, n := range observed.neighbors {
					next := node(n.item).ID
					c.members[i][next] = true
					c.members[i][q.id] = true
					if n.edge.RelationID != "" {
						c.relations[i][n.edge.RelationID] = true
					}
					if _, seen := depths[i][next]; !seen {
						depths[i][next] = q.depth + 1
						queues[i] = append(queues[i], queued{next, q.depth + 1})
					}
				}
			}
			out.Expansions = append(out.Expansions, e)
		}
		if !progress {
			break
		}
	}
	for i := range c.result.Targets {
		t := &c.result.Targets[i]
		out := &t.Incoming
		if d == Outgoing {
			out = &t.Outgoing
		}
		for id, depth := range depths[i] {
			for len(out.Layers) <= depth {
				out.Layers = append(out.Layers, graph.SliceLayer{Depth: len(out.Layers), NodeIDs: []string{}})
			}
			out.Layers[depth].NodeIDs = append(out.Layers[depth].NodeIDs, id)
		}
		for j := range out.Layers {
			sort.Strings(out.Layers[j].NodeIDs)
		}
		sort.Strings(out.FrontierIDs)
		sort.Strings(out.SuccessfulEmptyIDs)
		sort.Strings(out.IdentityOnlyTerminalIDs)
		if len(out.Expansions) > 0 {
			out.Status = aggregate(out.Expansions)
		}
		if out.Status != SuccessEmpty && out.Status != SuccessNonempty && out.Status != ExpansionNotApplicable {
			c.result.AcquisitionComplete = false
		}
	}
}
func aggregate(es []Expansion) ExpansionStatus {
	first := es[0].Status
	all := true
	nonempty := false
	allSuccess := true
	for _, e := range es {
		if e.Status != first {
			all = false
		}
		if e.Status == SuccessNonempty {
			nonempty = true
		}
		if e.Status != SuccessEmpty && e.Status != SuccessNonempty {
			allSuccess = false
		}
	}
	if all {
		return first
	}
	if allSuccess {
		if nonempty {
			return SuccessNonempty
		}
		return SuccessEmpty
	}
	return Partial
}
func unique(in []string) []string {
	out := in[:0]
	for _, s := range in {
		if len(out) == 0 || out[len(out)-1] != s {
			out = append(out, s)
		}
	}
	return out
}
func keys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
func (c *runner) finishGraph() error {
	g := &c.result.Graph
	g.SchemaVersion = graph.SchemaVersionV3
	g.Nodes = make([]graph.Node, 0, len(c.nodes))
	for _, n := range c.nodes {
		g.Nodes = append(g.Nodes, n)
	}
	r := c.result.Request
	g.Invocation.Limits = graph.Limits{MaxDepth: r.Root.UpDepth, MaxNodes: r.Limits.MaxNodes, TimeoutMS: r.Limits.Timeout.Milliseconds()}
	g.Invocation.RequestTimeoutMS = r.Limits.RequestTimeout.Milliseconds()
	g.Invocation.Concurrency = 1
	g.Invocation.Provenance.InvocationID = r.Context.ID
	for i, t := range c.result.Targets {
		p := graph.Target{URI: t.Requested.Locator.URI}
		if t.Resolution.Position != nil {
			p.Line = int(t.Resolution.Position.Line)
			p.Column = int(t.Resolution.Position.Character)
		} else if t.Requested.Locator.Line != nil {
			p.Line = int(*t.Requested.Locator.Line)
			p.Column = int(*t.Requested.Locator.Character)
		}
		at, _ := json.Marshal(t.Requested.Locator)
		seed := graph.SeedResult{Label: t.Requested.ID, Requested: p, PreparedTargetIDs: []string{}, ReachedNodeIDs: keys(c.members[i]), ReachedRelationIDs: keys(c.relations[i])}
		inv := graph.InvocationSeed{Label: t.Requested.ID, At: string(at), LanguageID: t.Requested.Locator.LanguageID}
		if t.Admission == Admitted {
			seed.PreparedTargetIDs = []string{t.Resolution.Identity.ID}
			g.Targets = append(g.Targets, t.Resolution.Identity.ID)
			inv.ResolvedURI = t.Resolution.Identity.URI
		} else {
			seed.Failure = &graph.SeedFailure{Phase: "prepare", Message: string(t.Resolution.Status) + ":" + t.Resolution.Reason + ":" + string(t.Admission)}
		}
		g.Seeds = append(g.Seeds, seed)
		g.Invocation.Seeds = append(g.Invocation.Seeds, inv)
		if i == 0 {
			g.Invocation.Target = p
			g.Invocation.LanguageID = inv.LanguageID
		}
	}
	// Preserve native historical counters/receipts, but do not use them as the
	// coordinator's directional acquisition truth. One diagnostic prevents the
	// historical canonicalizer from hiding acquisition partiality.
	if !c.result.AcquisitionComplete {
		g.Diagnostics = append(g.Diagnostics, graph.Diagnostic{Phase: "prepare", Message: "MULTI_TARGET_ACQUISITION_PARTIAL: consult coordinator accounting"})
	}
	g.Canonicalize()
	if err := g.ValidateReferences(); err != nil {
		return err
	}
	raw, err := json.Marshal(g)
	if err != nil {
		return err
	}
	return graph.ValidateSemanticBundle(raw)
}

// PathInput binds native relation IDs and final canonical call-site pointers.
// No artifact digest enters the witness preimage, avoiding a digest cycle.
func PathInput(g graph.Result, contextID string) ([]string, []retainedpath.Edge) {
	nodes := make([]string, len(g.Nodes))
	for i, n := range g.Nodes {
		nodes[i] = n.ID
	}
	sort.Strings(nodes)
	edges := make([]retainedpath.Edge, 0, len(g.Edges))
	for i, e := range g.Edges {
		occ := make([]string, len(e.CallSites))
		for j := range occ {
			occ[j] = fmt.Sprintf("/edges/%d/call_sites/%d", i, j)
		}
		state := "PRESENT"
		if len(occ) == 0 {
			state = "EMPTY"
		}
		edges = append(edges, retainedpath.Edge{GroupID: e.RelationID, ContextID: contextID, ExecutionBundleID: e.ExecutionBundleID, Caller: e.CallerNodeID, Callee: e.CalleeNodeID, Weight: 1, CallsiteState: state, OccurrenceIDs: occ})
	}
	return nodes, edges
}
func (c *runner) connect() error {
	nodes, edges := PathInput(c.result.Graph, c.result.Request.Context.ID)
	budget := &retainedpath.Budget{Context: c.ctx, Left: c.result.Request.Limits.MaxPathWork}
	if c.boundary != nil {
		budget = retainedpath.NewObservationBudget(c.ctx)
	}
	root := c.result.Targets[0]
	for i := 1; i < len(c.result.Targets); i++ {
		t := &c.result.Targets[i]
		if root.Admission != Admitted || t.Admission != Admitted {
			continue
		}
		from, to := root.Resolution.Identity.ID, t.Resolution.Identity.ID
		if c.result.Request.Mode == Incoming {
			from, to = to, from
		}
		before := budget.Work
		result, err := retainedpath.Search(nodes, edges, from, to, budget)
		if err != nil {
			return err
		}
		if c.recording != nil && !c.recording.acquisitionStopped && c.recording.path == nil && result.Reason == "CANCELLED" {
			c.recording.path = &PathInterruption{TargetID: t.Requested.ID, Work: budget.Work - before}
		}
		t.Connection = Connection{From: from, To: to, Direction: "CALLER_TO_CALLEE", Status: result.Status, Reason: result.Reason, Path: result.Path, Work: budget.Work - before}
		if result.Status != "INCOMPLETE" {
			if err := retainedpath.Prove(edges, from, to, result.Status, result.Path); err != nil {
				return err
			}
		}
	}
	c.result.Usage.PathWork = budget.Work
	if budget.Reason == "OVERFLOW" {
		return errors.New("path work counter overflow")
	}
	return nil
}
