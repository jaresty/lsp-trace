package sessionruntime

import (
	"bytes"
	"encoding/json"
)

// Ordinary readiness decodes the provider's original initialize response once.
// Keep string/null acceptance and the field decoder's JSON error semantics.
type privateInitializationEncoding struct {
	Value            string
	Present, Invalid bool
}

func (e *privateInitializationEncoding) UnmarshalJSON(raw []byte) error {
	e.Present = true
	trimmed := bytes.TrimSpace(raw)
	e.Invalid = len(trimmed) == 0 || trimmed[0] != '"'
	return json.Unmarshal(raw, &e.Value)
}

type privateInitializationResult = struct {
	ServerInfo struct {
		Name    string `json:"name"`
		Version string `json:"version"`
	} `json:"serverInfo"`
	Capabilities struct {
		PositionEncoding        privateInitializationEncoding `json:"positionEncoding"`
		CallHierarchyProvider   json.RawMessage               `json:"callHierarchyProvider"`
		DocumentSymbolProvider  json.RawMessage               `json:"documentSymbolProvider"`
		WorkspaceSymbolProvider json.RawMessage               `json:"workspaceSymbolProvider"`
		DefinitionProvider      json.RawMessage               `json:"definitionProvider"`
		ReferencesProvider      json.RawMessage               `json:"referencesProvider"`
	} `json:"capabilities"`
}

func decodeInitialization(raw []byte) (initialized privateInitializationResult, err error) {
	err = json.Unmarshal(raw, &initialized)
	return
}
