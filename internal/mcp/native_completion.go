package mcp

import "lsp-trace/internal/graphprovenance"

// Both public native routes consume the admitted replay report. The graph
// conjunction is explicitly historical and never vetoes REQUEST_SCOPE_V1.
func nativeRequestPartial(opened *graphprovenance.NativeOpened) bool {
	if report := opened.Views.RequestCompletion; report != nil {
		return report.Status != "COMPLETE"
	}
	return !opened.Views.AcquisitionComplete || !opened.Views.Graph.Summary.Complete || opened.Views.Graph.Summary.Truncated
}
