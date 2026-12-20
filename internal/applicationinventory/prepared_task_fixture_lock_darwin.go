//go:build lsp_trace_controlled_describe_fixture && lsp_trace_fast_terminal

package applicationinventory

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"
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
	var once sync.Once
	stop := make(chan struct{})
	release := func() {
		once.Do(func() {
			f.Close()
			close(stop)
			fmt.Fprintf(os.Stderr, "fixture lock released %s after %s\n", fault, time.Since(start))
		})
	}
	if control := os.Getenv("LSP_TRACE_FIXTURE_LOCK_CONTROL"); control != "" {
		if err := os.WriteFile(filepath.Join(control, "acquired"), []byte(fault), 0600); err != nil {
			panic(err)
		}
		go func() {
			for {
				if _, err := os.Stat(filepath.Join(control, "release")); err == nil {
					release()
					return
				}
				select {
				case <-stop:
					return
				case <-time.After(time.Millisecond):
				}
			}
		}()
	}
	return release
}
