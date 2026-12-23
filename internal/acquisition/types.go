// Package acquisition coordinates bounded, multi-target native call-hierarchy
// acquisition. It is preparatory infrastructure, not a public FR20 operation.
package acquisition

import (
	"context"
	"encoding/json"
	"lsp-trace/internal/graph"
	"lsp-trace/internal/lsp"
	"lsp-trace/internal/retainedpath"
	"time"
)

type Mode string

const (
	Slice    Mode = "SLICE"
	Incoming Mode = "INCOMING"
)

type Direction string

const (
	Outgoing          Direction = "OUTGOING"
	IncomingDirection Direction = "INCOMING"
)

type ResolutionStatus string

const (
	Resolved              ResolutionStatus = "RESOLVED"
	Missing               ResolutionStatus = "MISSING"
	Ambiguous             ResolutionStatus = "AMBIGUOUS"
	ResolutionFailed      ResolutionStatus = "FAILED"
	ResolutionUnsupported ResolutionStatus = "UNSUPPORTED"
	ResolutionBlocked     ResolutionStatus = "BUDGET_BLOCKED"
)

type AdmissionStatus string

const (
	Admitted         AdmissionStatus = "ADMITTED"
	AdmissionBlocked AdmissionStatus = "BUDGET_BLOCKED"
	NotApplicable    AdmissionStatus = "NOT_APPLICABLE"
)

type ExpansionStatus string

const (
	SuccessEmpty           ExpansionStatus = "SUCCESS_EMPTY"
	SuccessNonempty        ExpansionStatus = "SUCCESS_NONEMPTY"
	Partial                ExpansionStatus = "PARTIAL"
	Frontier               ExpansionStatus = "FRONTIER"
	Unavailable            ExpansionStatus = "UNAVAILABLE"
	Failed                 ExpansionStatus = "FAILED"
	Canceled               ExpansionStatus = "CANCELED"
	TimedOut               ExpansionStatus = "TIMED_OUT"
	Unsupported            ExpansionStatus = "UNSUPPORTED"
	BudgetBlocked          ExpansionStatus = "BUDGET_BLOCKED"
	ExpansionNotApplicable ExpansionStatus = "NOT_APPLICABLE"
)

// Locator positions are zero-based in the declared session position encoding.
// Symbol and the complete Line/Character pair are mutually exclusive.
type Locator struct {
	URI        string  `json:"uri"`
	Symbol     string  `json:"symbol,omitempty"`
	Line       *uint32 `json:"line,omitempty"`
	Character  *uint32 `json:"character,omitempty"`
	LanguageID string  `json:"language_id,omitempty"`
}
type Target struct {
	definitionLocation bool
	referenceSelection *lsp.Range
	ID                 string  `json:"id"`
	Locator            Locator `json:"locator"`
	DownDepth          int     `json:"down_depth"`
	UpDepth            int     `json:"up_depth"`
}
type AcquisitionContext struct {
	ID               string `json:"id"`
	SessionID        string `json:"session_id"`
	Generation       uint64 `json:"generation"`
	PositionEncoding string `json:"position_encoding"`
}
type Limits struct {
	MaxNodes int `json:"max_nodes"`
	// MaxRequests is an optional caller-elected attempt budget. Nil means no
	// request-count stop; a pointer to zero explicitly permits no attempts.
	MaxRequests      *int          `json:"max_requests,omitempty"`
	MaxEvidenceBytes int           `json:"max_evidence_bytes"`
	MaxPathWork      int           `json:"max_path_work"`
	Timeout          time.Duration `json:"timeout"`
	RequestTimeout   time.Duration `json:"request_timeout"`
	MaxResponseBytes int           `json:"max_response_bytes"`
	MaxMessages      int           `json:"max_messages"`
}

// IdentityOnlySelfResolutionV2 is opt-in. Empty preserves historical V1 traversal.
const IdentityOnlySelfResolutionV2 = "IDENTITY_ONLY_SELF_RESOLUTION_V2"

type Request struct {
	CompletionPolicy     CompletionPolicy    `json:"completion_policy,omitempty"`
	RootTraversalPolicy  RootTraversalPolicy `json:"root_traversal_policy,omitempty"`
	SelfResolutionPolicy string              `json:"self_resolution_policy,omitempty"`
	// Native-only scheduling metadata; never accepted from a public manifest.
	folderGroupWidth  int
	frozenFolderOwner bool               // Issued by the live private census owner; never decoded from wire.
	Mode              Mode               `json:"mode"`
	Context           AcquisitionContext `json:"context"`
	Root              Target             `json:"root"`
	RequiredTargets   []Target           `json:"required_targets"`
	Limits            Limits             `json:"limits"`
	TopmostSiblings   bool               `json:"topmost_siblings,omitempty"`
	// Restrict-only declaration, populated by the closed private owner after
	// Manager/source-policy equality validation. Never decoded from public input.
	// Arrays copy with Request: callers cannot mutate a retained slice in flight.
	FrozenQueryURIsPrivate [6]string `json:"-"`
	// Restrict-only immutable V2 metadata; not a Manager/source authorization.
	frozenQueryDeclarationPrivateV2 *FrozenQueryDeclarationPrivateV2 `json:"-"`
}

// Client must be bound to Request.Context, enforce wire byte/message limits and
// honor context cancellation. A provider null response is successful-empty.
// Each call row requires nonnil FromRanges: [] is valid zero-site evidence,
// nil is malformed (a direct typed client's row is retained only as partial
// response accounting, never as a supported edge). Wire clients must distinguish
// missing/null/scalar/object fields before decoding into Go slices.
// NewWireClient supplies the neutral bounded adapter; an existing SessionClient
// also implements this interface when constructed with the declared wire limits.
type Client interface {
	DocumentSymbols(context.Context, lsp.DocumentSymbolParams) ([]lsp.DocumentSymbol, error)
	PrepareCallHierarchy(context.Context, lsp.PrepareCallHierarchyParams) ([]lsp.CallHierarchyItem, error)
	IncomingCalls(context.Context, lsp.CallHierarchyItem) ([]lsp.CallHierarchyIncomingCall, bool, error)
	OutgoingCalls(context.Context, lsp.CallHierarchyItem) ([]lsp.CallHierarchyOutgoingCall, bool, error)
}

// Supply is an optional observation of document supply, NOT an analyzed-source
// receipt. Different observations for the same URI are not coalesced by URI.
type Supply struct {
	semanticSource *SourceObservation // charge-free semantic path; never serialized
	metadata       *SupplyMetadata    // native replay only; never serialized as a legacy receipt
	URI            string             `json:"uri"`
	LanguageID     string             `json:"language_id,omitempty"`
	Observation    json.RawMessage    `json:"observation,omitempty"`
}
type DocumentSupplier interface {
	PrepareDocument(context.Context, AcquisitionContext, Locator) (Supply, error)
}
type Usage struct {
	Nodes         int `json:"nodes"`
	Requests      int `json:"requests"`
	EvidenceBytes int `json:"evidence_bytes"`
	PathWork      int `json:"path_work"`
	PrepareProbes int `json:"prepare_probes"`
}
type RequestRecord struct {
	PrepareDiagnostic     `json:",inline"`
	ReferencesObservation ReferencesObservation `json:"references_observation,omitempty"`
	ID                    string                `json:"id"`
	TargetID              string                `json:"target_id"`
	Method                string                `json:"method"`
	NodeID                string                `json:"node_id,omitempty"`
	Context               AcquisitionContext    `json:"context"`
	Before                Usage                 `json:"before"`
	Attempted             bool                  `json:"attempted"`
	Outcome               string                `json:"outcome"`
	Reason                string                `json:"reason,omitempty"`
	Params                json.RawMessage       `json:"params,omitempty"`
	Response              json.RawMessage       `json:"response,omitempty"`
	CaptureComplete       bool                  `json:"capture_complete"`
	EvidenceBytes         int                   `json:"evidence_bytes"`
}
type Resolution struct {
	Status     ResolutionStatus       `json:"status"`
	Reason     string                 `json:"reason,omitempty"`
	Identity   *graph.Node            `json:"identity,omitempty"`
	Prepared   *lsp.CallHierarchyItem `json:"prepared,omitempty"`
	Position   *lsp.Position          `json:"position,omitempty"`
	RequestIDs []string               `json:"request_ids"`
}
type MethodOutcome struct {
	Method    string          `json:"method"`
	RequestID string          `json:"request_id"`
	Status    ExpansionStatus `json:"status"`
	Reason    string          `json:"reason,omitempty"`
}
type Expansion struct {
	// Derived scheduler accounting, reconstructed from observations, never persisted.
	completionCandidates *CallCandidates `json:"-"`
	completionCauses     []string        `json:"-"`
	Methods              []MethodOutcome `json:"methods,omitempty"`
	NodeID               string          `json:"node_id"`
	Depth                int             `json:"depth"`
	Status               ExpansionStatus `json:"status"`
	RequestID            string          `json:"request_id,omitempty"`
	Cached               bool            `json:"cached"`
	Reason               string          `json:"reason,omitempty"`
}
type DirectionResult struct {
	Status             ExpansionStatus    `json:"status"`
	Expansions         []Expansion        `json:"expansions"`
	Layers             []graph.SliceLayer `json:"layers"`
	FrontierIDs        []string           `json:"frontier_ids"`
	SuccessfulEmptyIDs []string           `json:"successful_empty_ids"`
	// IdentityOnlyTerminalIDs is not a successful-empty raw facet. It records
	// validated self-only D plus empty CALLS, eligible for bounded incoming work.
	IdentityOnlyTerminalIDs []string `json:"identity_only_terminal_ids,omitempty"`
	StartIDs                []string `json:"start_ids"`
}
type Connection struct {
	From      string            `json:"from,omitempty"`
	To        string            `json:"to,omitempty"`
	Direction string            `json:"direction"`
	Status    string            `json:"status"`
	Reason    string            `json:"reason,omitempty"`
	Path      retainedpath.Path `json:"path"`
	Work      int               `json:"work"`
}
type TargetResult struct {
	Requested  Target          `json:"requested"`
	Resolution Resolution      `json:"resolution"`
	Admission  AdmissionStatus `json:"admission"`
	Outgoing   DirectionResult `json:"outgoing"`
	Incoming   DirectionResult `json:"incoming"`
	Connection Connection      `json:"connection"`
}

// EdgeObservation links one actual response to its admitted native edge/ranges.
// Cache replay adds membership, never additional observations or support.
type EdgeObservation struct {
	RequestID  string        `json:"request_id"`
	RelationID string        `json:"relation_id"`
	CallSites  []graph.Range `json:"call_sites"`
}

type OmissionReason string

const (
	OmissionNoMatch              OmissionReason = "NO_MATCH"
	OmissionAmbiguousMatch       OmissionReason = "AMBIGUOUS_MATCH"
	OmissionNodeAdmissionBlocked OmissionReason = "NODE_ADMISSION_BLOCKED"
	OmissionInvalidDeclaration   OmissionReason = "INVALID_DECLARATION"
	OmissionRequestFailed        OmissionReason = "REQUEST_FAILED"
	OmissionPreparationFailed    OmissionReason = "PREPARATION_FAILED"
	OmissionRequestBudgetBlocked OmissionReason = "REQUEST_BUDGET_BLOCKED"
)

type Omission struct {
	Reason      OmissionReason `json:"reason"`
	NodeID      string         `json:"node_id,omitempty"`
	Declaration string         `json:"declaration,omitempty"`
	RequestID   string         `json:"request_id,omitempty"`
}

// ReferenceOccurrence is oriented from the returned occurrence to the queried
// symbol. Binding is independent: the location remains observed without it.
type ReferenceOccurrence struct {
	// BindingResolution is the resolution owner's derived status, not a new
	// persisted authority or an interpretation of the free-form Gap cause.
	BindingResolution ResolutionStatus `json:"-"`
	RequestID         string
	Ordinal           int
	SourceURI         string
	SourceRange       graph.Range
	TargetNodeID      string
	BoundSourceNodeID string
	BindingRequests   []string
	Gap               string
}
type DefinitionGap struct {
	RequestID       string
	Ordinal         int
	Reason          string
	BindingRequests []string
}
type Result struct {
	// Derived after path accounting; never another persisted result authority.
	RequestCompletion   *RequestCompletion           `json:"-"`
	References          []ReferenceOccurrence        `json:"references_symbol,omitempty"`
	DefinitionGaps      []DefinitionGap              `json:"definition_gaps,omitempty"`
	Definitions         []graph.DefinitionOccurrence `json:"resolves_to_definition,omitempty"`
	Policy              string                       `json:"policy"`
	PathProjection      string                       `json:"path_projection"`
	Request             Request                      `json:"request"`
	Graph               graph.Result                 `json:"graph"`
	Targets             []TargetResult               `json:"targets"`
	Requests            []RequestRecord              `json:"requests"`
	Supplies            []Supply                     `json:"supplies"`
	EdgeObservations    []EdgeObservation            `json:"edge_observations"`
	Omissions           []Omission                   `json:"omissions,omitempty"`
	Usage               Usage                        `json:"usage"`
	AcquisitionComplete bool                         `json:"acquisition_complete"`
}
