package censusacquisition

import (
	"lsp-trace/internal/lspwire"
	"lsp-trace/sessionruntime"
)

// These closed DTOs retain exact native payload bytes (base64 in JSON). They
// deliberately carry no private opaque runtime objects or restoration authority.
type WorkspaceSupplyEvidence struct {
	Classification  string `json:"classification"`
	SessionID       string `json:"session_id"`
	Generation      uint64 `json:"generation"`
	URI             string `json:"uri"`
	DocumentVersion int    `json:"document_version"`
	Method          string `json:"method"`
	Content         []byte `json:"content"`
	Params          []byte `json:"params"`
}

type WorkspaceNativePair struct {
	SessionID  string                                 `json:"session_id"`
	Generation uint64                                 `json:"generation"`
	Key        lspwire.RequestKey                     `json:"key"`
	Method     string                                 `json:"method"`
	Params     []byte                                 `json:"params"`
	Result     []byte                                 `json:"result"`
	Write      sessionruntime.RequestWriteObservation `json:"write"`
	Read       sessionruntime.ResponseReadObservation `json:"read"`
	Source     *sessionruntime.OwnedDocumentBinding   `json:"source"`
}
