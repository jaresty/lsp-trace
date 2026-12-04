//go:build (darwin || linux) && lsp_trace_retained_native

package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"golang.org/x/sys/unix"
	"io"
	"os"
	"os/exec"

	is "lsp-trace/internal/inventorysuccessor"
	"lsp-trace/sessionruntime"
)

// Preserve only the existing public refusal class, never the reason, budget
// body, arbitrary stderr, or truncated JSON. An overlong write is discarded.
type hostedRefusalStatus struct {
	b        [4096]byte
	n        int
	overflow bool
}

func (s *hostedRefusalStatus) Write(p []byte) (int, error) {
	n := copy(s.b[s.n:], p)
	s.n += n
	s.overflow = s.overflow || n != len(p)
	return len(p), nil
}
func (s *hostedRefusalStatus) label() string {
	var v struct{ Schema, Status string }
	if !s.overflow && json.Unmarshal(s.b[:s.n], &v) == nil && v.Schema == "lsp-trace.census-owner-refusal.v1" {
		switch v.Status {
		case "REFUSED_OR_UNCERTAIN", "STORAGE_CAPACITY_REFUSED_OR_UNCERTAIN", "PAUSED_BUDGET_SHORTFALL":
			return v.Status
		}
	}
	return "unobserved"
}

// An unlinked 0600 file holds at most one fixed-size observation from the
// instrumented CLI. Reading with ReadAt after Wait never waits for EOF from
// a descendant. This is not a status/inspection request or another purchase.
func attachHostedRetainedStage(cmd *exec.Cmd) *os.File {
	f, err := os.CreateTemp("", "retained-stage-*")
	if err != nil {
		return nil
	}
	if os.Remove(f.Name()) != nil {
		f.Close()
		return nil
	}
	var token [is.RetainedQualificationBindingBytes]byte
	if _, err = rand.Read(token[:]); err != nil {
		f.Close()
		return nil
	}
	if n, err := f.WriteAt(token[:], 0); err != nil || n != len(token) {
		f.Close()
		return nil
	}
	var st unix.Stat_t
	if unix.Fstat(int(f.Fd()), &st) != nil {
		f.Close()
		return nil
	}
	proof := is.RetainedQualificationProof(token, uint64(st.Dev), uint64(st.Ino))
	cmd.ExtraFiles = []*os.File{f}
	cmd.Env = append(cmd.Environ(), is.RetainedQualificationBinding+"="+hex.EncodeToString(proof[:]))
	return f
}

func hostedRetainedStage(f *os.File) string {
	if f == nil {
		return "unobserved"
	}
	var b [3]byte
	n, err := f.ReadAt(b[:], is.RetainedQualificationBindingBytes)
	if n != 2 || err != io.EOF {
		return "unobserved"
	}
	if b[1] == byte(sessionruntime.PrivateDiscoveryConsume) {
		const prefix = "execute-query-callback-entered/consume/document-symbol-"
		switch b[0] {
		case is.RetainedSymbolSelectedError:
			return prefix + "selected-error"
		case is.RetainedSymbolNoSelection:
			return prefix + "no-selected-response"
		case is.RetainedSymbolSelectedNonError:
			return prefix + "selected-non-error-call-failed"
		}
	}
	var phase string
	switch b[0] {
	case is.RetainedBatchExecute:
		phase = "execute-before-query-callback"
	case is.RetainedBatchQueries:
		phase = "execute-query-callback-entered"
	case is.RetainedBatchAfterQueries:
		phase = "execute-after-queries-returned"
	}
	if phase != "" {
		if b[1] == 0 {
			return phase + "/refusal-unavailable"
		}
		if stage, err := sessionruntime.PrivateDiscoveryRefusalStage(b[1]).MarshalJSON(); err == nil {
			return phase + "/" + string(stage[1:len(stage)-1])
		}
	}
	if b[1] == 0 {
		switch b[0] {
		case is.RetainedBatchInput:
			return "input-refused"
		case is.RetainedBatchComplete:
			return "discovery-completion-refused"
		case is.RetainedBatchMaterialize:
			return "retained-materialization-refused"
		case is.RetainedBatchResult:
			return "batch-result-returned"
		}
	}
	return "unobserved"
}
