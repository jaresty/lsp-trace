//go:build (darwin || linux) && !lsp_trace_retained_stage

package inventorysuccessor

const retainedQualificationEnabled = false

// Inlined away in ordinary binaries. No descriptor or environment access.
func recordRetainedQualification(byte, error) {}
func recordRetainedOutcomes(error, error)     {}
