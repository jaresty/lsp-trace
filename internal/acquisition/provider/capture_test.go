package provider

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"

	"lsp-trace/internal/fileuri"
	"lsp-trace/internal/jsonrpc"
	"lsp-trace/internal/lsp"
	"lsp-trace/internal/sourceobject"
)

func captureFixture(t *testing.T) (Scope, *CapturePlan, []byte) {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	raw := []byte("package p\nfunc F() {}\n")
	if err := os.WriteFile(filepath.Join(root, "x.go"), raw, 0600); err != nil {
		t.Fatal(err)
	}
	captureCommitFixture(t, root)
	yes := true
	return Scope{Workspace: root, Roots: []string{"."}}, &CapturePlan{Version: CapturePlanVersion, DownDepth: 1, UpDepth: 1, Queries: []CaptureQuery{{Path: "x.go", Digest: digest(raw), ByteLength: uint64(len(raw)), Encoding: "utf-16", Position: lsp.Position{Line: 1, Character: 5}, Definition: true, References: true, IncludeDeclaration: &yes, Prepare: true, Incoming: true, Outgoing: true}}}, raw
}

type captureFake struct {
	mu        sync.Mutex
	methods   []string
	params    [][]byte
	caps      string
	result    map[string]string
	resultFor func(string, json.RawMessage) string
	rpc       map[string]bool
	rpcCode   int
	// supplyProhibited marks a fixture whose input cannot be supplied as UTF-8.
	supplyProhibited bool
	beforeOpen       func()
	rawInit          string
	failMethod       string
	failError        error
	afterWrite       func(string)
	beforeWrite      func(string)
	noResponse       map[string]bool
}

func (f *captureFake) client(t *testing.T) *lsp.Client {
	t.Helper()
	a, b := net.Pipe()
	conn := jsonrpc.New(a, captureFailWriter{a, f.failMethod, f.afterWrite, f.failError, f.beforeWrite})
	t.Cleanup(func() { _ = a.Close(); _ = b.Close(); <-conn.Done() })
	go func() {
		r := bufio.NewReader(b)
		for {
			n := 0
			for {
				line, err := r.ReadString('\n')
				if err != nil {
					return
				}
				if line == "\r\n" {
					break
				}
				if strings.HasPrefix(line, "Content-Length: ") {
					n, _ = strconv.Atoi(strings.TrimSpace(strings.TrimPrefix(line, "Content-Length: ")))
				}
			}
			raw := make([]byte, n)
			if _, err := io.ReadFull(r, raw); err != nil {
				return
			}
			var m struct {
				ID     json.RawMessage `json:"id"`
				Method string          `json:"method"`
				Params json.RawMessage `json:"params"`
			}
			if json.Unmarshal(raw, &m) != nil {
				return
			}
			f.mu.Lock()
			f.methods = append(f.methods, m.Method)
			f.params = append(f.params, append([]byte(nil), m.Params...))
			f.mu.Unlock()
			if m.Method == "textDocument/didOpen" && f.beforeOpen != nil {
				f.beforeOpen()
			}
			if len(m.ID) == 0 || f.noResponse[m.Method] {
				continue
			}
			result := "null"
			if m.Method == "initialize" {
				result = `{"capabilities":` + f.caps + `}`
				if f.rawInit != "" {
					result = f.rawInit
				}
			} else if f.resultFor != nil {
				result = f.resultFor(m.Method, m.Params)
			} else if v, ok := f.result[m.Method]; ok {
				result = v
			}
			response := fmt.Sprintf(`{"jsonrpc":"2.0","id":%s,"result":%s}`, m.ID, result)
			if f.rpc[m.Method] {
				code := f.rpcCode
				if code == 0 {
					code = -32603
				}
				response = fmt.Sprintf(`{"jsonrpc":"2.0","id":%s,"error":{"code":%d,"message":"controlled method error"}}`, m.ID, code)
			}
			if _, err := fmt.Fprintf(b, "Content-Length: %d\r\n\r\n%s", len(response), response); err != nil {
				return
			}
		}
	}()
	return lsp.NewClient(conn)
}

type captureFailWriter struct {
	io.Writer
	method      string
	afterWrite  func(string)
	failure     error
	beforeWrite func(string)
}

func (w captureFailWriter) Write(raw []byte) (int, error) {
	if w.beforeWrite != nil {
		var m struct {
			Method string `json:"method"`
		}
		parts := strings.SplitN(string(raw), "\r\n\r\n", 2)
		if len(parts) == 2 {
			_ = json.Unmarshal([]byte(parts[1]), &m)
			w.beforeWrite(m.Method)
		}
	}
	if w.method != "" && strings.Contains(string(raw), `"method":"`+w.method+`"`) {
		if w.failure != nil {
			return 0, w.failure
		}
		return 0, errors.New("controlled write failure")
	}
	n, err := w.Writer.Write(raw)
	if err == nil && w.afterWrite != nil {
		var m struct {
			Method string `json:"method"`
		}
		parts := strings.SplitN(string(raw), "\r\n\r\n", 2)
		if len(parts) == 2 {
			_ = json.Unmarshal([]byte(parts[1]), &m)
			w.afterWrite(m.Method)
		}
	}
	return n, err
}

func captureItem(uri string) string {
	return fmt.Sprintf(`{"name":"F","kind":12,"uri":%q,"range":{"start":{"line":1,"character":0},"end":{"line":1,"character":11}},"selectionRange":{"start":{"line":1,"character":5},"end":{"line":1,"character":6}},"data":{"opaque":[1,{"keep":"yes"}]},"extension":true}`, uri)
}
func runCaptureFixture(t *testing.T, scope Scope, plan *CapturePlan, f *captureFake) (CaptureInvocation, CaptureState) {
	t.Helper()
	s, err := PrepareCapture(context.Background(), scope, plan, repairPublisher)
	if err != nil {
		t.Fatal(err)
	}
	beforeSupply, sawSupply := true, false
	priorWrite := f.beforeWrite
	f.beforeWrite = func(method string) {
		if method == "textDocument/didOpen" {
			sawSupply = true
			beforeSupply = s.invocation.GitBefore.Status == "clean" && len(s.bodies) >= len(s.invocation.Sources) && len(s.bodies) != 0
		}
		if priorWrite != nil {
			priorWrite(method)
		}
	}
	c := f.client(t)
	init, initErr := c.InitializeObserved(context.Background(), fileuri.FromPath(scope.Workspace))
	executeErr := s.Execute(context.Background(), c, init)
	r := s.Finish(errors.Join(initErr, executeErr))
	inv, state := r.Bytes()
	var i CaptureInvocation
	var st CaptureState
	if err := json.Unmarshal(inv, &i); err != nil {
		t.Fatal("fixture record decode:", err)
	}
	if err := json.Unmarshal(state, &st); err != nil {
		t.Fatal("fixture record decode:", err)
	}
	if !f.supplyProhibited && !f.rpc["initialize"] {
		t.Run("P1-source-before-supply", func(t *testing.T) {
			if !sawSupply {
				t.Fatal("fixture missing expected DidOpen witness; ordering not evaluated")
			}
			if !beforeSupply {
				t.Fatal("P1-source-before-supply: FAIL")
			}
			t.Log("P1-source-before-supply: PASS")
		})
	}
	captureCheck(t, "P2-producer-replay", func() bool { _, _, err := ReplayCapture(inv, state); return err == nil })
	return i, st
}
func TestCaptureCapabilityMatrix(t *testing.T) {
	for mask := 0; mask < 16; mask++ {
		t.Run(fmt.Sprintf("capabilities-%02d", mask), func(t *testing.T) {
			scope, plan, _ := captureFixture(t)
			caps := map[string]bool{}
			keys := []string{"documentSymbolProvider", "definitionProvider", "referencesProvider", "callHierarchyProvider"}
			for bit, k := range keys {
				caps[k] = mask&(1<<bit) != 0
			}
			raw, _ := json.Marshal(caps)
			item := captureItem(fileuri.FromPath(filepath.Join(scope.Workspace, "x.go")))
			f := &captureFake{caps: string(raw), result: map[string]string{"textDocument/prepareCallHierarchy": "[" + item + "]"}}
			inv, st := runCaptureFixture(t, scope, plan, f)
			captureCheck(t, "P1-source-count", func() bool { return len(inv.Sources) == 1 })
			captureCheck(t, "P1-source-object", func() bool { return inv.Sources[0].Object != nil })
			count := 0
			for _, a := range st.Attempts {
				if a.Reason == "" {
					count++
				}
			}
			expected := 0
			for bit := 0; bit < 3; bit++ {
				if mask&(1<<bit) != 0 {
					expected++
				}
			}
			if mask&8 != 0 {
				expected += 3
			}
			captureCheck(t, "P1-request-count", func() bool { return count == expected })
			f.mu.Lock()
			defer f.mu.Unlock()
			actual := 0
			for _, m := range f.methods {
				if m != "initialize" && m != "initialized" && m != "textDocument/didOpen" {
					actual++
				}
			}
			captureCheck(t, "P1-wire-count", func() bool { return actual == expected })
		})
	}
}
func TestCaptureMethodOutcomes(t *testing.T) {
	uri := "file:///selected/x.go"
	item := captureItem(uri)
	location := `{"uri":"file:///outside/not-read.go","range":{"start":{"line":0,"character":0},"end":{"line":0,"character":1}}}`
	symbol := `{"name":"F","kind":12,"range":{"start":{"line":0,"character":0},"end":{"line":0,"character":1}},"selectionRange":{"start":{"line":0,"character":0},"end":{"line":0,"character":1}}}`
	samples := map[string]string{"textDocument/documentSymbol": "[" + symbol + "]", "textDocument/definition": location, "textDocument/references": "[" + location + "]", "textDocument/prepareCallHierarchy": "[" + item + "]", "callHierarchy/incomingCalls": `[{"from":` + item + `,"fromRanges":[]}]`, "callHierarchy/outgoingCalls": `[{"to":` + item + `,"fromRanges":[]}]`}
	for method, nonempty := range samples {
		for name, raw := range map[string]string{"null": "null", "empty": "[]", "nonempty": nonempty, "malformed": `{"bad":true}`} {
			t.Run(method+"/"+name, func(t *testing.T) {
				want := name
				if name == "null" {
					want = "empty"
				}
				if name == "malformed" {
					want = "invalid-result"
				}
				if got := captureOutcome(CaptureAttempt{Method: method, Result: []byte(raw)}); got != want {
					t.Fatalf("outcome=%s want=%s", got, want)
				}
			})
		}
	}
	t.Run("definition-links", func(t *testing.T) {
		raw := `[{"targetUri":"file:///outside","targetRange":{"start":{"line":0,"character":0},"end":{"line":0,"character":1}},"targetSelectionRange":{"start":{"line":0,"character":0},"end":{"line":0,"character":1}}}]`
		if got := captureOutcome(CaptureAttempt{Method: "textDocument/definition", Result: []byte(raw)}); got != "nonempty" {
			t.Fatalf("legal definition link=%s", got)
		}
	})
	for name, raw := range map[string]string{"unsupported": "false", "unadvertised": "", "unknown": "null", "supported": "{}"} {
		t.Run("support/"+name, func(t *testing.T) {
			caps := `{"capabilities":{}}`
			if raw != "" {
				caps = `{"capabilities":{"definitionProvider":` + raw + `}}`
			}
			if got := CaptureSupport([]byte(caps), "definitionProvider"); got != name {
				t.Fatalf("support=%s want=%s", got, name)
			}
		})
	}
	for _, method := range []string{"textDocument/documentSymbol", "textDocument/references", "textDocument/prepareCallHierarchy"} {
		t.Run(method+"/rpc-error", func(t *testing.T) {
			scope, plan, raw := captureFixture(t)
			selectedURI := fileuri.FromPath(filepath.Join(scope.Workspace, "x.go"))
			prepared := captureItem(selectedURI)
			f := &captureFake{
				caps: `{"documentSymbolProvider":true,"definitionProvider":true,"referencesProvider":true,"callHierarchyProvider":true}`,
				result: map[string]string{
					"textDocument/documentSymbol":       "[" + symbol + "]",
					"textDocument/definition":           location,
					"textDocument/references":           "[]",
					"textDocument/prepareCallHierarchy": "[" + prepared + "]",
					"callHierarchy/incomingCalls":       "[]",
					"callHierarchy/outgoingCalls":       "[]",
				},
				rpc: map[string]bool{method: true},
			}
			inv, st := runCaptureFixture(t, scope, plan, f)
			// Build the expected wire object independently of the captured params.
			wantParams := fmt.Sprintf(`{"textDocument":{"uri":%q},"position":{"line":1,"character":5}}`, selectedURI)
			wantQuery := 0
			if method == "textDocument/documentSymbol" {
				wantParams = fmt.Sprintf(`{"textDocument":{"uri":%q}}`, selectedURI)
				wantQuery = -1
			} else if method == "textDocument/references" {
				wantParams = fmt.Sprintf(`{"context":{"includeDeclaration":true},"position":{"line":1,"character":5},"textDocument":{"uri":%q}}`, selectedURI)
			}
			var failed CaptureAttempt
			attempts := 0
			for _, a := range st.Attempts {
				if a.Method == method {
					failed = a
					attempts++
				}
			}
			f.mu.Lock()
			wireCount := make(map[string]int)
			var wireParams []byte
			for i, m := range f.methods {
				wireCount[m]++
				if m == method {
					wireParams = append([]byte(nil), f.params[i]...)
				}
			}
			f.mu.Unlock()
			captureCheck(t, "P1-rpc-wire-once", func() bool { return wireCount[method] == 1 })
			captureCheck(t, "P1-rpc-wire-exact-params", func() bool { return string(wireParams) == wantParams })
			captureCheck(t, "P1-rpc-attempt-once", func() bool { return attempts == 1 })
			captureCheck(t, "P1-rpc-attempt-scope", func() bool {
				return failed.Attempted && failed.Reason == "" && failed.Path == "x.go" && failed.Query == wantQuery && string(failed.Params) == wantParams
			})
			captureCheck(t, "P4-rpc-error-outcome", func() bool { return failed.Outcome == "rpc-error" })
			captureCheck(t, "P4-rpc-error-code", func() bool { return failed.ErrorCode != nil && *failed.ErrorCode == -32603 })
			captureCheck(t, "P4-rpc-error-message", func() bool { return failed.Error == "json-rpc error -32603: controlled method error" })
			captureCheck(t, "P4-rpc-not-transport-fatal", func() bool { return !failed.Fatal && failed.ContextStop == "" })
			captureCheck(t, "P2-rpc-no-result", func() bool { return len(failed.Result) == 0 })
			captureCheck(t, "P4-rpc-capture-completed", func() bool {
				return st.Phase == "queried" && st.Failure == "" && st.ContextStop == "" && st.ContextBoundary == nil && len(st.FinalContextStops) == 0
			})
			captureCheck(t, "P1-rpc-retained-source", func() bool {
				if len(inv.Sources) != 1 {
					return false
				}
				src := inv.Sources[0]
				return src.File.Path == "x.go" && src.File.URI == selectedURI && src.RetentionError == "" &&
					src.Object != nil && src.Object.Digest == digest(raw) && src.Object.ByteLength == uint64(len(raw)) &&
					src.Git != nil && src.Git.Path == "x.go" && src.Git.Blob != "" && src.Git.Mode == "100644" &&
					src.Git.Digest == digest(raw) && src.Git.ByteLength == uint64(len(raw)) &&
					inv.GitBefore.Status == "clean" && st.GitAfter.Status == "clean"
			})
			captureCheck(t, "P1-rpc-source-supplied", func() bool {
				return len(st.OpenAttempted) == 1 && st.OpenAttempted[0] && len(st.OpenErrors) == 1 && st.OpenErrors[0] == ""
			})
			// Definition remains available independently of each failed method.
			captureCheck(t, "P1-rpc-independent-definition", func() bool {
				for _, a := range st.Attempts {
					if a.Method == "textDocument/definition" {
						return wireCount[a.Method] == 1 && a.Attempted && a.Reason == "" && a.Outcome == "nonempty" && string(a.Result) == location && a.Error == ""
					}
				}
				return false
			})
			for _, direction := range []string{"callHierarchy/incomingCalls", "callHierarchy/outgoingCalls"} {
				captureCheck(t, "P1-rpc-dependent-"+direction, func() bool {
					count := 0
					valid := false
					for _, a := range st.Attempts {
						if a.Method != direction {
							continue
						}
						count++
						if method == "textDocument/prepareCallHierarchy" {
							valid = wireCount[direction] == 0 && !a.Attempted && a.Outcome == "unqueried" && a.Reason == "preparation-rpc-error" &&
								a.Preparation == failed.ID && a.Item == -1 && string(a.Params) == "null" && len(a.Result) == 0 && a.Error == "" && a.ErrorCode == nil && !a.Fatal
						} else {
							valid = wireCount[direction] == 1 && a.Attempted && a.Outcome == "empty" && a.Reason == "" && string(a.Result) == "[]" && a.Error == ""
						}
					}
					return count == 1 && valid
				})
			}
		})
	}
	t.Run("opposite-directions", func(t *testing.T) {
		for _, failed := range []string{"incomingCalls", "outgoingCalls"} {
			t.Run(failed, func(t *testing.T) {
				scope, plan, _ := captureFixture(t)
				f := &captureFake{caps: `{"callHierarchyProvider":true}`, result: map[string]string{"textDocument/prepareCallHierarchy": "[" + captureItem(fileuri.FromPath(filepath.Join(scope.Workspace, "x.go"))) + "]"}, rpc: map[string]bool{"callHierarchy/" + failed: true}}
				_, st := runCaptureFixture(t, scope, plan, f)
				var incoming, outgoing string
				for _, a := range st.Attempts {
					if a.Method == "callHierarchy/incomingCalls" {
						incoming = a.Outcome
					}
					if a.Method == "callHierarchy/outgoingCalls" {
						outgoing = a.Outcome
					}
				}
				wantIn, wantOut := "rpc-error", "empty"
				if failed == "outgoingCalls" {
					wantIn, wantOut = wantOut, wantIn
				}
				captureCheck(t, "P1-incoming-outcome", func() bool { return incoming == wantIn })
				captureCheck(t, "P1-outgoing-outcome", func() bool { return outgoing == wantOut })
				captureCheck(t, "P4-ordinary-rpc-completed", func() bool { return st.Failure == "" })
			})
		}
	})
	t.Run("prepared-outside-scope", func(t *testing.T) {
		scope, plan, _ := captureFixture(t)
		f := &captureFake{caps: `{"callHierarchyProvider":true}`, result: map[string]string{"textDocument/prepareCallHierarchy": "[" + captureItem("file:///outside/not-authorized.go") + "]"}}
		_, st := runCaptureFixture(t, scope, plan, f)
		n := 0
		for _, a := range st.Attempts {
			if strings.HasPrefix(a.Method, "callHierarchy/") {
				n++
				captureCheck(t, "P3-"+a.Method, func() bool { return a.Reason == "OUTSIDE_SOURCE_SCOPE" })
			}
		}
		captureCheck(t, "P3-refusal-count", func() bool { return n == 2 })
	})
}
func TestCaptureExplicitPositions(t *testing.T) {
	for _, name := range []string{"D-only", "R-only"} {
		t.Run(name, func(t *testing.T) {
			scope, plan, _ := captureFixture(t)
			q := &plan.Queries[0]
			q.Prepare = false
			q.Incoming = false
			q.Outgoing = false
			q.Definition = name == "D-only"
			q.References = name == "R-only"
			if !q.References {
				q.IncludeDeclaration = nil
			}
			_, st := runCaptureFixture(t, scope, plan, &captureFake{caps: `{"definitionProvider":true,"referencesProvider":true}`})
			n := 0
			for _, a := range st.Attempts {
				if a.Reason == "" {
					n++
					var p lsp.TextDocumentPositionParams
					decodeErr := json.Unmarshal(a.Params, &p)
					captureCheck(t, "P1-position-params-json", func() bool { return decodeErr == nil })
					captureCheck(t, "P1-exact-position", func() bool { return p.Position == q.Position })
				}
			}
			captureCheck(t, "P1-explicit-only-count", func() bool { return n == 1 })
		})
	}
	for _, name := range []string{"digest", "length", "outside", "coordinate", "encoding"} {
		t.Run("reject-"+name, func(t *testing.T) {
			scope, plan, _ := captureFixture(t)
			switch name {
			case "digest":
				plan.Queries[0].Digest = "sha256:" + strings.Repeat("0", 64)
			case "length":
				plan.Queries[0].ByteLength++
			case "outside":
				plan.Queries[0].Path = "../x.go"
			case "coordinate":
				plan.Queries[0].Position.Character = 900
			case "encoding":
				plan.Queries[0].Encoding = "utf-8"
			}
			_, err := PrepareCapture(context.Background(), scope, plan, func(b []byte) (sourceobject.Identity, error) {
				return sourceobject.Identity{Digest: digest(b), ByteLength: uint64(len(b))}, nil
			})
			if err == nil {
				t.Fatal("invalid position accepted")
			}
		})
	}
	t.Run("encoding-conflict", func(t *testing.T) {
		scope, plan, _ := captureFixture(t)
		_, st := runCaptureFixture(t, scope, plan, &captureFake{caps: `{"positionEncoding":"utf-8","definitionProvider":true,"referencesProvider":true,"callHierarchyProvider":true}`})
		for _, a := range st.Attempts {
			if a.Query >= 0 {
				captureCheck(t, "P1-encoding-"+a.Method, func() bool { return strings.HasSuffix(a.Reason, "encoding-refused") })
			}
		}
	})
	t.Run("utf16-boundary", func(t *testing.T) {
		captureCheck(t, "P1-reject-surrogate-split", func() bool { return !capturePosition([]byte("a😀z"), lsp.Position{Character: 2}) })
		captureCheck(t, "P1-accept-surrogate-boundary", func() bool { return capturePosition([]byte("a😀z"), lsp.Position{Character: 3}) })
	})
	for name, raw := range map[string]string{"unknown": `{"version":"lsp-trace.capture-queries.v1","queries":[],"extra":1}`, "duplicate": `{"version":"x","version":"lsp-trace.capture-queries.v1","queries":[]}`, "trailing": `{"version":"lsp-trace.capture-queries.v1","queries":[]} {}`} {
		t.Run("strict-plan/"+name, func(t *testing.T) {
			if _, err := DecodeCapturePlan([]byte(raw)); err == nil {
				t.Fatal("non-strict plan accepted")
			}
		})
	}
}
func TestCaptureStrictReplay(t *testing.T) {
	for _, name := range []string{"outcome", "id", "params", "ordinal", "preparation", "source-binding", "encoding", "extra-observation", "missing-observation", "impossible-supply-stop"} {
		t.Run(name, func(t *testing.T) {
			scope, plan, _ := captureFixture(t)
			inv, st := runCaptureFixture(t, scope, plan, &captureFake{caps: `{"definitionProvider":true,"callHierarchyProvider":true}`, result: map[string]string{"textDocument/prepareCallHierarchy": "[" + captureItem(fileuri.FromPath(filepath.Join(scope.Workspace, "x.go"))) + "]"}})
			switch name {
			case "outcome":
				st.Attempts[1].Outcome = "nonempty"
			case "id":
				st.Attempts[1].ID = st.Attempts[0].ID
			case "params":
				st.Attempts[1].Params = []byte(`{}`)
			case "ordinal":
				st.Attempts[4].Item = 99
			case "preparation":
				st.Attempts[4].Preparation = "capture-1"
			case "source-binding":
				inv.Sources[0].Object.ByteLength++
			case "encoding":
				st.Encoding = "utf-8"
			case "extra-observation":
				st.Attempts = append(st.Attempts, st.Attempts[0])
			case "missing-observation":
				st.Attempts = st.Attempts[:len(st.Attempts)-1]
			case "impossible-supply-stop":
				st.Phase, st.Failure, st.Attempts = "supply", "claimed failure after successful supplies", nil
			}
			a, _ := json.Marshal(inv)
			b, _ := json.Marshal(st)
			captureCheck(t, "P2-reject-"+name, func() bool { _, _, err := ReplayCapture(a, b); return err != nil })
		})
	}
}
func TestCaptureLifecycle(t *testing.T) {
	t.Run("server-cancellation", func(t *testing.T) {
		scope, plan, _ := captureFixture(t)
		_, st := runCaptureFixture(t, scope, plan, &captureFake{caps: `{"definitionProvider":true}`, rpc: map[string]bool{"textDocument/definition": true}, rpcCode: -32800})
		captureCheck(t, "P4-server-cancel-failed", func() bool { return st.Failure != "" })
		captureCheck(t, "P4-server-cancel-outcome", func() bool { return st.Attempts[len(st.Attempts)-1].Outcome == "canceled" })
		captureCheck(t, "P4-rpc-not-local", func() bool { return st.ContextStop == "" })
		captureCheck(t, "P4-rpc-attempt-not-local", func() bool { return st.Attempts[len(st.Attempts)-1].ContextStop == "" })
	})
	t.Run("invalid-utf8-retained-not-supplied", func(t *testing.T) {
		scope, _, _ := captureFixture(t)
		if err := os.WriteFile(filepath.Join(scope.Workspace, "x.go"), []byte{0xff}, 0600); err != nil {
			t.Fatal(err)
		}
		captureCommitFixture(t, scope.Workspace)
		inv, st := runCaptureFixture(t, scope, nil, &captureFake{caps: `{}`, supplyProhibited: true})
		captureCheck(t, "P1-invalid-utf8-retained", func() bool { return inv.Sources[0].Object != nil })
		captureCheck(t, "P4-invalid-utf8-failed", func() bool { return st.Failure != "" })
		captureCheck(t, "P1-invalid-utf8-not-opened", func() bool { return !st.OpenAttempted[0] })
	})
	t.Run("did-open-failure-retains-source", func(t *testing.T) {
		scope, plan, _ := captureFixture(t)
		inv, st := runCaptureFixture(t, scope, plan, &captureFake{caps: `{}`, failMethod: "textDocument/didOpen"})
		captureCheck(t, "P1-supply-failure-source", func() bool { return inv.Sources[0].Object != nil })
		captureCheck(t, "P4-supply-failure", func() bool { return st.Failure != "" })
		captureCheck(t, "P4-supply-phase", func() bool { return st.Phase == "supply" })
		captureCheck(t, "P4-supply-no-queries", func() bool { return len(st.Attempts) == 0 })
	})
	t.Run("query-transport-failure", func(t *testing.T) {
		scope, plan, _ := captureFixture(t)
		_, st := runCaptureFixture(t, scope, plan, &captureFake{caps: `{"definitionProvider":true}`, failMethod: "textDocument/definition"})
		captureCheck(t, "P4-transport-failure", func() bool { return st.Failure != "" })
		captureCheck(t, "P4-transport-phase", func() bool { return st.Phase == "querying" })
		captureCheck(t, "P4-transport-outcome", func() bool { return st.Attempts[len(st.Attempts)-1].Outcome == "fatal" })
	})
	t.Run("initialization-failure-retains-source", func(t *testing.T) {
		scope, plan, _ := captureFixture(t)
		inv, st := runCaptureFixture(t, scope, plan, &captureFake{caps: `{}`, rpc: map[string]bool{"initialize": true}})
		captureCheck(t, "P1-init-source-count", func() bool { return len(inv.Sources) == 1 })
		captureCheck(t, "P1-init-source-object", func() bool { return inv.Sources[0].Object != nil })
		captureCheck(t, "P4-init-failure", func() bool { return st.Failure != "" })
		captureCheck(t, "P4-init-no-queries", func() bool { return len(st.Attempts) == 0 })
	})
	t.Run("git-source-not-published", func(t *testing.T) {
		scope, plan, _ := captureFixture(t)
		calls := 0
		s, err := PrepareCapture(context.Background(), scope, plan, func([]byte) (sourceobject.Identity, error) {
			calls++
			return sourceobject.Identity{}, errors.New("controlled publication failure")
		})
		if err != nil {
			t.Fatal("fixture preparation", err)
		}
		captureCheck(t, "P2-no-source-publication", func() bool { return calls == 0 })
		captureCheck(t, "P2-git-source-identity", func() bool { return s.invocation.Sources[0].Git != nil })
	})
	t.Run("cancellation", func(t *testing.T) {
		scope, plan, _ := captureFixture(t)
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		published := false
		_, err := PrepareCapture(ctx, scope, plan, func(b []byte) (sourceobject.Identity, error) {
			published = true
			return repairPublisher(b)
		})
		captureCheck(t, "P4-cancel-no-publication", func() bool { return !published })
		captureCheck(t, "P4-cancel-propagated", func() bool { return errors.Is(err, context.Canceled) })
	})
}
