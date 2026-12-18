package sessionclient

import (
	"lsp-trace/internal/strictjson"
	wa "lsp-trace/internal/workspaceacquisition"
)

// SourceMethodAddress exposes the same strict syntax check to offline replay.
func SourceMethodAddress(method string, raw []byte) (string, error) {
	if strictjson.RejectDuplicates(raw) != nil {
		return "", wa.ErrIdentity
	}
	return methodAddress(method, raw)
}
