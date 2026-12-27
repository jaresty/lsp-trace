package graphprovenance

import (
	json "encoding/json"
)

type SupplyMetadata struct {
	SessionID  string          `json:"session_id"`
	Generation uint64          `json:"generation"`
	Version    int             `json:"document_version"`
	Method     string          `json:"method"`
	Params     json.RawMessage `json:"params"`
}

type Receipt struct {
	ID               string          `json:"id"`
	URI              string          `json:"uri"`
	Path             string          `json:"path"`
	Classification   string          `json:"classification"`
	AnalyzedVersion  string          `json:"analyzed_version"`
	Status           string          `json:"status"`
	Content          []byte          `json:"content"`
	CanonicalReceipt []byte          `json:"canonical_receipt"`
	Supply           *SupplyMetadata `json:"supply,omitempty"`
}
