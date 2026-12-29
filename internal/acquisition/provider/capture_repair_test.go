package provider

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"lsp-trace/internal/fileuri"
	"lsp-trace/internal/sourceobject"
)

func repairPublisher(raw []byte) (sourceobject.Identity, error) {
	return sourceobject.Identity{Digest: digest(raw), ByteLength: uint64(len(raw))}, nil
}
func repairReplay(inv CaptureInvocation, st CaptureState) error {
	a, _ := json.Marshal(inv)
	b, _ := json.Marshal(st)
	_, _, err := ReplayCapture(a, b)
	return err
}
func repairField(v any, key string) any {
	raw, _ := json.Marshal(v)
	var fields map[string]any
	_ = json.Unmarshal(raw, &fields)
	return fields[key]
}

func TestCaptureRepair(t *testing.T) {
	t.Run("additional", captureRepairMore)
	t.Run("scope", func(t *testing.T) {
		for _, name := range []string{"different-root", "empty-root", "escape-root", "unclean-root", "absolute-root", "backslash-root", "nil-roots", "pruned-directory", "nonhex-digest", "uppercase-digest"} {
			t.Run(name, func(t *testing.T) {
				scope, _, _ := captureFixture(t)
				if name == "pruned-directory" {
					if err := os.Mkdir(filepath.Join(scope.Workspace, "sub"), 0700); err != nil {
						t.Fatal(err)
					}
					if err := os.Rename(filepath.Join(scope.Workspace, "x.go"), filepath.Join(scope.Workspace, "sub", "x.go")); err != nil {
						t.Fatal(err)
					}
					captureCommitFixture(t, scope.Workspace)
				}
				inv, st := runCaptureFixture(t, scope, nil, &captureFake{caps: `{}`})
				switch name {
				case "different-root":
					inv.Scope.Roots = []string{"different-directory"}
				case "empty-root":
					inv.Scope.Roots = []string{""}
				case "escape-root":
					inv.Scope.Roots = []string{"../escape"}
				case "unclean-root":
					inv.Scope.Roots = []string{"sub/.."}
				case "absolute-root":
					inv.Scope.Roots = []string{scope.Workspace}
				case "backslash-root":
					inv.Scope.Roots = []string{`a\b`}
				case "nil-roots":
					inv.Scope.Roots = nil
				case "pruned-directory":
					inv.Scope.PrunedDirectories = []string{"sub"}
				case "nonhex-digest":
					inv.Sources[0].Object.Digest = "sha256:" + strings.Repeat("g", 64)
				case "uppercase-digest":
					inv.Sources[0].Object.Digest = "sha256:" + strings.Repeat("A", 64)
				}
				captureCheck(t, "P2-reject-scope", func() bool { return repairReplay(inv, st) != nil })
			})
		}
	})
	t.Run("result-error", func(t *testing.T) {
		scope, plan, _ := captureFixture(t)
		inv, st := runCaptureFixture(t, scope, plan, &captureFake{caps: `{"definitionProvider":true}`})
		for i := range st.Attempts {
			a := &st.Attempts[i]
			if a.Method == "textDocument/definition" {
				code := -32603
				a.Error = "controlled rpc error"
				a.ErrorCode = &code
				a.Fatal = false
				a.Outcome = "rpc-error"
			}
		}
		captureCheck(t, "P2-reject-result-error", func() bool { return repairReplay(inv, st) != nil })
	})
	t.Run("unstarted-initialization", func(t *testing.T) {
		for _, branch := range []string{"prelaunch", "refusal"} {
			for _, field := range []string{"result", "notified", "request-error", "decode-error", "notification-error", "encoding", "encoding-basis"} {
				t.Run(branch+"/"+field, func(t *testing.T) {
					scope, _, _ := captureFixture(t)
					s, err := PrepareCapture(context.Background(), scope, nil, repairPublisher)
					if err != nil {
						t.Fatal(err)
					}
					r := s.Finish(errors.New("prelaunch failure"))
					a, b := r.Bytes()
					inv, st, err := ReplayCapture(a, b)
					if err != nil {
						t.Fatal(err)
					}
					if branch == "refusal" {
						inv.Refusal = "controlled refusal"
					}
					switch field {
					case "result":
						st.Initialization.Result = []byte(`{"capabilities":{}}`)
					case "notified":
						st.Initialization.NotificationAttempted = true
					case "request-error":
						st.Initialization.RequestError = "unobserved"
					case "decode-error":
						st.Initialization.DecodeError = "unobserved"
					case "notification-error":
						st.Initialization.NotificationError = "unobserved"
					case "encoding":
						st.Encoding = "utf-16"
					case "encoding-basis":
						st.EncodingBasis = "advertised"
					}
					if err := repairReplay(inv, st); err == nil {
						t.Fatal("R3: unstarted initialization evidence admitted")
					}
				})
			}
		}
	})
	t.Run("git-without-source-publication", func(t *testing.T) {
		for _, mode := range []string{"error", "wrong-identity"} {
			for _, assertion := range []string{"propagated", "prior-source", "failed-result"} {
				t.Run(mode+"/"+assertion, func(t *testing.T) {
					scope, _, raw := captureFixture(t)
					if err := os.WriteFile(filepath.Join(scope.Workspace, "y.go"), raw, 0600); err != nil {
						t.Fatal(err)
					}
					captureCommitFixture(t, scope.Workspace)
					n := 0
					s, err := PrepareCapture(context.Background(), scope, nil, func(raw []byte) (sourceobject.Identity, error) {
						n++
						if n == 2 {
							if mode == "error" {
								return sourceobject.Identity{}, errors.New("controlled store failure")
							}
							return sourceobject.Identity{Digest: "sha256:" + strings.Repeat("0", 64), ByteLength: uint64(len(raw))}, nil
						}
						return repairPublisher(raw)
					})
					switch assertion {
					case "propagated":
						if err != nil || n != 0 {
							t.Fatal("P2: committed source must not invoke publisher", err, n)
						}
					case "prior-source":
						captureCheck(t, "P1-prior-source-count", func() bool { return len(s.invocation.Sources) >= 2 })
						captureCheck(t, "P1-prior-source-object", func() bool { return s.invocation.Sources[0].Object != nil })
						captureCheck(t, "P1-prior-source-digest", func() bool { return s.invocation.Sources[0].Object.Digest == digest(raw) })
						captureCheck(t, "P1-prior-source-length", func() bool { return s.invocation.Sources[0].Object.ByteLength == uint64(len(raw)) })
						captureCheck(t, "P2-source-not-store-dependent", func() bool { return s.invocation.Sources[1].RetentionError == "" })
					case "failed-result":
						a, b := s.Finish(errors.New("controlled pre-start stop")).Bytes()
						_, st, e := ReplayCapture(a, b)
						captureCheck(t, "P2-pre-start-failure-replay", func() bool { return e == nil })
						captureCheck(t, "P4-pre-start-failed-state", func() bool { return st.Failure != "" })
					}
				})
			}
		}
	})
	t.Run("cancellation", func(t *testing.T) {
		for _, caps := range []string{"definition", "none"} {
			for _, assertion := range []string{"error", "typed-stop", "canceled-row", "undispatched", "replay"} {
				t.Run(caps+"/"+assertion, func(t *testing.T) {
					scope, plan, _ := captureFixture(t)
					s, e := PrepareCapture(context.Background(), scope, plan, repairPublisher)
					if e != nil {
						t.Fatal(e)
					}
					ctx, cancel := context.WithCancel(context.Background())
					defer cancel()
					advertisement := `{}`
					if caps == "definition" {
						advertisement = `{"definitionProvider":true}`
					}
					f := &captureFake{caps: advertisement, afterWrite: func(method string) {
						if method == "textDocument/didOpen" {
							cancel()
						}
					}}
					client := f.client(t)
					init, e := client.InitializeObserved(context.Background(), fileuri.FromPath(scope.Workspace))
					if e != nil {
						t.Fatal(e)
					}
					e = s.Execute(ctx, client, init)
					r := s.Finish(e)
					a, b := r.Bytes()
					var st CaptureState
					if json.Unmarshal(b, &st) != nil {
						t.Fatal("fixture state decode")
					}
					switch assertion {
					case "error":
						if !errors.Is(e, context.Canceled) {
							t.Fatalf("R4: cancellation returned %v", e)
						}
					case "typed-stop":
						if repairField(st, "ContextStop") != "canceled" {
							t.Fatal("R4: typed cancellation missing")
						}
					case "canceled-row":
						if len(st.Attempts) == 0 || st.Attempts[len(st.Attempts)-1].Outcome != "canceled" {
							t.Fatal("R4: boundary cancellation not classified")
						}
					case "undispatched":
						if len(st.Attempts) == 0 || repairField(st.Attempts[len(st.Attempts)-1], "Attempted") != false {
							t.Fatal("R4: undispatched cancellation not explicit")
						}
					case "replay":
						if _, _, err := ReplayCapture(a, b); err != nil {
							t.Fatalf("R4: legitimate early cancellation rejected: %v", err)
						}
					}
				})
			}
		}
	})
	t.Run("wire", func(t *testing.T) {
		r := `{"start":{"line":0,"character":0},"end":{"line":0,"character":1}}`
		item := `{"name":"F","kind":12,"uri":"file:///x.go","range":` + r + `,"selectionRange":` + r + `}`
		sym := `{"name":"F","kind":12,"range":` + r + `,"selectionRange":` + r + `}`
		for _, method := range []string{"textDocument/prepareCallHierarchy", "callHierarchy/incomingCalls", "callHierarchy/outgoingCalls"} {
			for _, field := range []string{"uri", "name", "kind", "range", "selectionRange"} {
				for _, bad := range []string{"null", "false"} {
					t.Run(method+"/"+field+"/"+bad, func(t *testing.T) {
						var m map[string]json.RawMessage
						_ = json.Unmarshal([]byte(item), &m)
						m[field] = json.RawMessage(bad)
						raw, _ := json.Marshal(m)
						payload := "[" + string(raw) + "]"
						if method == "callHierarchy/incomingCalls" {
							payload = `[{"from":` + string(raw) + `,"fromRanges":[]}]`
						}
						if method == "callHierarchy/outgoingCalls" {
							payload = `[{"to":` + string(raw) + `,"fromRanges":[]}]`
						}
						if got := captureOutcome(CaptureAttempt{Method: method, Result: []byte(payload)}); got != "invalid-result" {
							t.Fatalf("R6: mandatory %s=%s classified %s", field, bad, got)
						}
					})
				}
			}
		}
		legal := map[string]string{"hierarchical-flat-extension": "[" + strings.TrimSuffix(sym, "}") + `,"flat":"server-extension","LocationURI":{"opaque":true}}]`, "hierarchical-location-extension": "[" + strings.TrimSuffix(sym, "}") + `,"location":{"opaque":true}}]`, "symbol-information": `[{"name":"F","kind":12,"location":{"uri":"file:///x","range":` + r + `},"flat":{"extension":true}}]`, "call-opaque": "[" + strings.TrimSuffix(item, "}") + `,"data":{"anything":[null,false]},"Flat":"collision"}]`, "definition-singleton": `{"uri":"file:///x","range":` + r + `,"extension":null}`, "definition-link": `[{"targetUri":"file:///x","targetRange":` + r + `,"targetSelectionRange":` + r + `,"extension":[]}]`}
		for name, raw := range legal {
			t.Run(name, func(t *testing.T) {
				method := "textDocument/documentSymbol"
				if strings.HasPrefix(name, "definition") {
					method = "textDocument/definition"
				}
				if name == "call-opaque" {
					method = "textDocument/prepareCallHierarchy"
				}
				if got := captureOutcome(CaptureAttempt{Method: method, Result: []byte(raw)}); got != "nonempty" {
					t.Fatalf("R7: legal opaque result rejected: %s", got)
				}
			})
		}
	})
}
