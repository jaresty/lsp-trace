package programcadmission

import (
	json "encoding/json"
	graphprovenance "lsp-trace/internal/graphprovenance"
)

// ConstituentReference is a complete local mirror of a validated composite
// constituent. Keeping the mirror in the admission package prevents the
// Program C core from depending directly on the composer while retaining every
// canonical source-binding field.
type ConstituentReference struct {
	Identity, SHA256, SchemaVersion, GraphSHA256, GraphSchemaID               string
	ByteLength, GraphByteLength                                               int
	BytesBase64                                                               string
	SessionID, InvocationID                                                   string
	Generation                                                                uint64
	RevisionCustody                                                           string
	SourcePolicy, WorkspaceURI, AnalyzedVersion                               string
	DependencyCompleteness                                                    string
	CaptureBudget                                                             graphprovenance.CaptureBudgetV2
	Supplies                                                                  []graphprovenance.SupplyReceiptV2
	Captures                                                                  []graphprovenance.Receipt
	Bindings                                                                  []graphprovenance.BindingV2
	Invocation, Seeds, SeedMemberships, Frontier, Diagnostics, Summary, Slice json.RawMessage
}

type CompatibilityReference struct {
	WorkspaceURI, SourceRevision, PositionEncoding       string
	RevisionCustody, AcquisitionSemantics, PrivacyPolicy string
	ServerCommand, ServerVersion, LanguageID             string
	EvidenceSemantics, SensitivityPolicy                 json.RawMessage
}

// CompositeCompleteness retains the composite's conservative completeness
// ceiling without representing it as one native capture.
type CompositeCompleteness struct {
	AllTraversalComplete bool
	AnyTruncated         bool
	WholeWorkspace       bool
	PerInput             []json.RawMessage
}

// CompositeSourceBinding preserves the complete, ordered source bindings for
// a validated composite projection. It remains authority 0 and never forges a
// native Graph Provenance V5 identity.
type CompositeSourceBinding struct {
	CompositeID, CompositeOutputSHA256, ClaimCeiling string
	Authority                                        int
	SourceGraphComplete                              string
	Compatibility                                    CompatibilityReference
	Constituents                                     []ConstituentReference
	Completeness                                     CompositeCompleteness
}
