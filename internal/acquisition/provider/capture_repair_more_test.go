package provider

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"lsp-trace/internal/fileuri"
)

// A deterministic deadline/cancel context; no wall-clock sleeps or transport race
// with a simultaneous successful reply is needed to witness a stopped request.
type repairContext struct {
	context.Context
	mu      sync.Mutex
	done    chan struct{}
	stopped error
}

func (c *repairContext) Done() <-chan struct{} { return c.done }
func (c *repairContext) Err() error            { c.mu.Lock(); defer c.mu.Unlock(); return c.stopped }
func (c *repairContext) stop(err error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.stopped == nil {
		c.stopped = err
		close(c.done)
	}
}

func captureRepairMore(t *testing.T) {
	t.Run("canonical-root-policy", func(t *testing.T) {
		if !captureRoot("sub/a:b.go") {
			t.Fatal("R1: canonical portable root rejected")
		}
	})
	t.Run("absolute-enumeration-path", func(t *testing.T) {
		scope, _, _ := captureFixture(t)
		inv, st := runCaptureFixture(t, scope, nil, &captureFake{caps: `{}`})
		inv.Files[0].Path = "/escape.go"
		t.Run("P2-absolute-enumeration-rejection", func(t *testing.T) {
			done := make(chan error, 1)
			go func() { done <- repairReplay(inv, st) }()
			select {
			case err := <-done:
				if err == nil {
					t.Fatal("R1: absolute enumerated path admitted")
				}
			case <-time.After(time.Second):
				t.Fatal("R1: offline replay did not terminate on an absolute enumeration path")
			}
		})
	})
	t.Run("empty-scope-final-cancel", func(t *testing.T) {
		scope, _, _ := captureFixture(t)
		if err := os.Remove(filepath.Join(scope.Workspace, "x.go")); err != nil {
			t.Fatal(err)
		}
		captureCommitFixture(t, scope.Workspace)
		s, err := PrepareCapture(context.Background(), scope, nil, repairPublisher)
		if err != nil {
			t.Fatal(err)
		}
		c := (&captureFake{caps: `{}`}).client(t)
		init, err := c.InitializeObserved(context.Background(), fileuri.FromPath(scope.Workspace))
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		err = s.Execute(ctx, c, init)
		captureCheck(t, "P4-final-cancel-error", func() bool { return errors.Is(err, context.Canceled) })
		captureCheck(t, "P4-final-cancel-phase", func() bool { return s.state.Phase != "queried" })
	})
	t.Run("publication-cannot-be-completed", func(t *testing.T) {
		scope, _, _ := captureFixture(t)
		inv, st := runCaptureFixture(t, scope, nil, &captureFake{caps: `{}`})
		inv.Sources[0].Object = nil
		inv.Sources[0].RetentionError = "controlled store failure"
		st.OpenErrors[0] = "source-not-retained"
		st.OpenAttempted[0] = false
		st.Attempts[0].Reason = "source-not-retained"
		captureCheck(t, "P2-reject-publication-success", func() bool { return repairReplay(inv, st) != nil })
	})
	t.Run("typed-stop-not-text", func(t *testing.T) {
		captureCheck(t, "P4-cancel-text-not-authority", func() bool { return captureStop(errors.New(context.Canceled.Error())) == "" })
		captureCheck(t, "P4-deadline-text-not-authority", func() bool { return captureStop(errors.New(context.DeadlineExceeded.Error())) == "" })
	})
	for _, cause := range []string{"canceled", "deadline-exceeded"} {
		for _, assertion := range []string{"error", "classification", "attempted", "valid-replay", "changed-stop-rejected", "changed-attempt-rejected"} {
			t.Run("inflight/"+cause+"/"+assertion, func(t *testing.T) {
				scope, plan, _ := captureFixture(t)
				s, err := PrepareCapture(context.Background(), scope, plan, repairPublisher)
				if err != nil {
					t.Fatal(err)
				}
				stop := context.Canceled
				if cause == "deadline-exceeded" {
					stop = context.DeadlineExceeded
				}
				ctx := &repairContext{Context: context.Background(), done: make(chan struct{})}
				f := &captureFake{caps: `{"definitionProvider":true}`, noResponse: map[string]bool{"textDocument/definition": true}, afterWrite: func(method string) {
					if method == "textDocument/definition" {
						ctx.stop(stop)
					}
				}}
				c := f.client(t)
				init, err := c.InitializeObserved(context.Background(), fileuri.FromPath(scope.Workspace))
				if err != nil {
					t.Fatal(err)
				}
				err = s.Execute(ctx, c, init)
				a, b := s.Finish(err).Bytes()
				var inv CaptureInvocation
				var st CaptureState
				_ = json.Unmarshal(a, &inv)
				_ = json.Unmarshal(b, &st)
				if len(st.Attempts) == 0 {
					t.Fatal("fixture did not reach a method observation")
				}
				last := &st.Attempts[len(st.Attempts)-1]
				switch assertion {
				case "error":
					if !errors.Is(err, stop) {
						t.Fatalf("R4: typed request error lost: %v", err)
					}
				case "classification":
					captureCheck(t, "P4-attempt-cause", func() bool { return string(last.ContextStop) == cause })
					captureCheck(t, "P4-stop-outcome", func() bool { return last.Outcome == "canceled" })
					captureCheck(t, "P4-state-cause", func() bool { return string(st.ContextStop) == cause })
				case "attempted":
					captureCheck(t, "P4-stop-attempted", func() bool { return last.Attempted })
					captureCheck(t, "P4-stop-method", func() bool { return last.Method == "textDocument/definition" })
					captureCheck(t, "P4-local-not-rpc", func() bool { return last.ErrorCode == nil })
					captureCheck(t, "P4-local-no-result", func() bool { return len(last.Result) == 0 })
				case "valid-replay":
					if err := repairReplay(inv, st); err != nil {
						t.Fatalf("R4: valid local stop rejected: %v", err)
					}
				case "changed-stop-rejected":
					last.ContextStop = "canceled"
					if cause == "canceled" {
						last.ContextStop = "deadline-exceeded"
					}
					if err := repairReplay(inv, st); err == nil {
						t.Fatal("R4: mismatched typed request/state stop admitted")
					}
				case "changed-attempt-rejected":
					last.Attempted = false
					if err := repairReplay(inv, st); err == nil {
						t.Fatal("R4: changed attempted boundary admitted")
					}
				}
			})
		}
	}
	t.Run("roots-positive-offline", func(t *testing.T) {
		for _, mode := range []string{"directory", "direct-file", "prune-file-name", "prune-dot-other-root", "prune-prefix-neighbor"} {
			t.Run(mode, func(t *testing.T) {
				scope, _, raw := captureFixture(t)
				if err := os.Mkdir(filepath.Join(scope.Workspace, "sub"), 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(scope.Workspace, "sub", "x.go"), raw, 0600); err != nil {
					t.Fatal(err)
				}
				captureCommitFixture(t, scope.Workspace)
				switch mode {
				case "directory":
					scope.Roots = []string{"sub"}
				case "direct-file":
					scope.Roots = []string{"sub/x.go"}
				case "prune-file-name":
					scope.PrunedDirectories = []string{"x.go"}
				case "prune-dot-other-root":
					scope.Roots = []string{"sub"}
					scope.PrunedDirectories = []string{"."}
				case "prune-prefix-neighbor":
					scope.PrunedDirectories = []string{"su"}
				}
				s, err := PrepareCapture(context.Background(), scope, nil, repairPublisher)
				if err != nil {
					t.Fatal(err)
				}
				c := (&captureFake{caps: `{}`}).client(t)
				init, err := c.InitializeObserved(context.Background(), fileuri.FromPath(scope.Workspace))
				if err != nil {
					t.Fatal(err)
				}
				err = s.Execute(context.Background(), c, init)
				a, b := s.Finish(err).Bytes()
				if err := os.RemoveAll(scope.Workspace); err != nil {
					t.Fatal(err)
				}
				if _, _, err := ReplayCapture(a, b); err != nil {
					t.Fatalf("R1: lexical enumerator policy rejected offline: %v", err)
				}
			})
		}
	})
	t.Run("raw-extension-bytes", func(t *testing.T) {
		scope, _, _ := captureFixture(t)
		raw := `[ { "name" : "F", "kind" : 12, "range":{"start":{"line":0,"character":0},"end":{"line":0,"character":1}}, "selectionRange":{"start":{"line":0,"character":0},"end":{"line":0,"character":1}}, "flat" : "opaque", "Name": {}, "data" : [ 1, 2 ] } ]`
		_, st := runCaptureFixture(t, scope, nil, &captureFake{caps: `{"documentSymbolProvider":true}`, result: map[string]string{"textDocument/documentSymbol": raw}})
		captureCheck(t, "P2-original-result-bytes", func() bool { return string(st.Attempts[0].Result) == raw })
		captureCheck(t, "P1-opaque-nonempty", func() bool { return st.Attempts[0].Outcome == "nonempty" })
	})
	t.Run("real-rpc-empty-result", func(t *testing.T) {
		scope, plan, _ := captureFixture(t)
		inv, st := runCaptureFixture(t, scope, plan, &captureFake{caps: `{"definitionProvider":true}`, rpc: map[string]bool{"textDocument/definition": true}})
		var a *CaptureAttempt
		for i := range st.Attempts {
			if st.Attempts[i].Method == "textDocument/definition" {
				a = &st.Attempts[i]
			}
		}
		captureCheck(t, "P4-rpc-outcome", func() bool { return a.Outcome == "rpc-error" })
		captureCheck(t, "P2-rpc-result-length", func() bool { return len(a.Result) == 0 })
		captureCheck(t, "P4-rpc-code-present", func() bool { return a.ErrorCode != nil })
		captureCheck(t, "P4-rpc-code-value", func() bool { return *a.ErrorCode == -32603 })
		captureCheck(t, "P2-rpc-replay", func() bool { return repairReplay(inv, st) == nil })
	})
	// A failure string resembling cancellation must remain a client/transport error.
	t.Run("result-null-vs-empty", func(t *testing.T) {
		scope, plan, _ := captureFixture(t)
		inv, st := runCaptureFixture(t, scope, plan, &captureFake{caps: `{"definitionProvider":true}`, rpc: map[string]bool{"textDocument/definition": true}})
		for i := range st.Attempts {
			a := &st.Attempts[i]
			if a.Method == "textDocument/definition" {
				a.Result = []byte("null")
			}
		}
		captureCheck(t, "P2-reject-error-null", func() bool { return repairReplay(inv, st) != nil })
	})
	t.Run("mandatory-nested-range", func(t *testing.T) {
		raw := captureItem("file:///x")
		for _, bad := range []string{"null", "false", "-1", "1.5"} {
			t.Run(bad, func(t *testing.T) {
				payload := "[" + strings.Replace(raw, `"line":1`, `"line":`+bad, 1) + "]"
				if captureOutcome(CaptureAttempt{Method: "textDocument/prepareCallHierarchy", Result: []byte(payload)}) != "invalid-result" {
					t.Fatal("R6: invalid nested coordinate accepted")
				}
			})
		}
	})
}
