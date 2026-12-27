package censusenumerationprojection

import ()

const (
	SchemaVersion         = "lsp-trace.census-enumeration-projection.v1"
	SelectorPrefix        = "census-enumeration-projections/v1/sha256/"
	MaxFiles              = 10000
	MaxSymbols            = 100000
	MaxCanonicalBytes     = 64 << 20
	MaxIdentityInputBytes = 16 << 20
	// MaxWork is an overflow ceiling, not an independently reachable bound:
	// canonical bytes plus identity bytes and cardinality are bounded below it.
	MaxWork         = 128 << 20
	identityDomain  = "lsp-trace:census-enumeration-symbol-identity:v1"
	workspaceDomain = "lsp-trace:census-workspace:v1"
)
