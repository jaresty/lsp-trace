package sessionclient

import (
	"lsp-trace/internal/fileuri"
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

// SourceMethodAddressRetained admits recorded method addresses without treating
// foreign URI paths as host-local paths. It returns the original URI unchanged
// and grants no source permission or provider execution authority.
func SourceMethodAddressRetained(method string, raw []byte) (string, error) {
	if strictjson.RejectDuplicates(raw) != nil {
		return "", wa.ErrIdentity
	}
	uri, err := methodSourceAddress(method, raw)
	if err != nil {
		return "", err
	}
	if _, err := fileuri.RetainedURIPath(uri); err != nil {
		return "", wa.ErrIdentity
	}
	return uri, nil
}
