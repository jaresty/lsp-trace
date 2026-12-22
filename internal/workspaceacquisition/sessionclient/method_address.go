package sessionclient

import (
	"encoding/json"
	"net/url"
	"path/filepath"

	"lsp-trace/internal/lsp"
	wa "lsp-trace/internal/workspaceacquisition"
)

// methodAddress validates only the method's source-address syntax. It performs
// no filesystem lookup and does not classify scope or grant source authority.
// In particular, malformed parameters must not become a source-registry miss
// that a scope-boundary handler could mistake for a legitimate external source.
func methodAddress(method string, raw json.RawMessage) (string, error) {
	uri, err := methodSourceAddress(method, raw)
	if err != nil {
		return "", err
	}
	u, err := url.Parse(uri)
	if err != nil || u.Scheme != "file" || u.Host != "" || u.User != nil || u.Opaque != "" || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.RawFragment != "" || !filepath.IsAbs(u.Path) {
		return "", wa.ErrIdentity
	}
	canonical := (&url.URL{Scheme: "file", Path: filepath.ToSlash(filepath.Clean(filepath.FromSlash(u.Path)))}).String()
	if uri != canonical {
		return "", wa.ErrIdentity
	}
	return uri, nil
}

// methodSourceAddress checks parameter structure without resolving its address.
// Callers must additionally apply their local or retained URI admission.
func methodSourceAddress(method string, raw json.RawMessage) (string, error) {
	var address struct {
		URI          string                      `json:"uri"`
		TextDocument *lsp.TextDocumentIdentifier `json:"textDocument"`
		Item         *lsp.CallHierarchyItem      `json:"item"`
	}
	if json.Unmarshal(raw, &address) != nil {
		return "", wa.ErrIdentity
	}
	var uri string
	switch method {
	case "source/prepareDocument":
		if address.TextDocument != nil || address.Item != nil {
			return "", wa.ErrIdentity
		}
		uri = address.URI
	case "textDocument/documentSymbol", "textDocument/prepareCallHierarchy", "textDocument/definition", "textDocument/references":
		if address.TextDocument == nil || address.Item != nil || address.URI != "" {
			return "", wa.ErrIdentity
		}
		uri = address.TextDocument.URI
	case "callHierarchy/incomingCalls", "callHierarchy/outgoingCalls":
		if address.Item == nil || address.TextDocument != nil || address.URI != "" {
			return "", wa.ErrIdentity
		}
		uri = address.Item.URI
	default:
		return "", wa.ErrIdentity
	}
	return uri, nil
}
