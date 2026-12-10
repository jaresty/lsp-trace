//go:build (linux || darwin) && !(darwin && lsp_trace_fast_terminal && lsp_trace_controlled_describe_fixture)

package publication

func boundFileQuotaFixture(*Root, string, string) func() { return func() {} }
