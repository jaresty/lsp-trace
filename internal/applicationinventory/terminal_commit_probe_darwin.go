//go:build lsp_trace_controlled_describe_fixture && lsp_trace_fast_terminal

package applicationinventory

import (
	"context"
	"os"
	"syscall"
	"time"
)

func finitePreparedDescribeFixture() bool {
	if os.Getenv("LSP_TRACE_FIXTURE_FRESH_TERMINAL") != "1" {
		return false
	}
	fault := os.Getenv("LSP_TRACE_FIXTURE_TERMINAL_FAULT")
	return fault == "expired-issuance" || fault == "linked-task-outlives-issuance"
}

func preparedDescribeFault(point string) {
	if os.Getenv("LSP_TRACE_FIXTURE_FRESH_TERMINAL") == "1" && os.Getenv("LSP_TRACE_FIXTURE_TERMINAL_FAULT") == point {
		if point == "after-spent" || point == "after-accepted" {
			if syscall.Kill(os.Getpid(), syscall.SIGKILL) == nil {
				time.Sleep(5 * time.Second) // let Darwin deliver the queued signal before the fallback
			}
		}
		os.Exit(71)
	}
}

func fastTerminalCommitContext(ctx context.Context) context.Context {
	if os.Getenv("LSP_TRACE_FIXTURE_FRESH_TERMINAL") == "1" && os.Getenv("LSP_TRACE_FIXTURE_TERMINAL_FAULT") == "cancel-commit" {
		c, cancel := context.WithCancel(ctx)
		cancel()
		return c
	}
	return ctx
}
