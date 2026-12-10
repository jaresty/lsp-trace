//go:build !darwin || !lsp_trace_controlled_describe_fixture || !lsp_trace_fast_terminal

package applicationinventory

func preparedTaskFixtureLock(string, string) func() { return func() {} }
