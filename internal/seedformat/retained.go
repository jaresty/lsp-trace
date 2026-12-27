package seedformat

import (
	fileuri "lsp-trace/internal/fileuri"
)

// ValidateRetained applies the same semantic and coordinate contract as Validate,
// but validates recorded path spellings independently of the current host. It
// performs no filesystem access and does not authorize Translate or acquisition.
func ValidateRetained(file File, workspace string) error {
	return validate(file, workspace, func(root string) bool { _, err := fileuri.RetainedRoot(root); return err == nil }, fileuri.RetainedSeedPath)
}
