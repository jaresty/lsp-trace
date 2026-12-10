//go:build !lsp_trace_controlled_describe_fixture || !lsp_trace_fast_terminal

package inventorysuccessor

func PreparedRouteThreshold() uint64 { return 512 }
func PreparedAuditWindow() uint64    { return FinalAuditWindow }
func fastTerminalForceStream() bool  { return false }
