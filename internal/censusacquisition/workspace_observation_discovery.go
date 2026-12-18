package censusacquisition

import (
	ac "lsp-trace/internal/acquisition"
)

// WorkspaceDiscoveryObservation is additive. Discovery's historical encoding
// remains unchanged. Receipts describe supplied bytes, not analyzed revisions.
type WorkspaceDiscoveryObservation struct {
	Discovery    Discovery                    `json:"discovery"`
	Files        []SourceFile                 `json:"files"`
	Filters      Filters                      `json:"filters"`
	Limits       DiscoveryLimits              `json:"limits"`
	Sources      []WorkspaceSourceObservation `json:"sources"`
	Dependencies []WorkspaceNativePair        `json:"dependencies"`
	operations   []ac.OperationEvent          // inspection only, never serialized as v1
}
type WorkspaceSourceObservation struct {
	Language string                  `json:"language"`
	Encoding string                  `json:"encoding"`
	Supply   WorkspaceSupplyEvidence `json:"supply"`
}
