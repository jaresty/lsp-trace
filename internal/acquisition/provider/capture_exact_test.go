package provider

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"lsp-trace/internal/fileuri"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// No replay in fixture setup: producer, custody and replay assertions are separate.
func exactCapture(t *testing.T, scope Scope, plan *CapturePlan, f *captureFake, cleanup error) (CaptureInvocation, CaptureState, error) {
	t.Helper()
	s, err := PrepareCapture(context.Background(), scope, plan, repairPublisher)
	if err != nil {
		t.Fatal("fixture preparation:", err)
	}
	c := f.client(t)
	o, ie := c.InitializeObserved(context.Background(), fileuri.FromPath(scope.Workspace))
	ee := s.Execute(context.Background(), c, o)
	final := errors.Join(ie, ee, cleanup)
	ir, sr := s.Finish(final).Bytes()
	var inv CaptureInvocation
	var st CaptureState
	if err := json.Unmarshal(ir, &inv); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(sr, &st); err != nil {
		t.Fatal(err)
	}
	return inv, st, final
}

func TestCaptureExact(t *testing.T) {
	t.Run("closure", captureClosure)
	t.Run("final-causes-without-first-stop", func(t *testing.T) {
		scope, _, _ := captureFixture(t)
		inv, st, _ := exactCapture(t, scope, nil, &captureFake{caps: `{}`}, nil)
		st.FinalContextStops = []CaptureContextStop{CaptureCanceled}
		st.Failure = "controlled final cause"
		if repairReplay(inv, st) == nil {
			t.Fatal("P2.B.final-causes: typed final stop without first-stop record admitted")
		}
	})
	for _, mode := range []string{"unknown", "duplicate", "reversed", "empty"} {
		t.Run("final-causes-"+mode, func(t *testing.T) {
			scope, plan, _ := captureFixture(t)
			inv, st, _ := exactCapture(t, scope, plan, &captureFake{caps: `{"definitionProvider":true}`, failMethod: "textDocument/definition", failError: fmt.Errorf("write: %w", context.Canceled)}, nil)
			switch mode {
			case "unknown":
				st.FinalContextStops = []CaptureContextStop{"unknown"}
			case "duplicate":
				st.FinalContextStops = []CaptureContextStop{CaptureCanceled, CaptureCanceled}
			case "reversed":
				st.FinalContextStops = []CaptureContextStop{CaptureDeadline, CaptureCanceled}
			case "empty":
				st.FinalContextStops = []CaptureContextStop{}
			}
			if repairReplay(inv, st) == nil {
				t.Fatal("P2.B.final-causes: invalid final cause record admitted")
			}
		})
	}
	t.Run("authority", func(t *testing.T) {
		for _, mode := range []string{"outside", "selected", "opaque-bool"} {
			for _, order := range []string{"upper-first", "upper-last"} {
				for _, direction := range []string{"incomingCalls", "outgoingCalls"} {
					guards := []string{"attempt", "reason", "wire", "params-bytes", "replay", "replay-reject-forged"}
					// No payload exists for a prohibited dispatch; its separate wire
					// guard asserts zero traffic instead of skipping a payload test.
					if mode != "outside" {
						guards = append(guards, "wire-data")
					}
					for _, guard := range guards {
						t.Run(mode+"/"+order+"/"+direction+"/"+guard, func(t *testing.T) {
							scope, plan, _ := captureFixture(t)
							here := fileuri.FromPath(filepath.Join(scope.Workspace, "x.go"))
							other := "file:///outside.go"
							lower, upper := here, fmt.Sprintf("%q", other)
							if mode == "outside" {
								lower, upper = other, fmt.Sprintf("%q", here)
							}
							if mode == "opaque-bool" {
								upper = "false"
							}
							item := captureItem(lower)
							if order == "upper-first" {
								item = `{ "URI":` + upper + `,` + item[1:]
							} else {
								item = item[:len(item)-1] + `, "URI":` + upper + ` }`
							}
							f := &captureFake{caps: `{"callHierarchyProvider":true}`, result: map[string]string{"textDocument/prepareCallHierarchy": "[" + item + "]"}}
							inv, st, _ := exactCapture(t, scope, plan, f, nil)
							method := "callHierarchy/" + direction
							idx := -1
							for i, a := range st.Attempts {
								if a.Method == method {
									idx = i
								}
							}
							if idx < 0 {
								t.Fatal("fixture: missing direction row")
							}
							a := st.Attempts[idx]
							allowed := mode != "outside"
							reason := ""
							if !allowed {
								reason = "prepared-item-outside-supplied-scope"
							}
							switch guard {
							case "attempt":
								if a.Attempted != allowed {
									t.Fatal("P3.A.attempt: exact lowercase URI authority")
								}
							case "reason":
								if a.Reason != reason {
									t.Fatal("P3.A.reason: exact lowercase URI authority")
								}
							case "wire":
								n := 0
								f.mu.Lock()
								for _, m := range f.methods {
									if m == method {
										n++
									}
								}
								f.mu.Unlock()
								want := 0
								if allowed {
									want = 1
								}
								if n != want {
									t.Fatal("P3.A.wire: unauthorized or missing directional traffic")
								}
							case "wire-data":
								var submitted []byte
								f.mu.Lock()
								for i, m := range f.methods {
									if m == method {
										submitted = append([]byte(nil), f.params[i]...)
									}
								}
								f.mu.Unlock()
								var envelope map[string]json.RawMessage
								_ = json.Unmarshal(submitted, &envelope)
								var original, sent any
								_ = json.Unmarshal([]byte(item), &original)
								_ = json.Unmarshal(envelope["item"], &sent)
								if !reflect.DeepEqual(original, sent) {
									t.Fatal("P2.A.wire-data: original opaque item data changed on dispatch")
								}
							case "params-bytes":
								if string(a.Params) != `{"item":`+item+`}` {
									t.Fatal("P2.A.bytes: original item bytes/extensions changed")
								}
							case "replay":
								for i := range st.Attempts {
									v := &st.Attempts[i]
									if strings.HasPrefix(v.Method, "callHierarchy/") {
										v.Params = []byte(`{"item":` + item + `}`)
										v.Attempted = allowed
										v.Reason = reason
										v.Result = nil
										v.Outcome = "unqueried"
										if allowed {
											v.Result = []byte("null")
											v.Outcome = "empty"
										}
									}
								}
								if err := repairReplay(inv, st); err != nil {
									t.Fatal("P2.A.replay: correct exact-key authority refused:", err)
								}
							case "replay-reject-forged":
								if allowed {
									st.Attempts[idx].Reason = "prepared-item-outside-supplied-scope"
									st.Attempts[idx].Attempted = false
									st.Attempts[idx].Result = nil
									st.Attempts[idx].Outcome = "unqueried"
								} else {
									st.Attempts[idx].Reason = ""
									st.Attempts[idx].Attempted = true
									st.Attempts[idx].Result = []byte("null")
									st.Attempts[idx].Outcome = "empty"
								}
								if repairReplay(inv, st) == nil {
									t.Fatal("P2.A.corruption: changed directional authority admitted")
								}
							}
						})
					}
				}
			}
		}
	})
	t.Run("stops", func(t *testing.T) {
		for _, cause := range []string{"canceled", "deadline"} {
			for _, joined := range []bool{false, true} {
				for _, guard := range []string{"typed-error", "diagnostic", "query-cause", "cleanup-diagnostic", "prior-object", "prior-attempt", "replay", "changed-diagnostic", "changed-state-cause", "changed-boundary-cause"} {
					t.Run(fmt.Sprintf("%s/cleanup-%t/%s", cause, joined, guard), func(t *testing.T) {
						scope, plan, raw := captureFixture(t)
						stop, other := error(context.Canceled), error(context.DeadlineExceeded)
						want := CaptureCanceled
						if cause == "deadline" {
							stop, other = other, stop
							want = CaptureDeadline
						}
						wrapped := fmt.Errorf("write: %w", stop)
						var cleanup error
						if joined {
							cleanup = fmt.Errorf("cleanup: %w", other)
						}
						f := &captureFake{caps: `{"documentSymbolProvider":true,"definitionProvider":true}`, failMethod: "textDocument/definition", failError: wrapped}
						inv, st, err := exactCapture(t, scope, plan, f, cleanup)
						var a CaptureAttempt
						for _, v := range st.Attempts {
							if v.Method == "textDocument/definition" {
								a = v
							}
						}
						switch guard {
						case "typed-error":
							if !errors.Is(err, stop) {
								t.Fatal("P4.B.error: typed execution stop lost")
							}
						case "diagnostic":
							if a.Error != wrapped.Error() {
								t.Fatal("P4.B.diagnostic: wrapped original error lost")
							}
						case "query-cause":
							captureCheck(t, "P4-attempt-cause", func() bool { return a.ContextStop == want })
							captureCheck(t, "P4-state-cause", func() bool { return st.ContextStop == want })
						case "cleanup-diagnostic":
							expected := wrapped.Error()
							if joined {
								expected += "\n" + cleanup.Error()
							}
							if st.Failure != expected {
								t.Fatalf("P4.B.final: cleanup diagnostic lost: %q", st.Failure)
							}
						case "prior-object":
							captureCheck(t, "P1-prior-source-count", func() bool { return len(inv.Sources) == 1 })
							captureCheck(t, "P1-prior-source-object", func() bool { return inv.Sources[0].Object != nil })
							captureCheck(t, "P1-prior-source-digest", func() bool { return inv.Sources[0].Object.Digest == digest(raw) })
						case "prior-attempt":
							captureCheck(t, "P4-prior-attempt-present", func() bool { return len(st.Attempts) > 0 })
							captureCheck(t, "P4-prior-attempt-method", func() bool { return st.Attempts[0].Method == "textDocument/documentSymbol" })
							captureCheck(t, "P4-prior-attempt-completed", func() bool { return st.Attempts[0].Outcome == "empty" })
							captureCheck(t, "P4-prior-attempt-entered", func() bool { return st.Attempts[0].Attempted })
						case "changed-diagnostic", "changed-state-cause", "changed-boundary-cause":
							if guard == "changed-diagnostic" {
								for i := range st.Attempts {
									if st.Attempts[i].ContextStop != "" {
										st.Attempts[i].Error = "different diagnostic"
									}
								}
							}
							opposite := CaptureCanceled
							if want == CaptureCanceled {
								opposite = CaptureDeadline
							}
							if guard == "changed-state-cause" {
								st.ContextStop = opposite
							}
							if guard == "changed-boundary-cause" {
								st.ContextBoundary.ContextStop = opposite
							}
							if repairReplay(inv, st) == nil {
								t.Fatal("P2.B.corruption: changed stop correspondence admitted")
							}
						case "replay":
							if e := repairReplay(inv, st); e != nil {
								t.Fatal("P2.B.replay: genuine wrapped/joined failure refused:", e)
							}
						}
					})
				}
			}
		}
	})
	t.Run("initialization", func(t *testing.T) {
		for ri, raw := range []string{
			`{ "capabilities":{}, "Capabilities":"opaque-extension" }`,
			`{ "Capabilities":"opaque-extension", "capabilities":{} }`,
			`{"capabilities":{"definitionProvider":false,"DefinitionProvider":true,"positionEncoding":"utf-16","PositionEncoding":"utf-8"}}`,
			`{"capabilities":{"PositionEncoding":"utf-8","positionEncoding":"utf-16","DefinitionProvider":true,"definitionProvider":false}}`,
		} {
			for _, guard := range []string{"notification", "decode-clear", "bytes", "encoding", "support", "replay", "producer-replay", "producer-phase", "producer-failure"} {
				t.Run(fmt.Sprintf("case-%d/%s", ri, guard), func(t *testing.T) {
					scope, _, _ := captureFixture(t)
					inv, st, _ := exactCapture(t, scope, nil, &captureFake{rawInit: raw}, nil)
					switch guard {
					case "notification":
						if !st.Initialization.NotificationAttempted {
							t.Fatal("P1.C.notification: legal extension suppressed initialization")
						}
					case "decode-clear":
						if st.Initialization.DecodeError != "" {
							t.Fatal("P1.C.decode-clear: legal extension rejected")
						}
					case "producer-replay":
						if repairReplay(inv, st) != nil {
							t.Fatal("P2.C.producer-replay: genuine observation rejected")
						}
					case "producer-phase":
						if st.Phase != "queried" {
							t.Fatal("P4.C.producer-phase: legal initialization prevented completion")
						}
					case "producer-failure":
						if st.Failure != "" {
							t.Fatal("P4.C.producer-failure: legal initialization failed")
						}
					case "bytes":
						if string(st.Initialization.Result) != raw {
							t.Fatal("P2.C.bytes: original initialize bytes changed")
						}
					case "encoding":
						if st.Encoding != "utf-16" {
							t.Fatal("P1.C.encoding: extension changed encoding")
						}
					case "support":
						want := "unadvertised"
						if strings.Contains(raw, "definitionProvider") {
							want = "unsupported"
						}
						if CaptureSupport(st.Initialization.Result, "definitionProvider") != want {
							t.Fatal("P1.C.support: extension changed support")
						}
					case "replay":
						st.Initialization.DecodeError = ""
						st.Initialization.NotificationAttempted = true
						st.Encoding, st.EncodingBasis = CaptureEncoding([]byte(`{"capabilities":{}}`))
						if strings.Contains(raw, "positionEncoding") {
							st.EncodingBasis = "advertised"
						}
						st.Phase = "initialization"
						st.Initialization.NotificationError = "controlled notification failure"
						st.Failure = st.Initialization.NotificationError
						st.OpenErrors = nil
						st.OpenAttempted = nil
						st.Attempts = nil
						if e := repairReplay(inv, st); e != nil {
							t.Fatal("P2.C.replay: exact protocol extension rejected:", e)
						}
					}
				})
			}
		}
	})
}
