//go:build lsp_trace_controlled_describe_fixture && lsp_trace_fast_terminal

package applicationinventory

import (
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"time"
)

func fixtureStageSmallFolder() bool {
	return os.Getenv("LSP_TRACE_FIXTURE_FRESH_TERMINAL") == "1" && os.Getenv("LSP_TRACE_FIXTURE_TERMINAL_FAULT") == "staged-reset"
}

func denseFixtureDiagnosticEnabled() bool { return os.Getenv("DENSE_GROUP_DECISION_DIAGNOSTIC") == "1" }

func preparedTaskFixtureLock(dir, fault string) func() {
	if os.Getenv("LSP_TRACE_FIXTURE_FRESH_TERMINAL") != "1" || os.Getenv("LSP_TRACE_FIXTURE_TERMINAL_FAULT") != fault {
		return func() {}
	}
	f, err := os.OpenFile(filepath.Join(dir, ".lsp-trace-candidate-publication.lock"), os.O_RDWR|os.O_CREATE, 0600)
	if err != nil {
		panic(err)
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		f.Close()
		panic(err)
	}
	start := time.Now()
	fmt.Fprintf(os.Stderr, "fixture lock acquired %s at %s\n", fault, start.Format(time.RFC3339Nano))
	return func() {
		f.Close()
		fmt.Fprintf(os.Stderr, "fixture lock released %s after %s\n", fault, time.Since(start))
	}
}
