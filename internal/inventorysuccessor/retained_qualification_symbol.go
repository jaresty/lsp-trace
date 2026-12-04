//go:build (darwin || linux) && (lsp_trace_retained_stage || lsp_trace_retained_native)

package inventorysuccessor

// Qualification wire variants of RetainedBatchQueries. Byte two must be consume.
const (
	RetainedSymbolSelectedError byte = 0x81 + iota
	RetainedSymbolNoSelection
	RetainedSymbolSelectedNonError
)
