//go:build lsp_trace_controlled_describe_fixture

package sessionruntime

import (
	"net/url"
	"path/filepath"
	"runtime"
	"sync"
)

type PartitionSourceQuote struct {
	Member, Caller string
	Limit          int
	Cap            uint64
}

var partitionTrace struct {
	sync.Mutex
	workspace string
	quotes    []PartitionSourceQuote
}

func ObservePartitionQuotes(workspace string) func() []PartitionSourceQuote {
	partitionTrace.Lock()
	partitionTrace.workspace = workspace
	partitionTrace.quotes = nil
	partitionTrace.Unlock()
	return func() []PartitionSourceQuote {
		partitionTrace.Lock()
		defer partitionTrace.Unlock()
		out := partitionTrace.quotes
		partitionTrace.workspace = ""
		partitionTrace.quotes = nil
		return out
	}
}
func tracePartitionSourceQuote(uri string, n int, cap uint64) {
	partitionTrace.Lock()
	defer partitionTrace.Unlock()
	u, e := url.Parse(uri)
	if e != nil || partitionTrace.workspace == "" || filepath.Dir(u.Path) != partitionTrace.workspace || len(partitionTrace.quotes) >= 64 {
		return
	}
	var pcs [12]uintptr
	k := runtime.Callers(2, pcs[:])
	frames := runtime.CallersFrames(pcs[:k])
	caller := ""
	for {
		f, more := frames.Next()
		caller += " " + f.Function
		if !more {
			break
		}
	}
	partitionTrace.quotes = append(partitionTrace.quotes, PartitionSourceQuote{filepath.Base(u.Path), caller, n, cap})
}
