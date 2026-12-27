package censusacquisition

import "lsp-trace/internal/discoveryfilter"

// ReferencedPathAllowed applies only explicit read exclusions. Includes and root
// selection are not read prohibitions. The caller supplies a canonical relative
// path, or a basename only when outside-workspace pattern meaning is unambiguous.
func ReferencedPathAllowed(relative string, excludes []string) (bool, error) {
	if err := discoveryfilter.ValidatePatterns(nil, excludes); err != nil {
		return false, err
	}
	if !validSourceRelativePath(relative) {
		return false, discoveryfilter.ValidatePattern("")
	}
	return selectPath(nil, excludes, relative), nil
}
