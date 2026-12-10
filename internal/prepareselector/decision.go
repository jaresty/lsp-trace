// Package prepareselector classifies a fully decoded direct-root prepare reply.
package prepareselector

import "lsp-trace/internal/lsp"

type Decision uint8

const (
	NoItem Decision = iota
	SingletonMatch
	SingletonMismatch
	Multiple
)

// Decide tests identity only for a singleton; duplicate items remain multiple.
func Decide(items []lsp.CallHierarchyItem, match func(lsp.CallHierarchyItem) bool) Decision {
	switch len(items) {
	case 0:
		return NoItem
	case 1:
		if match(items[0]) {
			return SingletonMatch
		}
		return SingletonMismatch
	default:
		return Multiple
	}
}
