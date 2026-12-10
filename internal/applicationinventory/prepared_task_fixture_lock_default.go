//go:build !darwin || !lsp_trace_controlled_describe_fixture || !lsp_trace_fast_terminal

package applicationinventory

func fixtureStageSmallFolder() bool { return false }

func denseFixtureDiagnosticEnabled() bool { return false }

func preparedTaskFixtureLock(string, string) func() { return func() {} }
