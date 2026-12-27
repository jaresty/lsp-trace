package inventory

import (
	graph "lsp-trace/internal/graph"
	sourceobject "lsp-trace/internal/sourceobject"
)

// DiscoveryRequest selects retained graph identities, not provider names or
// inferred features. Name is exact and case-sensitive. File is an exact URI or
// workspace-relative slash path. Position is zero-based in PositionEncoding,
// requires File, and must fall in the retained range (half-open except points).
// Empty Name enumerates all identities, optionally restricted by File/Position.
type DiscoveryRequest struct {
	Name     string
	File     string
	Position *graph.Position `json:",omitempty"`
	Page     PageRequest
}

// RelationsRequest selects one explicitly named evidence kind. Kind is graph or
// observations; Direction is incoming, outgoing or both. NodeIDs is a nonempty
// set of exact Discovery identities, never a list of names. Duplicate IDs are
// normalized away. Page.Size is navigation only; there is no truncation cap.
type RelationsRequest struct {
	NodeIDs   []string
	Direction string
	Kind      string
	Page      PageRequest
}

// RelationshipSymbol is a reader-owned, self-contained identity/location view.
// NodeID is empty for a provider-reported endpoint not bound by this projection.
// A retained source reference is metadata, NOT a source-content or analyzed-
// version verification. Raw opaque provider data stays in Observation.RawEntry.
type RelationshipSymbol struct {
	NodeID         string `json:",omitempty"`
	Name           string
	Kind           int
	Detail         string `json:",omitempty"`
	URI            string
	Range          graph.Range
	SelectionRange graph.Range
	SourceBinding  string
	Source         *sourceobject.Identity `json:",omitempty"`
}

type DiscoveryView struct {
	Availability     string
	Reason           string `json:",omitempty"`
	PositionEncoding string
	Matches          int
	Ambiguous        bool
	Candidates       []RelationshipSymbol
	Qualification    string
}

// RetainedCallRelation preserves one edge, including its occurrence ordinal in
// the retained graph. Similar displayed endpoints never coalesce distinct rows.
type RetainedCallRelation struct {
	RelationID        string
	OccurrenceOrdinal int
	ExecutionBundleID string `json:",omitempty"`
	Caller            RelationshipSymbol
	Callee            RelationshipSymbol
	CallSites         []graph.Range
	SiteURI           string
	Evidence          []RelationEvidence
	Qualification     string
}

type RelationEvidence struct {
	ExecutionID string
	CallSites   []graph.Range
}

type RelationshipRow struct {
	Kind        string
	Graph       *RetainedCallRelation    `json:",omitempty"`
	Observation *ProviderCallObservation `json:",omitempty"`
}

type RelationsView struct {
	Availability     string
	Reason           string `json:",omitempty"`
	Kind             string
	Direction        string
	PositionEncoding string
	Selected         []RelationshipSymbol
	Rows             []RelationshipRow
	Summary          RelationshipSummary
	Qualification    string
}

// Counts cover all matching rows/uses, not the current page or the repository.
// Existing View.Coverage remains the run-wide source accounting denominator.
type RelationshipSummary struct {
	Denominator   string
	SelectedNodes int
	MatchingRows  int
	Directions    []RelationshipDirectionSummary
}

type RelationshipDirectionSummary struct {
	Node                 RelationshipSymbol
	Direction            string
	State                string
	RetainedRelations    int
	OperationUses        int
	LocalUses            int
	UniqueExecutions     int
	ObservationEntries   int // Original entries counted once per execution in this node/direction.
	ObservedNonemptyUses int
	SuccessfulEmptyUses  int
	UnavailableUses      int
	PartialUses          int
	UnknownUses          int
	Uses                 []RelationshipUse
	Expansions           []RelationshipExpansion
}

type RelationshipUse struct {
	ExecutionID     string
	UseID           string
	TargetID        string
	Kind            string // OPERATION or LOCAL; no synthetic execution is created for a local use.
	Ordinal         int
	Disposition     string
	Method          string
	State           string
	Outcome         string
	Reason          string `json:",omitempty"`
	CaptureComplete bool
	EntryCount      *int `json:",omitempty"`
}

type RelationshipExpansion struct {
	TargetID    string
	Depth       int
	Status      string
	Reason      string `json:",omitempty"`
	ExecutionID string `json:",omitempty"`
	Cached      bool
	Methods     []RelationshipMethod
}

type RelationshipMethod struct {
	Method      string
	ExecutionID string
	Status      string
	Reason      string `json:",omitempty"`
}
