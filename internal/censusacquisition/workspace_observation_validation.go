package censusacquisition

import (
	"encoding/json"
	"lsp-trace/internal/strictjson"
	wa "lsp-trace/internal/workspaceacquisition"
)

func validateObservationSupply(s WorkspaceSourceObservation, n wa.Namespace) error {
	p := s.Supply
	if p.Classification != "LSP_SUPPLIED" || p.SessionID != n.SessionID || p.Generation != n.Generation || s.Encoding != n.PositionEncoding || s.Language == "" || p.URI == "" || p.DocumentVersion <= 0 || p.Content == nil || strictjson.RejectDuplicates(p.Params) != nil {
		return wa.ErrIdentity
	}
	var wire struct {
		TextDocument struct {
			URI      string `json:"uri"`
			Language string `json:"languageId"`
			Version  int    `json:"version"`
			Text     string `json:"text"`
		} `json:"textDocument"`
		Changes []struct {
			Text string `json:"text"`
		} `json:"contentChanges"`
	}
	if json.Unmarshal(p.Params, &wire) != nil || wire.TextDocument.URI != p.URI || wire.TextDocument.Version != p.DocumentVersion {
		return wa.ErrIdentity
	}
	switch p.Method {
	case "textDocument/didOpen":
		if wire.TextDocument.Language != s.Language || wire.TextDocument.Text != string(p.Content) {
			return wa.ErrIdentity
		}
	case "textDocument/didChange":
		if len(wire.Changes) != 1 || wire.Changes[0].Text != string(p.Content) {
			return wa.ErrIdentity
		}
	default:
		return wa.ErrIdentity
	}
	return nil
}

func observationDigest(s string) bool {
	if len(s) != 71 || s[:7] != "sha256:" {
		return false
	}
	for _, c := range s[7:] {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}
