//go:build lsp_trace_controlled_describe_fixture && lsp_trace_fast_terminal

package inventorysuccessor

import "os"

// Restrict the smaller route to the named fresh terminal fixture. Other
// controlled tests (including the 513 opt-in) retain the default policy.
func fastTerminalForceStream() bool { return os.Getenv("LSP_TRACE_FIXTURE_FRESH_TERMINAL") == "1" }
func PreparedRouteThreshold() uint64 {
	if fastTerminalForceStream() {
		return 3
	}
	return 512
}
func PreparedAuditWindow() uint64 {
	if fastTerminalForceStream() {
		return 2
	}
	return FinalAuditWindow
}
