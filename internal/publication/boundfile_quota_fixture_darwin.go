//go:build darwin && lsp_trace_fast_terminal && lsp_trace_controlled_describe_fixture

package publication

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"golang.org/x/sys/unix"
)

func boundFileQuotaFixture(root *Root, selector, fault string) func() {
	if os.Getenv("LSP_TRACE_FIXTURE_FRESH_TERMINAL") != "1" || os.Getenv("LSP_TRACE_FIXTURE_TERMINAL_FAULT") != fault {
		return func() {}
	}
	control := os.Getenv("LSP_TRACE_FIXTURE_LOCK_CONTROL")
	if control != "" {
		if _, err := os.Stat(filepath.Join(control, "acquired")); err == nil {
			return func() {}
		}
	}
	dir, err := storageFind(root)
	if err != nil || dir == "" {
		panic(fmt.Sprintf("quota witness requires owned ledger: %q %v", dir, err))
	}
	f, err := os.Open(filepath.Join(dir, storageLedgerName))
	if err != nil {
		panic(err)
	}
	if err := unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
		f.Close()
		panic(err)
	}
	before, err := root.ReadSelectorWithAbsence(selector, 65536)
	if err != nil {
		f.Close()
		panic(err)
	}
	start := time.Now()
	var once sync.Once
	stop := make(chan struct{})
	release := func() {
		once.Do(func() {
			elapsed := time.Since(start)
			defer f.Close()
			after, err := root.ReadSelectorWithAbsence(selector, 65536)
			fmt.Fprintf(os.Stderr, "quota seam %s held=%s selected_unchanged=%t bytes=%d sha256=%s\n", fault, elapsed, err == nil && bytes.Equal(before, after), len(after), DigestForTest(after))
			if control == "" && (elapsed < 225*time.Millisecond || elapsed >= 750*time.Millisecond) || err != nil || !bytes.Equal(before, after) {
				panic("quota seam failed held-lock or selected-byte equality")
			}
			close(stop)
		})
	}
	if control != "" {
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
