//go:build !lsp_trace_controlled_describe_fixture || !lsp_trace_fast_terminal

package applicationinventory

import "context"

func preparedDescribeFault(string) {}

func finitePreparedDescribeFixture() bool { return false }

func fastTerminalCommitContext(ctx context.Context) context.Context { return ctx }
